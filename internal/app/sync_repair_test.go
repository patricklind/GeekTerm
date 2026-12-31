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
	// The last ones are kept, and what is not from this computer. It goes on sending.
	others := []string{fileOf(dir, b) + ".damaged-20260101-000000.000", p + ".damaged-mine"}
	for _, o := range others {
		must(0, os.WriteFile(o, nil, 0o600))
	}
	for i := range 3 {
		must(0, os.WriteFile(p, []byte("bad"), 0o600))
		cmds(a, "c", "n"+string(rune('0'+i)))
		a.sync()
		b.sync()
		if names(b) != names(a) {
			t.Fatal("it does not send any more", names(a), names(b))
		}
	}
	for _, o := range others {
		if _, err := os.Stat(o); err != nil {
			t.Error("not its own to delete", err)
		}
	}
	must(0, os.Remove(others[1]))
	l := kept()
	if len(l) != 5 || string(must(os.ReadFile(l[4]))) != "bad" {
		t.Fatal(l)
	}
	// Those of one computer do not count for another.
	must(0, os.WriteFile(fileOf(dir, b), []byte("bad"), 0o600))
	b.sync()
	if _, err := os.Stat(others[0]); err != nil {
		t.Error(err)
	}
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

// The file of another computer is damaged as well. That is no reason not to
// write the new one.
func TestSyncMendsBesideAnotherDamagedFile(t *testing.T) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a := newMachine(t)
	x := a.add(sessions.Session{Name: "s", Host: "one"})
	a.start(dir, false)
	a.mendAfter(0)
	other := filepath.Join(dir, cloud.Name, "other.gtsync")
	must(0, os.WriteFile(other, []byte("bad"), 0o600))
	must(0, os.WriteFile(fileOf(dir, a), []byte("bad"), 0o600))
	for range 2 {
		if err := a.syn.Now(ctx); !errors.Is(err, cloud.ErrDamaged) || !strings.Contains(err.Error(), "other.gtsync") || strings.Contains(err.Error(), a.Sync.conf.Device) {
			t.Error(err)
		}
	}
	must(0, os.Remove(other))
	b := newMachine(t)
	b.start(dir, true)
	if b.get(x.ID) == nil {
		t.Error("nothing was written")
	}
}

// The database is put back from a backup, and the newer file of this computer
// is only half there. Only a person can tell that it is not on its way.
func TestSyncAsksBeforeItMendsWhatItHasNotRead(t *testing.T) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a := newMachine(t)
	a.add(sessions.Session{Name: "old", Host: "h"})
	a.start(dir, false)
	bak := filepath.Join(t.TempDir(), "geekterm.db")
	must(0, a.DB.Backup(ctx, bak))
	x := a.add(sessions.Session{Name: "newer", Host: "h"})
	a.sync()
	p := fileOf(dir, a)
	whole := must(os.ReadFile(p))
	must(0, os.WriteFile(p, whole[:len(whole)/2], 0o600))
	a.Close()

	again := func() *machine {
		d := t.TempDir()
		must(0, os.WriteFile(filepath.Join(d, dbName), must(os.ReadFile(bak)), 0o600))
		c := must(NewCore(ctx, d))
		t.Cleanup(func() { c.Close() })
		m := &machine{c, t, NewSessionService(c), NewSystemService(c), NewSyncService(c)}
		m.mendAfter(0)
		return m
	}
	r := again()
	for range 3 {
		if err := r.syn.Now(ctx); !errors.Is(err, cloud.ErrDamaged) || !r.syn.State().Damaged {
			t.Fatal("it did not wait", err)
		}
	}
	must(0, os.WriteFile(p, whole, 0o600)) // it was on its way
	r.sync()
	if r.get(x.ID) == nil || r.syn.State().Damaged {
		t.Fatal("what the file had is not here")
	}
	r.Close()

	must(0, os.WriteFile(p, whole[:len(whole)/2], 0o600))
	r = again()
	// Nor does it write over it because of a computer that has left.
	r.besideOneThatLeft(t)
	must(0, r.syn.Remake(ctx))
	if l, _ := filepath.Glob(p + ".damaged-*"); len(l) != 1 || r.syn.State().Damaged {
		t.Error("not made again, or not kept", l)
	}
	r.sync()

	// Turning it off does not write over a damaged file either.
	must(0, os.WriteFile(p, []byte("bad"), 0o600))
	r.mendAfter(time.Hour)
	must(0, r.syn.Stop(ctx, false))
	if l, _ := filepath.Glob(p + ".damaged-*"); len(l) != 2 {
		t.Error("written over", l)
	}
}

