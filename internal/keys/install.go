package keys

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// The server's own shell may be of any kind, so sh does the work. The key goes
// in on standard input and is never part of a command.
const (
	readKeys = `exec sh -c 'cd || exit 1; [ -e .ssh/authorized_keys ] || exit 0; cat .ssh/authorized_keys'`
	// Without a new line at the end the key would become part of the last one.
	addKey = `exec sh -c 'umask 077; cd && mkdir -p .ssh && { [ ! -s .ssh/authorized_keys ] || [ -z "$(tail -c 1 .ssh/authorized_keys)" ] || echo >> .ssh/authorized_keys; } && cat >> .ssh/authorized_keys || exit 1; if command -v restorecon > /dev/null 2>&1; then restorecon -F .ssh .ssh/authorized_keys > /dev/null 2>&1; fi; exit 0'`
)

// Install lets a public key log in as the user that is logged in now. It
// returns false if the server already had the key.
func Install(ctx context.Context, c *ssh.Client, line string, limit time.Duration) (bool, error) {
	pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(line))
	if err != nil {
		return false, errors.New("this is not a public key")
	}
	if strings.ContainsAny(line, "\r\n") {
		return false, errors.New("this is not a public key")
	}
	old, err := run(ctx, c, readKeys, "", limit)
	if err != nil {
		return false, err
	}
	if has(old, pub) {
		return false, nil
	}
	if _, err := run(ctx, c, addKey, line+"\n", limit); err != nil {
		return false, err
	}
	// Some equipment accepts any command and does nothing.
	if old, err = run(ctx, c, readKeys, "", limit); err != nil {
		return false, fmt.Errorf("the key may have been added, but this could not be checked; try again: %w", err)
	}
	if !has(old, pub) {
		return false, errors.New("the server did not keep the key")
	}
	return true, nil
}

func has(file []byte, want ssh.PublicKey) bool {
	for len(file) > 0 {
		p, _, options, rest, err := ssh.ParseAuthorizedKey(file)
		if err != nil {
			return false
		}
		// One with options may be limited to a command or an address.
		if len(options) == 0 && bytes.Equal(p.Marshal(), want.Marshal()) {
			return true
		}
		file = rest
	}
	return false
}

func run(ctx context.Context, c *ssh.Client, cmd, in string, limit time.Duration) ([]byte, error) {
	ctx, cancel := context.WithTimeoutCause(ctx, limit, errors.New("the server does not answer"))
	defer cancel()
	type result struct {
		out []byte
		err error
	}
	done := make(chan result, 1)
	opened := make(chan *ssh.Session, 1)
	go func() {
		s, err := c.NewSession()
		if err != nil {
			done <- result{nil, err}
			return
		}
		opened <- s
		defer s.Close()
		out := &limited{left: 4 << 20}
		msg := &limited{left: 4 << 10}
		s.Stdout, s.Stderr = out, msg
		// A server that ends without reading is no error by itself, which it
		// would be if the session copied the input.
		w, err := s.StdinPipe()
		if err == nil {
			err = s.Start(cmd)
		}
		if err == nil {
			go func() { io.WriteString(w, in); w.Close() }()
			err = s.Wait()
		}
		if err != nil {
			var e *ssh.ExitError
			if !errors.As(err, &e) {
				done <- result{nil, err}
				return
			}
			err = errors.New("the server could not run the commands that are needed")
			if m := clean(strings.ReplaceAll(msg.String(), "\n", " ")); m != "" {
				err = fmt.Errorf("%w: %s", err, m)
			}
		}
		done <- result{out.Bytes(), err}
	}()
	select {
	case r := <-done:
		return r.out, r.err
	case <-ctx.Done():
		select {
		case s := <-opened:
			go s.Close()
		default:
		}
		return nil, context.Cause(ctx)
	}
}

// limited keeps the start and throws the rest away.
type limited struct {
	bytes.Buffer
	left int
}

func (l *limited) Write(b []byte) (int, error) {
	n := min(len(b), l.left)
	l.left -= n
	l.Buffer.Write(b[:n])
	return len(b), nil
}
