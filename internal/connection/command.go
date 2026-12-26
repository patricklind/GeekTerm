package connection

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/geekterm/geekterm/internal/credentials"
)

// ParseCommand splits a proxy command into arguments and fills in %h (host),
// %p (port), %r (user name) and %%. No shell is involved: a value can never
// become more than part of one argument. Quotes group words; a backslash is
// an ordinary character because Windows paths contain it.
func ParseCommand(s, host, port, user string) ([]string, error) {
	var args []string
	var cur strings.Builder
	var quote rune
	word, percent := false, false
	for _, r := range s {
		switch {
		case percent:
			percent = false
			switch r {
			case 'h':
				cur.WriteString(host)
			case 'p':
				cur.WriteString(port)
			case 'r':
				if user == "" {
					return nil, errors.New("the proxy command uses %r, but the session has no user name")
				}
				cur.WriteString(user)
			case '%':
				cur.WriteByte('%')
			default:
				return nil, fmt.Errorf("the proxy command contains %%%c; only %%h, %%p, %%r and %%%% can be used", r)
			}
		case r == '%':
			percent, word = true, true
		case quote != 0 && r == quote:
			quote = 0
		case quote == 0 && (r == '"' || r == '\''):
			quote, word = r, true
		case quote == 0 && (r == ' ' || r == '\t'):
			if word {
				args = append(args, cur.String())
				cur.Reset()
				word = false
			}
		default:
			cur.WriteRune(r)
			word = true
		}
	}
	if quote != 0 || percent {
		return nil, errors.New("the proxy command ends in the middle of a quote or a % code")
	}
	if word {
		args = append(args, cur.String())
	}
	if len(args) == 0 || args[0] == "" {
		return nil, errors.New("the proxy command is empty")
	}
	return args, nil
}

func (d *Dialer) command(t *Target) (net.Conn, error) {
	user := t.Username
	if user == "" && t.Profile != nil {
		user = t.Profile.Username
	}
	args, err := ParseCommand(t.ProxyCommand, t.Host, strconv.Itoa(t.Port), user)
	if err != nil {
		return nil, err
	}
	bin, err := credentials.FindProgram(args[0])
	if errors.Is(err, exec.ErrNotFound) {
		err = errors.New("the program was not found")
	}
	if err != nil {
		return nil, fmt.Errorf("proxy command: %w", err)
	}
	d.UI.Notice("Using proxy command " + args[0]) // arguments may be private
	d.audit("proxy.command", args[0])
	c := &commandConn{cmd: exec.Command(bin, args[1:]...), addr: commandAddr(args[0])}
	ownGroup(c.cmd)
	c.cmd.WaitDelay = 2 * time.Second
	c.cmd.Stderr = &c.errs
	c.errs.show = func(line string) { d.UI.Notice(args[0] + ": " + line) }
	if c.in, err = c.cmd.StdinPipe(); err != nil {
		return nil, err
	}
	if c.out, err = c.cmd.StdoutPipe(); err != nil {
		return nil, err
	}
	if err := c.cmd.Start(); err != nil {
		return nil, fmt.Errorf("proxy command: %w", err)
	}
	return c, nil
}

// commandConn is a connection through a program's input and output.
type commandConn struct {
	cmd  *exec.Cmd
	in   io.WriteCloser
	out  io.ReadCloser
	addr commandAddr
	errs lines
	once sync.Once
}

func (c *commandConn) Read(p []byte) (int, error)  { return c.out.Read(p) }
func (c *commandConn) Write(p []byte) (int, error) { return c.in.Write(p) }

func (c *commandConn) Close() error {
	c.once.Do(func() {
		c.errs.quiet.Store(true)
		// The process is not waited for until here, so its id is still its own.
		killGroup(c.cmd)
		c.in.Close()
		c.out.Close()
		go c.cmd.Wait()
	})
	return nil
}

type commandAddr string

func (commandAddr) Network() string  { return "command" }
func (a commandAddr) String() string { return string(a) }

func (c *commandConn) LocalAddr() net.Addr              { return c.addr }
func (c *commandConn) RemoteAddr() net.Addr             { return c.addr }
func (c *commandConn) SetDeadline(time.Time) error      { return errNoDeadline }
func (c *commandConn) SetReadDeadline(time.Time) error  { return errNoDeadline }
func (c *commandConn) SetWriteDeadline(time.Time) error { return errNoDeadline }

var errNoDeadline = errors.New("not supported by a proxy command")

// lines shows what the program writes to standard error while connecting.
// Later it would land in the middle of the terminal's own output.
type lines struct {
	quiet atomic.Bool
	show  func(string)
	buf   []byte
	total int
}

func (l *lines) Write(p []byte) (int, error) {
	n := len(p)
	if l.quiet.Load() || l.total > 4096 {
		return n, nil
	}
	l.total += n
	l.buf = append(l.buf, p[:min(n, 4096)]...)
	text := string(l.buf)
	i := strings.LastIndexByte(text, '\n')
	if i < 0 {
		return n, nil
	}
	l.buf = append([]byte(nil), text[i+1:]...)
	for _, s := range strings.Split(text[:i], "\n") {
		if s = strings.TrimSpace(s); s != "" {
			l.show(s)
		}
	}
	return n, nil
}

// settle is called when the protocol on top is up.
func settle(nc net.Conn) {
	if c, ok := nc.(*commandConn); ok {
		c.errs.quiet.Store(true)
	}
}
