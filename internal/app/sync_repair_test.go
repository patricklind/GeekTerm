package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/cloud"
	"github.com/geekterm/geekterm/internal/sessions"
	"github.com/zalando/go-keyring"
)

func (m *machine) mendAfter(d time.Duration) {
	m.Sync.one.Lock()
	m.Sync.mend = d
	m.Sync.one.Unlock()
}

// The only file in the folder is damaged. It is made again from what is here,
// and the damaged one is kept.
func TestSyncMendsItsOwnFile(t *testing.T) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a := newMachine(t)
	x := a.add(sessions.Session{Name: "s", Host: "one"})
	cmds(a, "c")
	a.start(dir, false)
	p := fileOf(dir, a)
	kept := func() (l []string) { l, _ = filepath.Glob(p + ".damaged-*"); return }
	whole := must(os.ReadFile(p))
	flipped := append([]byte{}, whole...)
	flipped[len(flipped)-1] ^= 1

	// It may be on its way: first it waits, and touches nothing.
	must(0, os.WriteFile(p, flipped, 0o600))
	if err := a.syn.Now(ctx); !errors.Is(err, cloud.ErrDamaged) || len(kept()) != 0 {
		t.Fatal(err, kept())
	}
	a.mendAfter(0)
	for i, bad := range []string{string(flipped), string(whole[:len(whole)/2]), string(whole[:20]), ""} {
		must(0, os.WriteFile(p, []byte(bad), 0o600))
		e := a.get(x.ID)
		e.Host += "x" // changed while it could not be sent
		a.add(*e)
		must(0, a.syn.Now(ctx))
		l := kept()
		if len(l) != i+1 || string(must(os.ReadFile(l[i]))) != bad {
			t.Fatal("the damaged file is not kept", l)
		}
		if a.get(x.ID).Host != e.Host || names(a) != "c," || a.syn.State().Error != "" {
			t.Fatal("local data was changed", a.get(x.ID), names(a), a.syn.State())
		}
		time.Sleep(2 * time.Millisecond)
	}
	// Another computer can use what was made.
	b := newMachine(t)
	b.start(dir, true)
	if s := b.get(x.ID); s == nil || s.Host != "onexxxx" || names(b) != "c," {
		t.Fatal(s, names(b))
	}
	// With others there the damaged file is kept too.
	must(0, os.WriteFile(p, flipped, 0o600))
	a.sync()
	if len(kept()) != 5 {
		t.Fatal(kept())
	}
	// It does not go on for ever.
	must(0, os.WriteFile(p, flipped, 0o600))
	if err := a.syn.Now(ctx); err == nil || !strings.Contains(err.Error(), "several times") || len(kept()) != 5 {
		t.Fatal(err, kept())
	}
	if a.get(x.ID) == nil {
		t.Fatal("deleted something")
	}
	for _, l := range kept() {
		must(0, os.Remove(l))
	}
	a.sync()
	// Another key or a newer version is not damage.
	must(0, b.syn.Stop(ctx, false))
	for _, l := range must(filepath.Glob(filepath.Join(dir, cloud.Name, "*.gtsync"))) {
		if l != p {
			must(0, os.Remove(l))
		}
	}
	must(0, os.WriteFile(p, append([]byte("GTSYNC2\n"), whole[8:]...), 0o600))
	n := len(kept())
	if err := a.syn.Now(ctx); !errors.Is(err, cloud.ErrNewer) || len(kept()) != n {
		t.Fatal(err)
	}
	// Turned off for all, it leaves nothing.
	must(0, a.syn.Stop(ctx, true))
	if _, err := os.Stat(filepath.Join(dir, cloud.Name)); err == nil {
		t.Error("files are left")
	}
}
