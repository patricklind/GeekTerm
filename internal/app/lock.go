package app

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/argon2"
)

// The lock hides the windows from someone who passes by. It does not encrypt
// anything: whoever can use the account on this computer can read its files.

const lockKey = "lock"

// savedLock holds what a password can be checked against, not the password.
type savedLock struct {
	Salt    []byte `json:"salt"`
	Hash    []byte `json:"hash"`
	Minutes int    `json:"minutes"` // without use before it locks; 0 is never
}

type guard struct {
	mu     sync.Mutex
	saved  *savedLock // nil without a password
	locked bool
	used   time.Time // by the wall clock, which also runs while the computer sleeps
	wrong  int
	again  time.Time // no attempt before this
	stop   chan struct{}
	once   sync.Once
	open   map[*int]context.CancelCauseFunc // what must not go on once it is locked
}

// LockState is what the interface knows.
type LockState struct {
	Set     bool `json:"set"`
	Locked  bool `json:"locked"`
	Minutes int  `json:"minutes"`
}

var errLockPassword = errors.New("the password is wrong")

func hashLock(password string, salt []byte) []byte {
	return argon2.IDKey([]byte(password), salt, 3, 64<<10, 4, 32)
}

func wall() time.Time { return time.Now().Round(0) }

// startLock reads the lock. With a password the program starts locked.
func (c *Core) startLock(ctx context.Context) error {
	c.guard.stop = make(chan struct{})
	v, err := c.DB.Setting(ctx, lockKey)
	if err != nil || v == "" {
		return err
	}
	x := &savedLock{}
	if json.Unmarshal([]byte(v), x) != nil {
		x = &savedLock{} // no password fits, which is better than an open door
	}
	c.guard.saved, c.guard.locked, c.guard.used = x, true, wall()
	return nil
}

// watchLock locks after a time without use.
func (c *Core) watchLock() {
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
			c.idle()
		case <-c.guard.stop:
			return
		}
	}
}

func (c *Core) idle() {
	g := &c.guard
	g.mu.Lock()
	// A clock that was set back must not keep it open.
	since := wall().Sub(g.used)
	late := g.saved != nil && !g.locked && g.saved.Minutes > 0 && (since >= time.Duration(g.saved.Minutes)*time.Minute || since < -time.Minute)
	g.mu.Unlock()
	if late {
		_ = c.LockApp()
	}
}

func (c *Core) Locked() bool {
	c.guard.mu.Lock()
	defer c.guard.mu.Unlock()
	return c.guard.locked
}

var errLocked = errors.New("GeekTerm is locked")

// whileOpen gives a context that ends when GeekTerm is locked.
func (c *Core) whileOpen(ctx context.Context) (context.Context, func(), error) {
	g := &c.guard
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.locked {
		return nil, nil, errLocked
	}
	ctx, cancel := context.WithCancelCause(ctx)
	if g.open == nil {
		g.open = map[*int]context.CancelCauseFunc{}
	}
	key := new(int)
	g.open[key] = cancel
	return ctx, func() {
		cancel(nil)
		g.mu.Lock()
		defer g.mu.Unlock()
		delete(g.open, key)
	}, nil
}

// LockApp hides all windows and forgets passwords. Connections stay.
func (c *Core) LockApp() error {
	g := &c.guard
	g.mu.Lock()
	if g.saved == nil {
		g.mu.Unlock()
		return errors.New("choose a password for the lock first")
	}
	was := g.locked
	g.locked = true
	for _, end := range g.open {
		end(errLocked)
	}
	g.mu.Unlock()
	if !was {
		c.plans.halt(errLockedRun)
		c.Lock()
		changed(lockKey)
	}
	return nil
}

// check compares a password. Wrong ones make the next attempt wait.
func (g *guard) check(password string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if left := g.again.Sub(time.Now()); left > 0 {
		return fmt.Errorf("wait %d seconds before the next attempt", int(left/time.Second)+1)
	}
	if g.saved != nil && len(g.saved.Hash) == 32 && subtle.ConstantTimeCompare(hashLock(password, g.saved.Salt), g.saved.Hash) == 1 {
		g.wrong = 0
		return nil
	}
	if g.wrong++; g.wrong >= 3 {
		g.again = time.Now().Add(min(time.Minute, time.Second<<min(g.wrong-2, 6)))
	}
	return errLockPassword
}

