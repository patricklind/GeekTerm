package files

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"

	"golang.org/x/crypto/ssh"

	"github.com/pkg/sftp"
)

// SCP is for equipment without SFTP. It has no way to list a folder or to ask
// whether a file exists, so it moves one named file at a time.

var plainPath = regexp.MustCompile(`^[A-Za-z0-9_./:@%+=,~-]+$`)

// quoted protects a path from the server's shell. Paths that need no quotes
// get none, as switches do not understand them.
func quoted(p string) string {
	if plainPath.MatchString(p) {
		return p
	}
	return "'" + strings.ReplaceAll(p, "'", `'\''`) + "'"
}

func checkRemote(p string) error {
	if check(p) != nil || strings.HasPrefix(p, "-") || strings.ContainsFunc(p, unicode.IsControl) {
		return errors.New("the path is not valid")
	}
	return nil
}

// remoteBase is the file name in a path such as flash:/images/a.bin.
func remoteBase(p string) string { return p[strings.LastIndexAny(p, `/:\`)+1:] }

// scp is one run of the program on the server.
type scp struct {
	s   *ssh.Session
	in  io.WriteCloser
	out *bufio.Reader
	mu  sync.Mutex
	say bytes.Buffer // what it wrote to standard error
}

func (x *scp) Write(b []byte) (int, error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.say.Write(b[:min(len(b), max(0, 1000-x.say.Len()))])
	return len(b), nil
}

func (m *Manager) scp(ctx context.Context, term, args string) (*scp, error) {
	cl, err := m.Client(term)
	if err != nil {
		return nil, err
	}
	return wait(ctx, m.limit(), func() (*scp, error) {
		s, err := cl.NewSession()
		if err != nil {
			return nil, err
		}
		x := &scp{s: s}
		s.Stderr = x
		out, err := s.StdoutPipe()
		if err == nil {
			x.in, err = s.StdinPipe()
		}
		if err == nil {
			err = s.Start("scp " + args)
		}
		if err != nil {
			s.Close()
			return nil, fmt.Errorf("the server does not offer SCP: %w", err)
		}
		x.out = bufio.NewReaderSize(out, 64<<10)
		if ctx.Err() != nil {
			s.Close()
		}
		return x, nil
	})
}

// failed explains an end that came too early.
func (x *scp) failed(err error) error {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		x.s.Wait() // for the rest of the message
		x.mu.Lock()
		defer x.mu.Unlock()
		if s := strings.TrimSpace(x.say.String()); s != "" {
			return errors.New(s)
		}
		return errors.New("the server ended the transfer")
	}
	return err
}

// line reads a message up to its line break.
func (x *scp) line() (string, error) {
	b, err := x.out.ReadSlice('\n')
	if errors.Is(err, bufio.ErrBufferFull) {
		return "", errors.New("the server does not follow the SCP protocol")
	} else if err != nil {
		return "", x.failed(err)
	}
	return strings.TrimSpace(string(b)), nil
}

// answer reads the server's yes or its reason for a no.
func (x *scp) answer() error {
	c, err := x.out.ReadByte()
	if err != nil {
		return x.failed(err)
	}
	switch c {
	case 0:
		return nil
	case 1, 2:
		s, err := x.line()
		if err != nil {
			return err
		}
		return errors.New(s)
	}
	rest, _ := x.out.Peek(min(x.out.Buffered(), 200)) // such as a switch's own error text
	return errors.New(strings.TrimSpace(string(c) + string(rest)))
}

// header reads until the server has named the file, and returns its size.
func (x *scp) header() (int64, error) {
	for {
		c, err := x.out.ReadByte()
		if err != nil {
			return 0, x.failed(err)
		}
		switch c {
		case 'C':
			s, err := x.line()
			if err != nil {
				return 0, err
			}
			f := strings.SplitN(s, " ", 3)
			if len(f) == 3 {
				if n, err := strconv.ParseInt(f[1], 10, 64); err == nil && n >= 0 {
					return n, nil
				}
			}
			return 0, errors.New("the server does not follow the SCP protocol")
		case 'T': // times, if it sends them unasked
			if _, err := x.line(); err != nil {
				return 0, err
			}
			if _, err := x.in.Write([]byte{0}); err != nil {
				return 0, x.failed(err)
			}
		case 'D':
			return 0, errors.New("this is a folder; SCP moves one file at a time")
		default:
			if err := x.out.UnreadByte(); err != nil {
				return 0, err
			}
			if err := x.answer(); err != nil {
				return 0, err
			}
		}
	}
}

// GetSCP copies one file to a folder on this computer. The name is the one
// that was asked for, whatever the server calls it.
func (m *Manager) GetSCP(term, from, to string) error {
	if err := checkRemote(from); err != nil {
		return err
	}
	name := remoteBase(from)
	if err := checkName(name); err != nil {
		return err
	}
	return m.begin("scp", term, name, to, false, nil, nil, func(j *job, _ *sftp.Client) error {
		root, err := os.OpenRoot(to)
		if err != nil {
			return here(err)
		}
		defer root.Close()
		x, err := m.scp(j.ctx, term, "-f "+quoted(from))
		if err != nil {
			return err
		}
		defer func() { go x.s.Close() }()
		var local string
		var dst *os.File
		_, err = m.copy(j, func(w *meter) (int64, error) {
			if _, err := x.in.Write([]byte{0}); err != nil {
				return 0, x.failed(err)
			}
			size, err := x.header()
			if err != nil {
				return 0, err
			}
			m.update(j, true, func(t *Transfer) { t.Total = size })
			// A job that was cancelled just now is not left with a file.
			m.mu.Lock()
			if err = w.ctx.Err(); err == nil {
				if local, err = free(root, localName(name)); err == nil {
					dst, err = root.OpenFile(local, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
				}
			}
			m.mu.Unlock()
			if err != nil {
				return 0, here(err)
			}
			w.w = dst
			if _, err := x.in.Write([]byte{0}); err != nil {
				return 0, x.failed(err)
			}
			n, err := io.CopyN(w, x.out, size)
			if err != nil {
				return n, x.failed(err)
			}
			if err := x.answer(); err != nil {
				return n, err
			}
			_, _ = x.in.Write([]byte{0})
			return n, nil
		}, &meter{m: m, j: j})
		m.mu.Lock()
		f, used := dst, local
		m.mu.Unlock()
		if f != nil {
			if e := f.Close(); err == nil {
				err = here(e)
			}
			if err != nil {
				_ = root.Remove(used)
			}
		}
		if err == nil {
			m.update(j, false, func(t *Transfer) { t.Files++ })
		}
		return err
	})
}

// PutSCP sends one chosen file. A file with that name on the server is
// replaced; SCP cannot tell whether there is one.
func (m *Manager) PutSCP(term, to, id string) error {
	paths, err := m.picked(id)
	if err != nil {
		return err
	}
	if len(paths) != 1 {
		return errors.New("SCP moves one file at a time")
	}
	name := filepath.Base(paths[0])
	if strings.HasSuffix(to, "/") || strings.HasSuffix(to, ":") {
		to += name
	}
	if err := errors.Join(checkRemote(to), checkName(name)); err != nil {
		return err
	}
	if strings.ContainsFunc(name, unicode.IsControl) {
		return errors.New("the name is not valid")
	}
	err = m.begin("scp", term, name, to, true, nil, nil, func(j *job, _ *sftp.Client) error {
		src, err := os.Open(paths[0])
		if err != nil {
			return here(err)
		}
		defer src.Close()
		i, err := src.Stat()
		if err != nil {
			return here(err)
		}
		if !i.Mode().IsRegular() {
			return errors.New("SCP moves one file at a time")
		}
		m.update(j, true, func(t *Transfer) { t.Total = i.Size() })
		x, err := m.scp(j.ctx, term, "-t "+quoted(to))
		if err != nil {
			return err
		}
		defer func() { go x.s.Close() }()
		var started atomic.Bool
		_, err = m.copy(j, func(r *meter) (int64, error) {
			if err := x.answer(); err != nil {
				return 0, err
			}
			if _, err := fmt.Fprintf(x.in, "C0644 %d %s\n", i.Size(), name); err != nil {
				return 0, x.failed(err)
			}
			if err := x.answer(); err != nil {
				return 0, err
			}
			started.Store(true)
			n, err := io.CopyN(x.in, r, i.Size())
			if errors.Is(err, io.EOF) && n < i.Size() && r.ended {
				return n, errors.New("the file became shorter while it was sent")
			}
			if err != nil {
				// The server says why it stopped taking data.
				if why := x.answer(); why != nil {
					err = why
				}
				return n, err
			}
			if _, err := x.in.Write([]byte{0}); err != nil {
				return n, x.failed(err)
			}
			// Writing to flash can take long after the last byte has left.
			r.idle.Reset(10 * m.limit())
			if err := x.answer(); err != nil {
				return n, err
			}
			_ = x.in.Close() // the server has the file, and may have closed first
			return n, nil
		}, &meter{m: m, j: j, r: src})
		if err != nil && started.Load() {
			return fmt.Errorf("the file on the server is incomplete now: %w", plain(err))
		}
		if err == nil {
			m.update(j, false, func(t *Transfer) { t.Files++ })
		}
		return err
	})
	if err == nil {
		m.mu.Lock()
		delete(m.picks, id)
		m.mu.Unlock()
	}
	return err
}