// A folder can have any name.
func TestSyncMendsInAFolderWithBrackets(t *testing.T) {
	keyring.MockInit()
	dir := filepath.Join(t.TempDir(), "a[b")
	must(0, os.Mkdir(dir, 0o700))
	a := newMachine(t)
	a.start(dir, false)
	a.mendAfter(0)
	for range 7 {
		must(0, os.WriteFile(fileOf(dir, a), []byte("bad"), 0o600))
		a.sync()
	}
	n := 0
	for _, e := range must(os.ReadDir(filepath.Join(dir, cloud.Name))) {
		if strings.Contains(e.Name(), ".damaged-") {
			n++
		}
	}
	if n != 5 {
		t.Error(n)
	}
}

// besideOneThatLeft looks while the file of a computer that has left is there as well.
func (m *machine) besideOneThatLeft(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	m.Sync.one.Lock()
	must(0, m.Sync.open(ctx))
	f, me := m.Sync.folder, m.Sync.conf.Device
	m.Sync.one.Unlock()
	at := filepath.Join(f.Dir, me+".gtsync")
	before := must(os.ReadFile(at))
	must(0, f.Write(ctx, &cloud.File{Device: "gone", Left: true, At: 1}))
	if err := m.syn.Now(ctx); !errors.Is(err, cloud.ErrDamaged) || string(must(os.ReadFile(at))) != string(before) {
		t.Error("written over", err)
	}
	must(0, f.Forget("gone"))
}

// restored is a computer whose database was put back from before x was made,
// and whose own file, which has x, is only half there. b takes part too.
func restored(t *testing.T) (r, b *machine, x *sessions.Session, whole []byte, dir string) {
	t.Helper()
	keyring.MockInit()
	ctx := context.Background()
	dir = t.TempDir()
	a := newMachine(t)
	b = newMachine(t)
	a.add(sessions.Session{Name: "old", Host: "h"})
	a.start(dir, false)
	b.start(dir, true)
	a.sync()
	bak := filepath.Join(t.TempDir(), "geekterm.db")
	must(0, a.DB.Backup(ctx, bak))
	x = a.add(sessions.Session{Name: "newer", Host: "h"})
	a.sync() // b has not looked yet
	p := fileOf(dir, a)
	whole = must(os.ReadFile(p))
	must(0, os.WriteFile(p, whole[:len(whole)/2], 0o600))
	a.Close()
	d := t.TempDir()
	must(0, os.Rename(bak, filepath.Join(d, dbName)))
	c := must(NewCore(ctx, d))
	t.Cleanup(func() { c.Close() })
	r = &machine{c, t, NewSessionService(c), NewSystemService(c), NewSyncService(c)}
	r.mendAfter(0)
	return
}

func half(t *testing.T, r *machine, dir string, whole []byte) {
	t.Helper()
	if got := must(os.ReadFile(fileOf(dir, r))); string(got) != string(whole[:len(whole)/2]) {
		t.Error("the file that is on its way was written over")
	}
	if l := must(filepath.Glob(fileOf(dir, r) + ".damaged-*")); len(l) != 0 {
		t.Error("set aside", l)
	}
}