func (s *SystemService) LockState() LockState {
	g := &s.c.guard
	g.mu.Lock()
	defer g.mu.Unlock()
	x := LockState{Set: g.saved != nil, Locked: g.locked}
	if g.saved != nil {
		x.Minutes = g.saved.Minutes
	}
	return x
}

// LockNow locks. It fails when there is no password.
func (s *SystemService) LockNow() error { return s.c.LockApp() }

// Active tells that somebody uses the program. After too long a time it is
// too late, such as when the computer has been asleep.
func (s *SystemService) Active() {
	s.c.idle()
	g := &s.c.guard
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.locked {
		g.used = wall()
	}
}

func (s *SystemService) Unlock(ctx context.Context, password string) error {
	g := &s.c.guard
	g.mu.Lock()
	locked := g.locked
	g.mu.Unlock()
	if !locked {
		return nil
	}
	if err := g.check(password); err != nil {
		if errors.Is(err, errLockPassword) {
			_ = s.c.DB.Audit(ctx, "lock.wrong", "")
		}
		return err
	}
	g.mu.Lock()
	g.locked, g.used = false, wall()
	g.mu.Unlock()
	_ = s.c.DB.Audit(ctx, "lock.opened", "")
	changed(lockKey)
	return nil
}

// SetLock chooses a password and a time. The one in use must be given. An
// empty new password keeps it.
func (s *SystemService) SetLock(ctx context.Context, now, next string, minutes int) error {
	if minutes < 0 || minutes > 24*60 {
		return errors.New("the time before locking must be between 0 and 1440 minutes")
	}
	s.c.desk.Lock()
	defer s.c.desk.Unlock()
	g := &s.c.guard
	old, err := s.mayChangeLock(now)
	if err != nil {
		return err
	}
	x := &savedLock{Minutes: minutes}
	switch {
	case next == "" && old != nil:
		x.Salt, x.Hash = old.Salt, old.Hash
	case len([]rune(next)) < 6 || len(next) > 256:
		return errors.New("the password must have at least 6 characters")
	default:
		x.Salt = make([]byte, 16)
		rand.Read(x.Salt)
		x.Hash = hashLock(next, x.Salt)
	}
	if err := s.put(ctx, lockKey, x); err != nil {
		return err
	}
	g.mu.Lock()
	g.saved, g.used = x, wall()
	g.mu.Unlock()
	_ = s.c.DB.Audit(ctx, "lock.set", "")
	changed(lockKey)
	return nil
}

// RemoveLock turns the lock off.
func (s *SystemService) RemoveLock(ctx context.Context, now string) error {
	s.c.desk.Lock()
	defer s.c.desk.Unlock()
	if _, err := s.mayChangeLock(now); err != nil {
		return err
	}
	if err := s.c.DB.SetSetting(ctx, lockKey, ""); err != nil {
		return err
	}
	s.c.guard.mu.Lock()
	s.c.guard.saved, s.c.guard.locked = nil, false // it may have locked meanwhile
	s.c.guard.mu.Unlock()
	_ = s.c.DB.Audit(ctx, "lock.removed", "")
	changed(lockKey)
	return nil
}

// ForgetLockLine is what to type to start GeekTerm without the lock. It is only
// shown: whoever is at a locked window must do it outside of it.
func (s *SystemService) ForgetLockLine() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return forgetLine(runtime.GOOS, exe), nil
}

func forgetLine(system, exe string) string {
	if system == "windows" {
		return `"` + exe + `" --forget-lock`
	}
	quoted := func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
	// Started like this it belongs to no terminal, and stays when that is closed.
	if app, _, ok := strings.Cut(exe, ".app/Contents/MacOS/"); ok && system == "darwin" {
		return "open -a " + quoted(app+".app") + " --args --forget-lock"
	}
	return quoted(exe) + " --forget-lock"
}

func (s *SystemService) mayChangeLock(now string) (*savedLock, error) {
	g := &s.c.guard
	g.mu.Lock()
	old, locked := g.saved, g.locked
	g.mu.Unlock()
	if locked {
		return nil, errors.New("GeekTerm is locked")
	}
	if old == nil {
		return nil, nil
	}
	return old, g.check(now)
}

// ForgetLock is for a password that nobody remembers. It is chosen on the
// command line when the program is not running.
func (c *Core) ForgetLock(ctx context.Context) error {
	if err := c.DB.SetSetting(ctx, lockKey, ""); err != nil {
		return err
	}
	c.guard.mu.Lock()
	c.guard.saved, c.guard.locked = nil, false
	c.guard.mu.Unlock()
	return c.DB.Audit(ctx, "lock.forgotten", "")
}
