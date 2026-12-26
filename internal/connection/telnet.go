package connection

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// Plain connects without encryption: Telnet (RFC 854) or a raw TCP stream.
// jumps are SSH servers on the way; the last stretch is always in the clear.
func (d *Dialer) Plain(ctx context.Context, jumps []Target, t Target, telnet bool, term string, cols, rows int) (_ Conn, err error) {
	life, cancel := context.WithCancel(context.Background())
	hops := &sshConn{cancel: cancel}
	defer func() {
		if err != nil {
			hops.Close()
		}
	}()
	via, err := d.hops(ctx, life, hops, jumps)
	if err != nil {
		return nil, err
	}
	addr := t.addr()
	d.UI.Notice("Connecting to " + addr)
	d.UI.Notice("This connection is not encrypted")
	dctx, stop := context.WithTimeout(ctx, t.timeout())
	defer stop()
	var nc net.Conn
	if via == nil {
		nc, err = (&net.Dialer{}).DialContext(dctx, "tcp", addr)
	} else {
		nc, err = via.DialContext(dctx, "tcp", addr)
	}
	if err != nil {
		if ctx.Err() == nil && dctx.Err() != nil {
			err = errTimeout
		}
		return nil, fmt.Errorf("connect to %s: %w", addr, err)
	}
	c := &plainConn{nc: nc, hops: hops, term: term, cols: cols, rows: rows, telnet: telnet}
	if telnet {
		d.audit("telnet.connected", addr)
		c.pr, c.pw = io.Pipe()
		go c.receive()
	} else {
		d.audit("tcp.connected", addr)
	}
	return c, nil
}

// hops logs in to each server in turn and returns the last, or nil.
func (d *Dialer) hops(ctx, life context.Context, c *sshConn, hops []Target) (via *ssh.Client, err error) {
	for i := range hops {
		cl, err := d.client(ctx, via, &hops[i])
		if err != nil {
			return nil, err
		}
		c.clients = append(c.clients, cl)
		go keepalive(life, cl, hops[i].KeepaliveSec)
		via = cl
	}
	return via, nil
}

const (
	iac  = 255
	dont = 254
	do   = 253
	wont = 252
	will = 251
	sb   = 250
	brk  = 243
	se   = 240

	optBinary = 0
	optEcho   = 1
	optSGA    = 3
	optTType  = 24
	optNAWS   = 31
)

type plainConn struct {
	nc     net.Conn
	hops   *sshConn
	telnet bool
	term   string

	pr *io.PipeReader // decoded output; Telnet only
	pw *io.PipeWriter

	mu         sync.Mutex // guards the fields below and the order of writes
	cols, rows int
	us, them   [256]bool // options in force on each side
	lostErr    error
	once       sync.Once
}

func (c *plainConn) Read(p []byte) (int, error) {
	if c.telnet {
		return c.pr.Read(p)
	}
	n, err := c.nc.Read(p)
	c.ended(err)
	return n, err
}

func (c *plainConn) ended(err error) {
	if err != nil && !errors.Is(err, io.EOF) {
		c.mu.Lock()
		c.lostErr = err
		c.mu.Unlock()
	}
}

func (c *plainConn) Wait() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.lostErr != nil {
		return "connection lost"
	}
	return "closed by the remote host"
}

func (c *plainConn) Close() error {
	c.once.Do(func() {
		c.nc.Close()
		if c.pr != nil {
			c.pr.Close()
		}
		c.hops.Close()
	})
	return nil
}

func (c *plainConn) Write(p []byte) (int, error) {
	if !c.telnet {
		return c.nc.Write(p)
	}
	c.mu.Lock()
	out := make([]byte, 0, len(p)+8)
	for i, b := range p {
		out = append(out, b)
		switch {
		case b == iac:
			out = append(out, iac)
		case b == '\r' && !c.us[optBinary] && (i+1 == len(p) || p[i+1] != '\n'):
			out = append(out, 0) // a bare CR is sent as CR NUL
		}
	}
	echo := !c.them[optEcho]
	_, err := c.nc.Write(out)
	c.mu.Unlock()
	if err != nil {
		return 0, err
	}
	// Until the server says that it echoes, the terminal must.
	if echo {
		c.pw.Write(localEcho(p))
	}
	return len(p), nil
}

func localEcho(p []byte) []byte {
	var out []byte
	if len(p) > 0 && p[0] == 0x1b {
		return nil // a function key
	}
	for _, b := range p {
		switch {
		case b == '\r':
			out = append(out, "\r\n"...)
		case b == 0x7f || b == 8:
			out = append(out, "\b \b"...)
		case b >= 0x20:
			out = append(out, b)
		}
	}
	return out
}

