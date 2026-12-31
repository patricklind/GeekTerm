package connection

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// Kind is what Plain connects with.
type Kind int

const (
	Raw       Kind = iota // a TCP stream
	Telnet                // RFC 854
	TelnetTLS             // the same inside TLS, from the first byte
)

// Plain connects without SSH. jumps are SSH servers on the way; the last
// stretch is in the clear, unless it has TLS.
func (d *Dialer) Plain(ctx context.Context, jumps []Target, t Target, kind Kind, term string, cols, rows int) (_ Conn, err error) {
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
	nc, err := d.open(ctx, via, &t)
	if err != nil {
		return nil, err
	}
	if c, ok := nc.(*commandConn); ok {
		c.upOnData = true
	}
	telnet, how := kind != Raw, "telnet.connected"
	if kind == TelnetTLS {
		// Nothing else interrupts it when the way there goes away.
		if nc, err = d.secure(ctx, nc, &t); err != nil {
			return nil, err
		}
		how = "telnet-tls.connected"
	} else {
		d.UI.Notice("This connection is not encrypted")
	}
	if via != nil {
		hops.down = make(chan error, 1)
		go func() { hops.down <- via.Wait() }()
	}
	c := &plainConn{nc: nc, hops: hops, term: term, cols: cols, rows: rows, telnet: telnet}
	if telnet {
		d.audit(how, addr)
		c.pr, c.pw = io.Pipe()
		c.out, c.kick, c.dead = make(chan []byte, 16), make(chan struct{}, 1), make(chan struct{})
		go c.receive()
		go c.transmit()
	} else {
		d.audit("tcp.connected", addr)
	}
	return c, nil
}

// hops logs in to each server in turn and returns the last, or nil.
func (d *Dialer) hops(ctx, life context.Context, c *sshConn, hops []Target) (via *ssh.Client, err error) {
	for i := range hops {
		if via, err = d.hop(ctx, life, c, via, &hops[i]); err != nil {
			return nil, ofJumpHost(err)
		}
	}
	return via, nil
}

// hop logs in to one server through the one before it, if any.
func (d *Dialer) hop(ctx, life context.Context, c *sshConn, via *ssh.Client, t *Target) (*ssh.Client, error) {
	// The first hop owns the socket. Closing a later one is a polite message
	// that a stalled first hop would never deliver.
	var kill func()
	if len(c.clients) > 0 {
		kill = func() { c.clients[0].Close() }
		defer context.AfterFunc(ctx, kill)()
	}
	cl, err := d.client(ctx, via, t, kill)
	if err != nil {
		return nil, err
	}
	c.clients = append(c.clients, cl)
	go keepalive(life, cl, t.KeepaliveSec)
	return cl, nil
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

	// Only transmit writes to the network, so nothing that must keep running
	// ever waits for a peer that has stopped reading.
	out  chan []byte
	kick chan struct{} // replies are waiting
	dead chan struct{} // closed when nothing more can be sent
	stop sync.Once

	mu         sync.Mutex // guards the fields below; never held during I/O
	replies    []byte
	cols, rows int
	us, them   [256]bool // options in force on each side
	raw        bool      // a file is being moved
	asked      [2]bool   // binary was asked for by us, for each side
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
		return Lost
	}
	if c.hops.down != nil {
		select {
		case <-c.hops.down: // the jump host went away, not the target
			return Lost
		case <-time.After(200 * time.Millisecond):
		}
	}
	return "closed by the remote host"
}

func (c *plainConn) Close() error {
	c.once.Do(func() {
		// The socket of the first jump host goes first; see hops.
		c.hops.Close()
		if c.telnet {
			c.stop.Do(func() { close(c.dead) })
			c.pr.Close()
		}
		c.nc.Close()
	})
	return nil
}

// Secret is implemented by connections that can show what they send.
type Secret interface {
	// WriteSecret sends without showing it.
	WriteSecret(p []byte) (int, error)
	// Shows reports whether it shows what is sent now.
	Shows() bool
}

func (c *plainConn) Shows() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.telnet && !c.them[optEcho] && !c.raw
}

func (c *plainConn) Write(p []byte) (int, error) { return c.write(p, false) }

func (c *plainConn) WriteSecret(p []byte) (int, error) { return c.write(p, true) }

