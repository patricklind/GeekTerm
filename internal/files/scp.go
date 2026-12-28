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
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"

	"golang.org/x/crypto/ssh"

	"github.com/pkg/sftp"
)

// SCP is for equipment without SFTP. It has no way to list a folder or to ask
// whether a file exists, so it moves files whose names
// are known, each with a run of the program of its own.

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
			return 0, errors.New("this is a folder; SCP moves only files")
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

// mostSCP is how many files go at a time. The list of transfers keeps as many,
// so none that failed goes out of sight.
const mostSCP = keptPerTerm

var errMostSCP = fmt.Errorf("at most %d files can be moved at a time", mostSCP)

// GetSCP copies files to a folder on this computer, one after the other. The
// names are those that were asked for, whatever the server calls them. Nothing
// starts if one of them is not valid.
func (m *Manager) GetSCP(term string, from []string, to string) error {
	if len(from) == 0 {
		return errors.New("nothing is selected")
	}
	if len(from) > mostSCP {
		return errMostSCP
	}
	for _, f := range from {
		if err := errors.Join(checkRemote(f), checkName(remoteBase(f))); err != nil {
			return fmt.Errorf("%s: %w", clean(f), plain(err))
		}
	}
	for _, f := range from {
		if err := m.getSCP(term, f, to); err != nil {
			return err
		}
	}
	return nil
}

func (m *Manager) getSCP(term, from, to string) error {
	name := remoteBase(from)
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

// PutSCP sends the chosen files, one after the other. Several need a folder to
// go to. A file with the same name on the server is replaced; SCP cannot tell
// whether there is one.
func (m *Manager) PutSCP(term, to, id string) error {
	paths, err := m.picked(id)
	if err != nil {
		return err
	}
	if len(paths) > mostSCP {
		return errMostSCP
	}
	folder := strings.HasSuffix(to, "/") || strings.HasSuffix(to, ":")
	if len(paths) > 1 && !folder {
		return errors.New("several files need a folder on the server that ends with / or :")
	}
	goal := make([]string, len(paths))
	for i, p := range paths {
		name := filepath.Base(p)
		if goal[i] = to; folder {
			goal[i] += name
		}
		err := errors.Join(checkRemote(goal[i]), checkName(name))
		if err == nil && strings.ContainsFunc(name, unicode.IsControl) {
			err = errors.New("the name is not valid")
		}
		if err == nil && slices.Contains(goal[:i], goal[i]) {
			err = errors.New("two of the files have the same name")
		}
		if err != nil {
			return fmt.Errorf("%s: %w", clean(name), plain(err))
		}
	}
	for i, p := range paths {
		if err := m.putSCP(term, p, goal[i]); err != nil {
			return err
		}
	}
	m.mu.Lock()
	delete(m.picks, id)
	m.mu.Unlock()
	return nil
}

func (m *Manager) putSCP(term, from, to string) error {
	name := filepath.Base(from)
	return m.begin("scp", term, name, to, true, nil, nil, func(j *job, _ *sftp.Client) error {
		src, err := os.Open(from)
		if err != nil {
			return here(err)
		}
		defer src.Close()
		i, err := src.Stat()
		if err != nil {
			return here(err)
		}
		if !i.Mode().IsRegular() {
			return errors.New("this is not a file")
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
}
