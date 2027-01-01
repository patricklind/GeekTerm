//go:build !windows

package nettools

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

// pinger uses the kind of socket that macOS and Linux have for ping, which
// needs no special rights. Linux can forbid it; then it is told.
type pinger struct {
	fd   int
	v4   bool
	to   unix.Sockaddr
	id   uint16
	size int

	mu   sync.Mutex
	seq  uint16
	gone bool
	wait map[uint16]waiting
}

type waiting struct {
	at  time.Time
	got chan answer
}

func newEchoer(a netip.Addr, size int) (echoer, error) {
	var id [2]byte
	_, _ = rand.Read(id[:]) // never fails
	p := &pinger{v4: a.Is4(), size: size, id: binary.BigEndian.Uint16(id[:]), wait: map[uint16]waiting{}}
	family, proto := unix.AF_INET6, unix.IPPROTO_ICMPV6
	if p.v4 {
		family, proto = unix.AF_INET, unix.IPPROTO_ICMP
		p.to = &unix.SockaddrInet4{Addr: a.As4()}
	} else {
		p.to = &unix.SockaddrInet6{Addr: a.As16(), ZoneId: zone(a.Zone())}
	}
	fd, err := unix.Socket(family, unix.SOCK_DGRAM, proto)
	if errors.Is(err, unix.EACCES) || errors.Is(err, unix.EPERM) {
		return nil, errors.New("this computer does not let programs send ping themselves; use Ping and Route instead")
	}
	if err != nil {
		return nil, err
	}
	unix.CloseOnExec(fd)
	p.fd = fd
	if err := errors.Join(unix.SetNonblock(fd, true), wantErrors(fd, p.v4)); err != nil {
		unix.Close(fd)
		return nil, err
	}
	go p.read()
	return p, nil
}

func (p *pinger) ask(ctx context.Context, hops int) (answer, error) {
	got := make(chan answer, 1)
	seq, err := p.send(hops, got)
	if err != nil {
		return answer{}, err
	}
	defer func() {
		p.mu.Lock()
		delete(p.wait, seq)
		p.mu.Unlock()
	}()
	late := time.NewTimer(echoWait)
	defer late.Stop()
	select {
	case a := <-got:
		return a, nil
	case <-late.C:
	case <-ctx.Done():
	}
	return answer{state: stateLost}, nil
}

// send has the lock all the time, as the number of steps belongs to the socket.
func (p *pinger) send(hops int, got chan answer) (uint16, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.gone {
		return 0, net.ErrClosed
	}
	if hops == 0 {
		hops = 64
	}
	level, option := unix.IPPROTO_IPV6, unix.IPV6_UNICAST_HOPS
	if p.v4 {
		level, option = unix.IPPROTO_IP, unix.IP_TTL
	}
	if err := unix.SetsockoptInt(p.fd, level, option, hops); err != nil {
		return 0, err
	}
	p.seq++
	b := request(p.v4, p.id, p.seq, p.size)
	p.wait[p.seq] = waiting{time.Now(), got}
	err := unix.Sendto(p.fd, b, 0, p.to)
	for try := 0; err != nil && try < 3 && earlier(p.fd); try++ {
		p.wait[p.seq] = waiting{time.Now(), got}
		err = unix.Sendto(p.fd, b, 0, p.to)
	}
	if err != nil {
		delete(p.wait, p.seq)
		if !away(p.v4, err) {
			return 0, unsent(err)
		}
		got <- answer{state: stateLost}
	}
	return p.seq, nil
}

// away is when a computer on this network has not been found lately, which
// macOS tells at once. It may come back, and that is what one waits to see.
// With IPv6 the second of them is also that there is no IPv6 here at all.
func away(v4 bool, err error) bool {
	return errors.Is(err, unix.EHOSTDOWN) || v4 && errors.Is(err, unix.EHOSTUNREACH)
}

func unsent(err error) error {
	switch {
	case errors.Is(err, unix.EHOSTUNREACH), errors.Is(err, unix.ENETUNREACH), errors.Is(err, unix.ENETDOWN), errors.Is(err, unix.EADDRNOTAVAIL):
		return errNoWay
	case errors.Is(err, unix.EACCES), errors.Is(err, unix.EPERM):
		return errors.New("this computer did not allow it to be sent; a firewall may stop it")
	}
	if errors.Is(err, unix.EMSGSIZE) {
		return errors.New("the packets are too large for this network; choose fewer bytes")
	}
	return err
}

// read takes what comes until the socket is closed, which it does itself, so
// that the number is never used for something else meanwhile.
func (p *pinger) read() {
	b, oob := make([]byte, 2048), make([]byte, 512)
	for {
		fds := []unix.PollFd{{Fd: int32(p.fd), Events: unix.POLLIN}}
		n, err := unix.Poll(fds, 200)
		p.mu.Lock()
		if p.gone {
			unix.Close(p.fd)
			p.mu.Unlock()
			return
		}
		p.mu.Unlock()
		if err != nil || n == 0 {
			if err != nil && !errors.Is(err, unix.EINTR) {
				time.Sleep(100 * time.Millisecond)
			}
			continue
		}
		some := false
		for {
			id, seq, a, more := p.next(b, oob)
			if !more {
				break
			}
			some = true
			if ownID && id != p.id || a.state == "" {
				continue
			}
			p.mu.Lock()
			w, ok := p.wait[seq]
			delete(p.wait, seq)
			p.mu.Unlock()
			if ok {
				a.ms = float64(time.Since(w.at).Microseconds()) / 1000
				w.got <- a
			}
		}
		if !some { // an error that is not about a packet, which would come again at once
			earlier(p.fd)
			time.Sleep(time.Millisecond)
		}
	}
}

// plainReply reads a message that came as an ordinary one.
func (p *pinger) plainReply(b []byte) (id, seq uint16, a answer, more bool) {
	n, from, err := unix.Recvfrom(p.fd, b, unix.MSG_DONTWAIT)
	if err != nil {
		return 0, 0, a, errors.Is(err, unix.EINTR)
	}
	id, seq, state, labels, ok := readReply(p.v4, b[:n])
	if ok {
		a.state, a.mpls = state, labels
	}
	a.from = addressOf(from)
	return id, seq, a, true
}

func addressOf(s unix.Sockaddr) netip.Addr {
	switch x := s.(type) {
	case *unix.SockaddrInet4:
		return netip.AddrFrom4(x.Addr)
	case *unix.SockaddrInet6:
		return netip.AddrFrom16(x.Addr).Unmap()
	}
	return netip.Addr{}
}

func (p *pinger) close() {
	p.mu.Lock()
	p.gone = true
	p.mu.Unlock()
}
