package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestLock(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	c, err := NewCore(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	s := NewSystemService(c)
	if s.LockNow() == nil || c.Locked() {
		t.Error("locked without a password")
	}
	for _, bad := range []struct {
		pw  string
		min int
	}{{"", 5}, {"short", 5}, {strings.Repeat("x", 300), 5}, {"long enough", -1}, {"long enough", 2000}} {
		if s.SetLock(ctx, "", bad.pw, bad.min) == nil {
			t.Error("accepted", bad)
		}
	}
	if err := s.SetLock(ctx, "", "correct horse", 10); err != nil {
		t.Fatal(err)
	}
	v, _ := c.DB.Setting(ctx, lockKey)
	if v == "" || strings.Contains(v, "correct") {
		t.Error("stored:", v)
	}
	if s.SetLock(ctx, "wrong", "another one", 10) == nil || s.RemoveLock(ctx, "") == nil {
		t.Error("changed without the password")
	}
	c.guard.wrong = 0
	if err := s.SetLock(ctx, "correct horse", "", 20); err != nil || s.LockState() != (LockState{Set: true, Minutes: 20}) {
		t.Error(err, s.LockState())
	}
	if err := s.LockNow(); err != nil || !c.Locked() {
		t.Error(err)
	}
	if s.RemoveLock(ctx, "correct horse") == nil || s.SetLock(ctx, "correct horse", "another one", 0) == nil {
		t.Error("changed while it was locked")
	}
	if err := s.Unlock(ctx, "Correct horse"); !errors.Is(err, errLockPassword) || !c.Locked() {
		t.Error(err)
	}
	s.Active() // moving the mouse does not open it
	if !c.Locked() {
		t.Error("open")
	}
	if err := s.Unlock(ctx, "correct horse"); err != nil || c.Locked() {
		t.Error(err)
	}
	c.Close()

	// The next start is locked, and guessing gets slower.
	if c, err = NewCore(ctx, dir); err != nil {
		t.Fatal(err)
	}
	s = NewSystemService(c)
	if !c.Locked() {
		t.Fatal("it started open")
	}
	for range 3 {
		s.Unlock(ctx, "guess")
	}
	if err := s.Unlock(ctx, "correct horse"); err == nil || !strings.HasPrefix(err.Error(), "wait") {
		t.Error("no wait", err)
	}
	c.guard.again = time.Time{}
	if err := s.Unlock(ctx, "correct horse"); err != nil {
		t.Error(err)
	}
	c.DB.SetSetting(ctx, lockKey, "{damaged")
	c.Close()

	// What cannot be read does not open the door.
	if c, err = NewCore(ctx, dir); err != nil {
		t.Fatal(err)
	}
	s = NewSystemService(c)
	if !c.Locked() || s.Unlock(ctx, "") == nil || s.Unlock(ctx, "correct horse") == nil {
		t.Error("open")
	}
	if err := c.ForgetLock(ctx); err != nil || c.Locked() || s.LockState().Set {
		t.Error(err)
	}
	c.Close()
}

func TestLocksWithoutUse(t *testing.T) {
	ctx, c := context.Background(), core(t)
	s := NewSystemService(c)
	s.SetLock(ctx, "", "correct horse", 5)
	set := func(ago time.Duration) {
		c.guard.mu.Lock()
		c.guard.used = wall().Add(-ago)
		c.guard.mu.Unlock()
	}
	set(4 * time.Minute)
	c.idle()
	if c.Locked() {
		t.Error("too early")
	}
	set(6 * time.Minute) // such as after a sleep; the first touch is too late
	s.Active()
	if !c.Locked() {
		t.Error("open")
	}
	s.Unlock(ctx, "correct horse")
	c.idle()
	if c.Locked() {
		t.Error("locked at once")
	}
	set(-time.Hour) // the clock was set back
	c.idle()
	if !c.Locked() {
		t.Error("open")
	}
	s.Unlock(ctx, "correct horse")
	s.SetLock(ctx, "correct horse", "", 0)
	set(100 * time.Hour)
	c.idle()
	if c.Locked() {
		t.Error("never is never")
	}
	if err := s.RemoveLock(ctx, "correct horse"); err != nil || s.LockState().Set {
		t.Error(err)
	}
}

func TestForgetLockArgument(t *testing.T) {
	if _, err := ParseArgs([]string{"--forget-lock"}); !errors.Is(err, ErrForgetLock) {
		t.Error(err)
	}
	if _, err := ParseArgs([]string{"--forget-lock", "x"}); err == nil || errors.Is(err, ErrForgetLock) {
		t.Error(err)
	}
}

// It may lock at the same moment as the lock is turned off.
func TestRemoveWhileItLocks(t *testing.T) {
	ctx, c := context.Background(), core(t)
	s := NewSystemService(c)
	for range 5 {
		if err := s.SetLock(ctx, "", "correct horse", 1); err != nil {
			t.Fatal(err)
		}
		stop := make(chan struct{})
		done := make(chan struct{})
		go func() {
			defer close(done)
			for {
				select {
				case <-stop:
					return
				default:
					_ = c.LockApp()
					time.Sleep(time.Millisecond)
				}
			}
		}()
		for s.LockState().Set {
			_ = s.Unlock(ctx, "correct horse")
			_ = s.RemoveLock(ctx, "correct horse")
		}
		close(stop)
		<-done
		if c.Locked() {
			t.Fatal("locked without a password")
		}
	}
	if err := c.guard.check("x"); err == nil {
		t.Error("open")
	}
}

func TestForgetLine(t *testing.T) {
	for _, x := range [][3]string{
		{"darwin", "/Applications/GeekTerm.app/Contents/MacOS/GeekTerm", "open -a '/Applications/GeekTerm.app' --args --forget-lock"},
		{"darwin", "/Users/o'b/Geek $(x).app/Contents/MacOS/GeekTerm", `open -a '/Users/o'\''b/Geek $(x).app' --args --forget-lock`},
		{"windows", `C:\Program Files\GeekTerm\GeekTerm.exe`, `"C:\Program Files\GeekTerm\GeekTerm.exe" --forget-lock`},
		{"linux", "/opt/geek term", "'/opt/geek term' --forget-lock"},
	} {
		if got := forgetLine(x[0], x[1]); got != x[2] {
			t.Error(got)
		}
	}
}
