package credentials

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
)

// Unlock is what the user is asked to open. It never comes from a server.
type Unlock struct {
	Name   string // the password manager, and the file if there are several
	Detail string // why the last attempt failed
}

// Asker asks the user for a master password.
type Asker func(ctx context.Context, u Unlock) (*Secret, error)

type askerKey struct{}

// WithAsk lets password managers that are locked ask for their password.
func WithAsk(ctx context.Context, ask Asker) context.Context {
	return context.WithValue(ctx, askerKey{}, ask)
}

// AskerIn returns what WithAsk put there, or nil.
func AskerIn(ctx context.Context) Asker {
	ask, _ := ctx.Value(askerKey{}).(Asker)
	return ask
}

// ErrLocked is matched by text in the user interface (dialogs.tsx).
var ErrLocked = errors.New("the password manager is locked")

// ErrCancelled ends a login instead of leading to the next question.
var ErrCancelled = errors.New("authentication cancelled")

// openFor is how long a password manager stays open without being used.
var openFor atomic.Int64

func init() { SetOpenFor(15 * time.Minute) }

func SetOpenFor(d time.Duration) { openFor.Store(int64(d)) }

// box keeps what opens a password manager, in memory only.
type box struct {
	mu     sync.Mutex
	key    []byte
	locks  int // how many times it was locked
	used   time.Time
	timer  *time.Timer
	opened chan struct{} // closed when key is set
	busy   chan struct{} // one attempt at a time
	keep   time.Duration // instead of openFor, for tests
}

func newBox() *box {
	return &box{opened: make(chan struct{}), busy: make(chan struct{}, 1)}
}

// get returns a copy, or nil when it is locked.
func (b *box) get() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	// By the clock on the wall: a timer stands still while the computer sleeps.
	if b.key != nil && b.left() <= 0 {
		b.drop()
	}
	if b.key == nil {
		return nil
	}
	b.touch()
	return bytes.Clone(b.key)
}

func (b *box) touch() {
	b.used = time.Now().Round(0)
	if b.timer != nil {
		b.timer.Stop()
	}
	b.watch()
}

// left is measured by the clock on the wall.
func (b *box) left() time.Duration {
	keep := b.keep
	if keep == 0 {
		keep = time.Duration(openFor.Load())
	}
	return keep - time.Now().Round(0).Sub(b.used)
}

// watch looks at least once a minute, as the limit can be changed meanwhile.
func (b *box) watch() {
	b.timer = time.AfterFunc(min(b.left(), time.Minute), func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.key == nil {
			return
		}
		if b.left() <= 0 {
			b.drop()
			return
		}
		b.timer.Stop()
		b.watch()
	})
}

func (b *box) drop() {
	if b.key == nil {
		return
	}
	clear(b.key)
	b.key, b.opened = nil, make(chan struct{})
	b.timer.Stop()
}

func (b *box) lock() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.locks++ // also for an attempt that is on its way
	b.drop()
}

// lockIf forgets key, but not a newer one.
func (b *box) lockIf(key []byte) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if bytes.Equal(b.key, key) {
		b.drop()
	}
}

// set keeps key, unless the box was locked after locks was read.
func (b *box) set(key []byte, locks int) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.locks != locks {
		return false
	}
	b.drop()
	b.key = bytes.Clone(key)
	b.touch()
	close(b.opened)
	return true
}

// open returns the key, and asks the user for the password if there is none.
// Several terminals may ask at once; the first answer serves them all.
func (b *box) open(ctx context.Context, u Unlock, try func(context.Context, *Secret) ([]byte, error)) ([]byte, error) {
	for range 3 {
		if k := b.get(); k != nil {
			return k, nil
		}
		ask := AskerIn(ctx)
		if ask == nil {
			return nil, ErrLocked
		}
		b.mu.Lock()
		opened := b.opened
		b.mu.Unlock()
		waiting, stop := context.WithCancel(ctx)
		go func() {
			select {
			case <-opened:
				stop()
			case <-waiting.Done():
			}
		}()
		pw, err := ask(waiting, u)
		stop()
		b.mu.Lock()
		locks := b.locks
		b.mu.Unlock()
		if k := b.get(); k != nil {
			pw.Wipe()
			return k, nil
		}
		if err != nil {
			return nil, err
		}
		k, err := b.attempt(ctx, pw, locks, try)
		var refused *exec.ExitError
		if err == nil || !errors.As(err, &refused) {
			return k, err
		}
		u.Detail = err.Error()
	}
	return nil, errors.New(u.Detail)
}

func (b *box) attempt(ctx context.Context, pw *Secret, locks int, try func(context.Context, *Secret) ([]byte, error)) ([]byte, error) {
	defer pw.Wipe()
	select {
	case b.busy <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-b.busy }()
	if k := b.get(); k != nil {
		return k, nil
	}
	if bytes.ContainsFunc(pw.Bytes(), unicode.IsControl) {
		return nil, errors.New("the password has control characters or more than one line")
	}
	k, err := try(ctx, pw)
	if err != nil {
		return nil, err
	}
	if !b.set(k, locks) {
		clear(k)
		return nil, ErrLocked
	}
	return k, nil
}

// ---- the programs ----

// find looks for a program in PATH and in the given places.
func find(missing string, name string, places ...string) (string, error) {
	if p, err := FindProgram(name); err == nil {
		return p, nil
	}
	for _, p := range places {
		if p, err := exec.LookPath(p); err == nil {
			return p, nil
		}
	}
	return "", errors.New(missing)
}

// program runs a password manager's own command line program.
type program struct {
	name, bin string
	env       []string
	in        []byte
}

func (p program) run(ctx context.Context, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute) // someone may have to touch a key
	defer cancel()
	cmd := exec.CommandContext(ctx, p.bin, args...)
	cmd.WaitDelay = 2 * time.Second
	// Started from the Finder there is a short PATH, and programs made with
	// Node need to find it. It is normally next to them.
	cmd.Env = append(os.Environ(), "PATH="+filepath.Dir(p.bin)+string(os.PathListSeparator)+os.Getenv("PATH"))
	cmd.Env = append(cmd.Env, p.env...)
	cmd.Stdin = bytes.NewReader(p.in)
	Quiet(cmd)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if ctx.Err() != nil {
		clear(out)
		return nil, fmt.Errorf("%s: %w", p.name, ctx.Err())
	}
	if err != nil {
		clear(out)
		return nil, &failed{p.name, tidy(stderr.String()), err}
	}
	return out, nil
}

// failed is an answer from a program. Its text is shown to the user.
type failed struct {
	name, text string
	err        error
}

func (f *failed) Unwrap() error { return f.err }
func (f *failed) Error() string {
	if f.text == "" {
		return f.name + ": " + f.err.Error()
	}
	return f.name + ": " + f.text
}

func tidy(s string) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if r != '\n' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, "")))
	if r := []rune(s); len(r) > 500 {
		s = string(r[:500])
	}
	return s
}

// line removes the line break that a program puts after a value.
func line(b []byte) []byte {
	return bytes.TrimSuffix(bytes.TrimSuffix(b, []byte("\n")), []byte("\r"))
}

func value(name string, b []byte) (*Secret, error) {
	if len(b) == 0 {
		return nil, errors.New(name + ": the field is empty")
	}
	return NewSecret(b), nil
}
