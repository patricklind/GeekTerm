package nettools

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Probe is what ping and traceroute are asked to do.
type Probe struct {
	Count int  // 0: until it is stopped
	Size  int  // bytes in each packet; 0: as the system has it
	Whole bool // packets may not be divided on the way, which finds the MTU
}

const maxLine = 500

// Resolve gives the address of a host. family is "4", "6" or "" for either.
func Resolve(ctx context.Context, host, family string) (netip.Addr, error) {
	host = strings.Trim(strings.TrimSpace(host), "[]")
	if host == "" {
		return netip.Addr{}, errors.New("write a host name or an address")
	}
	if family != "4" && family != "6" {
		family = ""
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	list, err := net.DefaultResolver.LookupNetIP(ctx, "ip"+family, host)
	if err != nil {
		return netip.Addr{}, plain(host, err)
	}
	return list[0].Unmap(), nil
}

// Ping and Trace use the programs of the operating system, because sending
// such packets oneself needs an administrator on some systems. They get an
// address and never what the user wrote, and no shell is involved.
func Ping(ctx context.Context, a netip.Addr, p Probe, line func(string)) error {
	if p.Count < 0 || p.Count > 10000 || p.Size < 0 || p.Size > 65000 {
		return errors.New("the size can be at most 65000 bytes, and the number of packets 10000")
	}
	if p.Whole && !a.Is4() {
		return errors.New("only IPv4 packets are divided on the way")
	}
	path, args, err := pingArgs(a, p)
	if err != nil {
		return err
	}
	return stream(ctx, line, path, args...)
}

func Trace(ctx context.Context, a netip.Addr, line func(string)) error {
	path, args, err := traceArgs(a)
	if err != nil {
		return err
	}
	return stream(ctx, line, path, args...)
}

// program finds the first of the paths. PATH is not searched, so that no other
// program of the same name is started.
func program(paths ...string) (string, error) {
	for _, p := range paths {
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", errors.New("this computer has no program for it: " + paths[0])
}

func stream(ctx context.Context, line func(string), path string, args ...string) error {
	cmd := exec.CommandContext(ctx, path, args...)
	w := &lines{line: line}
	cmd.Stdout, cmd.Stderr = w, w
	cmd.WaitDelay = 2 * time.Second
	prepare(cmd)
	err := cmd.Run()
	w.end()
	var exit *exec.ExitError
	if errors.As(err, &exit) || ctx.Err() != nil { // no answer; the lines tell
		return nil
	}
	return err
}

// lines gives what a program writes on, a line at a time.
type lines struct {
	mu   sync.Mutex
	buf  []byte
	line func(string)
	text bool // UTF-8, and not in the character set of this computer
}

func (l *lines) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.buf = append(l.buf, b...)
	for {
		i := bytes.IndexByte(l.buf, '\n')
		if i < 0 && len(l.buf) <= maxLine {
			return len(b), nil
		}
		if i < 0 || i >= maxLine {
			i = maxLine - 1
		}
		l.give(l.buf[:i+1])
		l.buf = l.buf[i+1:]
	}
}

func (l *lines) end() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.give(l.buf)
	l.buf = nil
}

func (l *lines) give(b []byte) {
	s := string(b)
	if !l.text {
		s = decode(b)
	}
	if s = strings.TrimRight(clean(s), " "); s != "" {
		l.line(s)
	}
}

// clean takes away what would not be seen in a text from outside.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, "?"))
}

func number(n int) string { return strconv.Itoa(n) }

func plain(host string, err error) error {
	var dns *net.DNSError
	switch {
	case errors.As(err, &dns) && dns.IsNotFound:
		return errors.New("nothing was found for " + host)
	case errors.As(err, &dns) && dns.IsTimeout, errors.Is(err, context.DeadlineExceeded):
		return errors.New("the DNS server does not answer")
	case errors.As(err, &dns):
		return errors.New("the DNS server could not answer: " + dns.Err)
	}
	return err
}