// Also with others there only the user can tell that the file is damaged. What
// the others change comes in meanwhile.
func TestSyncAsksAlsoWithOthersThere(t *testing.T) {
	ctx := context.Background()
	r, b, x, whole, dir := restored(t)
	y := b.add(sessions.Session{Name: "of b", Host: "h"})
	_ = b.syn.Now(ctx) // says that the file of r is damaged
	for range 2 {
		if err := r.syn.Now(ctx); !errors.Is(err, cloud.ErrDamaged) || !r.syn.State().Damaged {
			t.Error("it does not ask", err)
		}
	}
	half(t, r, dir, whole)
	if r.get(y.ID) == nil {
		t.Error("nothing comes from the others")
	}
	must(0, os.WriteFile(fileOf(dir, r), whole, 0o600))
	rounds(2, r, b)
	if r.get(x.ID) == nil || b.get(x.ID) == nil || r.syn.State().Damaged {
		t.Error("what was only in the file is gone")
	}
}

func TestSyncMakesItAgainWhenAskedWithOthersThere(t *testing.T) {
	ctx := context.Background()
	r, b, _, _, dir := restored(t)
	z := r.add(sessions.Session{Name: "of r", Host: "h"})
	_ = r.syn.Now(ctx)
	must(0, r.syn.Remake(ctx))
	if l := must(filepath.Glob(fileOf(dir, r) + ".damaged-*")); len(l) != 1 || r.syn.State().Damaged {
		t.Error(l)
	}
	b.sync()
	if b.get(z.ID) == nil {
		t.Error("nothing is sent")
	}
}

// Turned off, it leaves the file as it is. Turned on again, it waits for it.
func TestSyncOffLeavesWhatItHasNotRead(t *testing.T) {
	for _, comes := range []bool{true, false} {
		ctx := context.Background()
		r, b, x, whole, dir := restored(t)
		p, of := fileOf(dir, r), fileOf(dir, b)
		must(0, b.syn.Stop(ctx, false))
		must(0, os.Remove(of)) // r is the only one
		must(0, r.syn.Stop(ctx, false))
		if got := must(os.ReadFile(p)); string(got) != string(whole[:len(whole)/2]) {
			t.Fatal("written over")
		}
		if l := must(filepath.Glob(p + ".damaged-*")); len(l) != 0 {
			t.Fatal("set aside", l)
		}
		must(0, r.syn.Start(ctx, dir, syncPass, true))
		if !r.syn.State().Damaged {
			t.Fatal("it does not ask")
		}
		if comes {
			must(0, os.WriteFile(p, whole, 0o600))
			r.sync()
		} else {
			must(0, r.syn.Remake(ctx))
		}
		if s := r.syn.State(); (r.get(x.ID) != nil) != comes || s.Error != "" || s.Damaged {
			t.Error(comes, r.get(x.ID), s)
		}
		r.sync()
		if _, err := os.Stat(fileOf(dir, r)); err != nil {
			t.Error("it does not take part", err)
		}
	}
}

// After a start its own file is not there, and all others are damaged.
func TestSyncWritesWhenOnlyDamagedFilesAreThere(t *testing.T) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a := newMachine(t)
	x := a.add(sessions.Session{Name: "s", Host: "h"})
	a.start(dir, false)
	p, other := fileOf(dir, a), filepath.Join(dir, cloud.Name, "other.gtsync")
	must(0, os.WriteFile(other, []byte("bad"), 0o600))
	again := func() {
		must(0, os.Remove(p))
		a.Sync.one.Lock()
		a.Sync.folder = nil // as after a new start
		a.Sync.one.Unlock()
	}
	// Something is still being fetched: it can be its own.
	again()
	late := filepath.Join(dir, cloud.Name, ".x.gtsync.icloud")
	must(0, os.WriteFile(late, nil, 0o600))
	if err := a.syn.Now(ctx); !errors.Is(err, cloud.ErrFetch) {
		t.Error(err)
	}
	if _, err := os.Stat(p); err == nil {
		t.Error("it did not wait")
	}
	must(0, os.Remove(late))
	if err := a.syn.Now(ctx); !errors.Is(err, cloud.ErrDamaged) {
		t.Error("the other file is not told about", err)
	}
	must(0, os.Remove(other))
	b := newMachine(t)
	if err := b.syn.Start(ctx, dir, syncPass, true); err != nil || b.get(x.ID) == nil {
		t.Error("nothing was written", err)
	}
}
