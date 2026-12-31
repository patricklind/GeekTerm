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
	"github.com/geekterm/geekterm/internal/credentials"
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

// Commands, keys and notes that only b had stay when a newer list, made before
// b joined, comes after it.
func joinsEarly(t *testing.T, again bool) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a, b, c := newMachine(t), newMachine(t), newMachine(t)
	cmds(a, "v1", "dropped")
	must(0, a.sys.SaveScratchpad(ctx, "one"))
	a.start(dir, false)
	c.start(dir, true)
	a.sync()
	if again {
		b.start(dir, true)
		a.sync()
		c.sync()
		must(0, b.syn.Stop(ctx, false))
		cmds(b, "v1", "dropped", "b")
	} else {
		cmds(b, "b")
	}
	time.Sleep(3 * time.Millisecond)
	cmds(a, "v2")
	must(0, a.sys.SaveScratchpad(ctx, "two"))
	a.sync() // c is off since
	must(0, b.sys.SaveScratchpad(ctx, "notes of b"))
	at := fileOf(dir, a)
	must(0, os.Rename(at, at+"-late"))
	time.Sleep(3 * time.Millisecond)
	b.start(dir, true)
	b.sync()
	b.sync()
	must(0, os.Rename(at+"-late", at))
	for range 3 {
		b.sync()
		a.sync()
		c.sync()
	}
	for n, m := range map[string]*machine{"a": a, "b": b, "c": c} {
		if names(m) != "v2,b," {
			t.Error(n, names(m))
		}
		if p := must(m.sys.Scratchpad(ctx)); p != "two\n\nnotes of b" {
			t.Errorf("%s %q", n, p)
		}
	}
	// What is removed afterwards does not come back.
	time.Sleep(3 * time.Millisecond)
	cmds(a, "v2")
	for range 2 {
		a.sync()
		b.sync()
		c.sync()
	}
	if names(a) != "v2," || names(b) != "v2," || names(c) != "v2," {
		t.Error("it came back", names(a), names(b), names(c))
	}
}
func TestSyncJoinsEarlyKeepsItsOwn(t *testing.T)     { joinsEarly(t, false) }
func TestSyncComesBackEarlyKeepsItsOwn(t *testing.T) { joinsEarly(t, true) }

// a deletes a profile while b, which a does not know yet, has begun to use it.
func TestSyncKeepsAProfileThatIsUsed(t *testing.T) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a, b := newMachine(t), newMachine(t)
	used, free := &credentials.Profile{Name: "used", Username: "u"}, &credentials.Profile{Name: "free", Username: "f"}
	must(0, a.Profiles.Save(ctx, used))
	must(0, a.Profiles.Save(ctx, free))
	a.start(dir, false)
	b.start(dir, true)
	own := map[string]string{}
	for _, id := range []string{used.ID, free.ID} {
		p := must(b.Profiles.Get(ctx, id))
		p.PasswordRef = must(credentials.Keychain{}.Store("secret of b"))
		own[id] = p.PasswordRef
		must(0, b.Profiles.Save(ctx, p))
	}
	b.sync()
	a.sync()
	x := b.add(sessions.Session{Name: "s", Host: "h", Settings: sessions.Settings{CredentialID: &used.ID}})
	must(0, a.Profiles.Delete(ctx, used.ID))
	must(0, a.Profiles.Delete(ctx, free.ID))
	a.sync()
	b.sync()
	if s := b.syn.State().Skipped; len(s) != 1 || !strings.HasPrefix(s[0], "used: ") {
		t.Error("it was not told", s)
	}
	for range 2 {
		a.sync()
		b.sync()
	}
	p, err := b.Profiles.Get(ctx, used.ID)
	if err != nil || p.PasswordRef != own[used.ID] {
		t.Fatal("the profile is gone", p, err)
	}
	if _, err := (credentials.Keychain{}).Resolve(ctx, own[used.ID]); err != nil {
		t.Error("the password is gone", err)
	}
	if _, err := a.Profiles.Get(ctx, used.ID); err != nil || a.get(x.ID) == nil {
		t.Error("a does not have what the session needs", err)
	}
	// One that nothing uses is deleted as before.
	if _, err := b.Profiles.Get(ctx, free.ID); err == nil {
		t.Error("not deleted")
	}
	if _, err := (credentials.Keychain{}).Resolve(ctx, own[free.ID]); err == nil {
		t.Error("its password is left")
	}
	// When the session is gone too, both can go.
	must(0, a.ss.Delete(ctx, []string{x.ID}))
	must(0, a.Profiles.Delete(ctx, used.ID))
	for range 2 {
		a.sync()
		b.sync()
	}
	if _, err := b.Profiles.Get(ctx, used.ID); err == nil {
		t.Error("it came back")
	}
}