func (c *plainConn) write(p []byte, secret bool) (int, error) {
	if !c.telnet {
		return c.nc.Write(p)
	}
	const chunk = 4096
	for start := 0; start < len(p); start += chunk {
		part := p[start:min(start+chunk, len(p))]
		c.mu.Lock()
		raw := c.raw
		binary, echo := c.us[optBinary], !c.them[optEcho] && !raw
		c.mu.Unlock()
		out := make([]byte, 0, len(part)+8)
		for i, b := range part {
			out = append(out, b)
			next := start + i + 1
			switch {
			case b == iac:
				out = append(out, iac)
			case b == '\r' && !binary && (raw || next == len(p) || p[next] != '\n'):
				out = append(out, 0) // a bare CR is sent as CR NUL
			}
		}
		// Until the server says that it echoes, the terminal must. It does so
		// before the server can answer, or the answer would come first and be
		// taken for a line that is over. What shows nothing, as Ctrl+C, does
		// not wait for the output to be read.
		if echo {
			shown := LocalEcho(part)
			if secret {
				shown = bytes.Repeat([]byte("\r\n"), bytes.Count(part, []byte{'\r'}))
			}
			if len(shown) > 0 {
				c.pw.Write(shown)
			}
		}
		if err := c.enqueue(out); err != nil {
			return start, err
		}
	}
	return len(p), nil
}

// Binary is implemented by connections that change some bytes on their way,
// and can be told not to.
type Binary interface{ Binary(on bool) }

// Binary asks the far end to leave every byte alone while a file is moved. If
// it will not, a carriage return is still sent so that it arrives as one.
func (c *plainConn) Binary(on bool) {
	if !c.telnet {
		return
	}
	if on {
		// What is sent before the answer could be read in either way.
		defer func() {
			for end := time.Now().Add(time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
				c.mu.Lock()
				ok := c.us[optBinary]
				c.mu.Unlock()
				if ok {
					return
				}
			}
		}()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if on {
		c.raw, c.asked = true, [2]bool{!c.us[optBinary], !c.them[optBinary]}
	} else {
		c.raw = false
	}
	// Only what was asked for is taken back.
	if c.asked[0] {
		if c.us[optBinary] = false; on {
			c.send(iac, will, optBinary)
		} else {
			c.send(iac, wont, optBinary)
		}
	}
	if c.asked[1] {
		if c.them[optBinary] = false; on {
			c.send(iac, do, optBinary)
		} else {
			c.send(iac, dont, optBinary)
		}
	}
}

func (c *plainConn) enqueue(b []byte) error {
	select {
	case <-c.dead:
		return net.ErrClosed
	case c.out <- b:
		return nil
	}
}

// transmit is the only writer to the network.
func (c *plainConn) transmit() {
	defer c.stop.Do(func() { close(c.dead) })
	for {
		c.mu.Lock()
		b := c.replies
		c.replies = nil
		c.mu.Unlock()
		if len(b) == 0 {
			select {
			case b = <-c.out:
			case <-c.kick:
				continue
			case <-c.dead:
				return
			}
		}
		if _, err := c.nc.Write(b); err != nil {
			return // reading reports why
		}
	}
}

// LocalEcho is what the terminal shows of what is sent, when it must.
func LocalEcho(p []byte) []byte {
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
	if c.us[optNAWS] {
		c.size()
	}
	return nil
}

// size reports the window. c.mu is held here and in the two below.
func (c *plainConn) size() {
	v := []byte{byte(c.cols >> 8), byte(c.cols), byte(c.rows >> 8), byte(c.rows)}
	c.subnegotiate(optNAWS, bytes.ReplaceAll(v, []byte{iac}, []byte{iac, iac}))
}

func (c *plainConn) subnegotiate(opt byte, v []byte) {
	b := append([]byte{iac, sb, opt}, v...)
	c.send(append(b, iac, se)...)
}

// send leaves a reply for transmit.
func (c *plainConn) send(b ...byte) {
	if len(c.replies)+len(b) > maxReplies {
		return // the peer asks and never reads
	}
	c.replies = append(c.replies, b...)
	select {
	case c.kick <- struct{}{}:
	default:
	}
}

const maxReplies = 64 << 10

// Break asks the far end to signal a break on its line.
func (c *plainConn) Break() error {
	if !c.telnet {
		return errNoBreak
	}
	return c.enqueue([]byte{iac, brk})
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
		text := d.feed(buf[:n], func(verb, opt byte, data []byte) {
			c.command(verb, opt, data)
			if opt == optBinary && (verb == will || verb == wont) {
				d.binary = verb == will
			}
		})
		if len(text) > 0 {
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
	// binary is set when the far end sends every byte as it is.
	binary bool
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
			if !(b == 0 && d.cr && !d.binary) { // CR NUL is a bare CR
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
