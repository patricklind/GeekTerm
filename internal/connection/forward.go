package connection

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/crypto/ssh"
)

// Forward is one tunnel, written like OpenSSH's -L/-R/-D:
//
//	L [bind:]port:host:hostport
//	R [bind:]port:host:hostport
//	D [bind:]port
type Forward struct {
	Kind   byte
	Listen string
	Target string
}

// splitColons splits on ':' but keeps [v6::addresses] together.
func splitColons(s string) []string {
	var out []string
	depth, start := 0, 0
	for i, r := range s {
		switch r {
		case '[':
			depth++
		case ']':
			depth--
		case ':':
			if depth == 0 {
				out, start = append(out, s[start:i]), i+1
			}
		}
	}
	return append(out, s[start:])
}

func validPort(s string) bool {
	n, err := strconv.Atoi(s)
	return err == nil && n > 0 && n < 65536
}

// ParseForward defaults the bind address to loopback; exposing a tunnel to the
// network has to be spelled out.
func ParseForward(s string) (Forward, error) {
	bad := fmt.Errorf("invalid port forward %q (use L port:host:port, R port:host:port or D port)", s)
	f := strings.Fields(s)
	if len(f) != 2 || len(f[0]) != 1 {
		return Forward{}, bad
	}
	kind := strings.ToUpper(f[0])[0]
	p := splitColons(f[1])
	for i := range p {
		p[i] = strings.Trim(p[i], "[]")
	}
	bind := "127.0.0.1"
	switch kind {
	case 'D':
		if len(p) == 2 {
			bind, p = p[0], p[1:]
		}
		if len(p) != 1 || !validPort(p[0]) || bind == "" {
			return Forward{}, bad
		}
		return Forward{kind, net.JoinHostPort(bind, p[0]), ""}, nil
	case 'L', 'R':
		if len(p) == 4 {
			bind, p = p[0], p[1:]
		}
		// More than a name and no IPv6 address is a port in the wrong place.
		if len(p) != 3 || !validPort(p[0]) || p[1] == "" || strings.Count(p[1], ":") == 1 || !validPort(p[2]) || bind == "" {
			return Forward{}, bad
		}
		return Forward{kind, net.JoinHostPort(bind, p[0]), net.JoinHostPort(p[1], p[2])}, nil
	}
	return Forward{}, bad
}

func pipe(a, b net.Conn) {
	var wg sync.WaitGroup
	cp := func(dst, src net.Conn) {
		defer wg.Done()
		io.Copy(dst, src)
		if cw, ok := dst.(interface{ CloseWrite() error }); ok {
			cw.CloseWrite()
		} else {
			dst.Close()
		}
	}
	wg.Add(2)
	go cp(a, b)
	go cp(b, a)
	wg.Wait()
	a.Close()
	b.Close()
}

// start opens the listener and serves until the client or ctx ends.
func (f Forward) start(ctx context.Context, c *ssh.Client) error {
	var ln net.Listener
	var err error
	if f.Kind == 'R' {
		ln, err = c.Listen("tcp", f.Listen)
	} else {
		ln, err = net.Listen("tcp", f.Listen)
	}
	if err != nil {
		return f.failed(err)
	}
	stop := context.AfterFunc(ctx, func() { ln.Close() })
	go func() {
		defer stop()
		defer ln.Close()
		for {
			in, err := ln.Accept()
			if err != nil {
				return
			}
			go f.serve(ctx, in, c)
		}
	}()
	return nil
}

// failed says why the listener could not be opened.
func (f Forward) failed(err error) error {
	_, port, _ := net.SplitHostPort(f.Listen)
	switch {
	case f.Kind == 'R':
		return reason{"the server did not allow the port forward R " + f.Listen + "; the port may be in use there", err}
	case is(err, []syscall.Errno{syscall.EADDRINUSE, 10048}):
		return reason{"port " + port + " on this computer is in use, so the port forward was not started", err}
	case is(err, []syscall.Errno{syscall.EACCES, 10013}):
		return reason{"you may not use port " + port + " on this computer, so the port forward was not started; choose one above 1023", err}
	}
	return fmt.Errorf("port forward %c %s: %w", f.Kind, f.Listen, err)
}

func (f Forward) serve(ctx context.Context, in net.Conn, c *ssh.Client) {
	defer in.Close()
	// An idle local program would otherwise keep its end open for ever.
	defer context.AfterFunc(ctx, func() { in.Close() })()
	var out net.Conn
	var err error
	switch f.Kind {
	case 'L':
		out, err = c.Dial("tcp", f.Target)
	case 'R':
		out, err = net.DialTimeout("tcp", f.Target, 15*time.Second)
	case 'D':
		out, err = socks5(in, c)
	}
	if err != nil {
		return
	}
	pipe(in, out)
}

// socks5 implements the CONNECT subset of RFC 1928 without authentication.
func socks5(in net.Conn, c *ssh.Client) (net.Conn, error) {
	in.SetDeadline(time.Now().Add(15 * time.Second))
	b := make([]byte, 256)
	if _, err := io.ReadFull(in, b[:2]); err != nil {
		return nil, err
	}
	if b[0] != 5 {
		return nil, errors.New("not SOCKS5")
	}
	if _, err := io.ReadFull(in, b[:int(b[1])]); err != nil {
		return nil, err
	}
	in.Write([]byte{5, 0})
	if _, err := io.ReadFull(in, b[:4]); err != nil {
		return nil, err
	}
	reply := func(code byte) error {
		_, err := in.Write([]byte{5, code, 0, 1, 0, 0, 0, 0, 0, 0})
		return err
	}
	if b[1] != 1 {
		reply(7)
		return nil, errors.New("unsupported SOCKS command")
	}
	n, atyp := 0, b[3]
	switch atyp {
	case 1:
		n = 4
	case 4:
		n = 16
	case 3:
		if _, err := io.ReadFull(in, b[:1]); err != nil {
			return nil, err
		}
		n = int(b[0])
	default:
		reply(8)
		return nil, errors.New("bad SOCKS address type")
	}
	addr := make([]byte, n+2)
	if _, err := io.ReadFull(in, addr); err != nil {
		return nil, err
	}
	in.SetDeadline(time.Time{}) // the server may take its time to connect
	host := net.IP(addr[:n]).String()
	if atyp == 3 {
		host = string(addr[:n])
	}
	out, err := c.Dial("tcp", net.JoinHostPort(host, strconv.Itoa(int(binary.BigEndian.Uint16(addr[n:])))))
	if err != nil {
		reply(5)
		return nil, err
	}
	if err := reply(0); err != nil {
		out.Close()
		return nil, err
	}
	return out, nil
}