func (c *plainConn) Resize(cols, rows int) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cols, c.rows = cols, rows
	if !c.us[optNAWS] {
		return nil
	}
	return c.size()
}

// size reports the window; c.mu is held.
func (c *plainConn) size() error {
	v := []byte{byte(c.cols >> 8), byte(c.cols), byte(c.rows >> 8), byte(c.rows)}
	return c.subnegotiate(optNAWS, bytes.ReplaceAll(v, []byte{iac}, []byte{iac, iac}))
}

func (c *plainConn) subnegotiate(opt byte, v []byte) error {
	b := append([]byte{iac, sb, opt}, v...)
	return c.send(append(b, iac, se)...)
}

func (c *plainConn) send(b ...byte) error {
	// A peer that sends commands and never reads must not hold the lock.
	c.nc.SetWriteDeadline(time.Now().Add(10 * time.Second))
	defer c.nc.SetWriteDeadline(time.Time{})
	_, err := c.nc.Write(b)
	return err
}

// Break asks the far end to signal a break on its line.
func (c *plainConn) Break() error {
	if !c.telnet {
		return errNoBreak
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.send(iac, brk)
}

var errNoBreak = errors.New("this connection has no break signal")

// Breaker is implemented by connections that can send a break signal.
type Breaker interface{ Break() error }

func (c *sshConn) Break() error {
	_, err := c.sess.SendRequest("break", false, ssh.Marshal(struct{ Ms uint32 }{500}))
	return err
}

// receive decodes the stream until it ends.
func (c *plainConn) receive() {
	var d decoder
	buf := make([]byte, 32<<10)
	for {
		n, err := c.nc.Read(buf)
		if text := d.feed(buf[:n], c.command); len(text) > 0 {
			if _, werr := c.pw.Write(text); werr != nil {
				return
			}
		}
		if err != nil {
			c.ended(err)
			c.pw.Close()
			return
		}
	}
}

// maxSub bounds the memory one unfinished subnegotiation can take.
const maxSub = 512

// decoder separates text from Telnet commands. Commands may be split anywhere.
type decoder struct {
	state byte // 0 text, iac, a verb, sb, or se for an IAC inside sb
	cr    bool
	sub   []byte
}

func (d *decoder) feed(in []byte, command func(verb, opt byte, data []byte)) []byte {
	out := make([]byte, 0, len(in))
	for _, b := range in {
		switch d.state {
		case 0:
			if b == iac {
				d.state = iac
				continue
			}
			if !(b == 0 && d.cr) { // CR NUL is a bare CR
				out = append(out, b)
			}
			d.cr = b == '\r'
		case iac:
			d.state = 0
			switch b {
			case iac:
				out, d.cr = append(out, iac), false
			case will, wont, do, dont:
				d.state = b
			case sb:
				d.state, d.sub = sb, d.sub[:0]
			}
		case sb:
			if b == iac {
				d.state = se
			} else if len(d.sub) < maxSub {
				d.sub = append(d.sub, b)
			}
		case se:
			d.state = sb
			if b == se {
				d.state = 0
				if len(d.sub) > 0 {
					command(sb, d.sub[0], d.sub[1:])
				}
			} else if b == iac && len(d.sub) < maxSub {
				d.sub = append(d.sub, iac)
			}
		default:
			verb := d.state
			d.state = 0
			command(verb, b, nil)
		}
	}
	return out
}

// command answers a negotiation. Only changes are answered, which is what
// keeps two ends from acknowledging each other for ever.
func (c *plainConn) command(verb, opt byte, data []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch verb {
	case will:
		ok := opt == optEcho || opt == optSGA || opt == optBinary
		if !ok {
			c.send(iac, dont, opt)
		} else if !c.them[opt] {
			c.them[opt] = true
			c.send(iac, do, opt)
		}
	case wont:
		if c.them[opt] {
			c.them[opt] = false
			c.send(iac, dont, opt)
		}
	case do:
		ok := opt == optTType || opt == optNAWS || opt == optSGA || opt == optBinary
		if !ok {
			c.send(iac, wont, opt)
		} else if !c.us[opt] {
			c.us[opt] = true
			c.send(iac, will, opt)
			if opt == optNAWS {
				c.size()
			}
		}
	case dont:
		if c.us[opt] {
			c.us[opt] = false
			c.send(iac, wont, opt)
		}
	case sb:
		if opt == optTType && c.us[optTType] && len(data) == 1 && data[0] == 1 { // SEND
			c.subnegotiate(optTType, append([]byte{0}, strings.ToUpper(c.term)...))
		}
	}
}
