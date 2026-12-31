package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/cloud"
	"github.com/geekterm/geekterm/internal/sessions"
	"github.com/zalando/go-keyring"
)

func (m *machine) waitFor(d time.Duration) {
	m.Sync.one.Lock()
	m.Sync.wait = d
	m.Sync.one.Unlock()
}

func placeholder(p string) string {
	return filepath.Join(filepath.Dir(p), "."+filepath.Base(p)+".icloud")
}

// unread puts something in the place of a file that cannot be read now.
func unread(t *testing.T, p, how string) {
	t.Helper()
	switch how {
	case "placeholder":
		must(0, os.WriteFile(placeholder(p), nil, 0o600))
		must(0, os.Remove(p))
	case "newer": // cannot be read for another reason
		must(0, os.WriteFile(p, []byte("GTSYNC2\nwhat is newer"), 0o600))
	}
}

func arrives(p string, whole []byte) {
	must(0, os.WriteFile(p+"-", whole, 0o600))
	must(0, os.Rename(p+"-", p))
	_ = os.Remove(placeholder(p))
}

func there(p string) bool { _, err := os.Lstat(p); return err == nil }

// The database is from an old backup, and the newer file of this computer is
// only in the cloud. Another computer can be read.
func TestSyncWaitsForItsOwnFile(t *testing.T) {
	for _, how := range []string{"placeholder", "newer"} {
		t.Run(how, func(t *testing.T) {
			ctx := context.Background()
			r, b, x, whole, dir := restored(t)
			p := fileOf(dir, r)
			unread(t, p, how)
			y := b.add(sessions.Session{Name: "of b", Host: "h"})
			_ = b.syn.Now(ctx)
			for range 2 {
				if r.syn.Now(ctx) == nil {
					t.Error("it does not say that it waits")
				}
			}
			if r.get(y.ID) == nil {
				t.Error("nothing comes from the others")
			}
			if r.syn.State().Damaged {
				t.Error("it asks at once")
			}
			must(0, r.syn.Stop(ctx, false))
			if how == "placeholder" && there(p) || how == "newer" && string(must(os.ReadFile(p))) != "GTSYNC2\nwhat is newer" {
				t.Fatal("written over")
			}
			// On again it still waits, and goes on by itself.
			must(0, r.syn.Start(ctx, dir, syncPass, true))
			arrives(p, whole)
			rounds(2, r, b)
			if r.get(x.ID) == nil || b.get(x.ID) == nil || r.syn.State().Error != "" {
				t.Error("what was only in the file is gone", r.syn.State())
			}
		})
	}
}

// It does not come. Only then the window asks, and the user decides.
func TestSyncAsksWhenItsOwnFileDoesNotCome(t *testing.T) {
	ctx := context.Background()
	r, b, _, _, dir := restored(t)
	p := fileOf(dir, r)
	unread(t, p, "placeholder")
	r.waitFor(time.Hour)
	_ = r.syn.Now(ctx)
	if r.syn.State().Damaged {
		t.Error("it asks at once")
	}
	r.waitFor(0)
	told := false
	r.Sync.one.Lock()
	r.Sync.emit = func() { told = true }
	r.Sync.one.Unlock()
	if err := r.syn.Now(ctx); !errors.Is(err, cloud.ErrFetch) || !r.syn.State().Damaged || !told {
		t.Fatal("it does not ask", err, r.syn.State(), told)
	}
	z := r.add(sessions.Session{Name: "of r", Host: "h"})
	must(0, r.syn.Remake(ctx))
	if !there(p) || there(placeholder(p)) || r.syn.State().Damaged {
		t.Error("not made again")
	}
	if l := must(filepath.Glob(filepath.Join(filepath.Dir(p), "."+filepath.Base(p)+".damaged-*.icloud"))); len(l) != 1 {
		t.Error("the one in the cloud is not kept", l)
	}
	b.sync()
	if b.get(z.ID) == nil {
		t.Error("nothing is sent")
	}
}

// The cloud program removes the placeholder before it puts the file there. A
// file that is really gone is written again soon after.
func TestSyncLooksTwiceWhenThePlaceholderIsGone(t *testing.T) {
	ctx := context.Background()
	r, b, _, _, dir := restored(t)
	r.Sync.stop() // the first look of the program itself may come in between
	<-r.Sync.done
	p := fileOf(dir, r)
	unread(t, p, "placeholder")
	_ = r.syn.Now(ctx)
	must(0, os.Remove(placeholder(p)))
	_ = r.syn.Now(ctx)
	if there(p) {
		t.Error("written before the file could come")
	}
	r.sync()
	b.sync()
	if !there(p) || r.syn.State().Damaged {
		t.Error("it waits for nothing")
	}
}

// A conflict copy of its own file is not the file.
func TestSyncWaitsBesideACopyOfItsOwnFile(t *testing.T) {
	ctx := context.Background()
	r, _, _, whole, dir := restored(t)
	p := fileOf(dir, r)
	unread(t, p, "placeholder")
	_ = r.syn.Now(ctx)
	must(0, os.WriteFile(filepath.Join(filepath.Dir(p), r.Sync.conf.Device+" 2.gtsync"), whole, 0o600))
	r.add(sessions.Session{Name: "of r", Host: "h"})
	for range 2 {
		_ = r.syn.Now(ctx)
	}
	if there(p) {
		t.Error("it did not wait")
	}
}

// What it has had in this run is here, and may be replaced.
func TestSyncGoesOnWhenItsFileIsEvicted(t *testing.T) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a, b := newMachine(t), newMachine(t)
	a.start(dir, false)
	b.start(dir, true)
	unread(t, fileOf(dir, a), "placeholder")
	x := a.add(sessions.Session{Name: "s", Host: "h"})
	_ = a.syn.Now(ctx)
	_ = os.Remove(placeholder(fileOf(dir, a)))
	b.sync()
	if b.get(x.ID) == nil {
		t.Error("it waits for what it knows")
	}
}
