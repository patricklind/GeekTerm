package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/cloud"
	"github.com/geekterm/geekterm/internal/sessions"
	"github.com/zalando/go-keyring"
)

// What can go wrong when a computer begins to take part, or does so again.

func fileOf(dir string, m *machine) string {
	return filepath.Join(dir, cloud.Name, m.Sync.conf.Device+".gtsync")
}
func names(m *machine) (s string) {
	for _, c := range must(m.sys.Commands(context.Background())) {
		s += c.Name + ","
	}
	return
}
func cmds(m *machine, n ...string) {
	l := []Command{}
	for _, x := range n {
		l = append(l, Command{Name: x, Text: "show " + x})
	}
	must(0, m.sys.SaveCommands(context.Background(), l))
}
func scroll(m *machine, n int) {
	p := must(m.sys.Preferences(context.Background()))
	p.Scrollback = n
	must(0, m.sys.SavePreferences(context.Background(), p))
}

// placeholder: how the missing file of a shows: "" nothing, else .icloud
func partial(t *testing.T, placeholder bool) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a, c, b := newMachine(t), newMachine(t), newMachine(t)
	cmds(a, "v1", "dropped")
	a.start(dir, false)
	c.start(dir, true)
	a.sync()
	cmds(a, "v2") // a replaces the list, and sets preferences for the first time
	scroll(a, 777)
	a.sync() // c is off since
	cmds(b, "b")
	scroll(b, 555)
	at := fileOf(dir, a)
	must(0, os.Rename(at, at+"-late"))
	ph := filepath.Join(filepath.Dir(at), "."+filepath.Base(at)+".icloud")
	if placeholder {
		must(0, os.WriteFile(ph, nil, 0o600))
	}
	time.Sleep(3 * time.Millisecond)
	must(0, b.syn.Start(ctx, dir, syncPass, true))
	os.Remove(ph)
	must(0, os.Rename(at+"-late", at))
	b.sync()
	a.sync()
	if a.prefs.Load().Scrollback != 777 || names(a) == "v1,dropped,b," {
		t.Error("a was reverted")
	}
}
func TestSyncJoinsPartly(t *testing.T)      { partial(t, false) }
func TestSyncJoinsPlaceholder(t *testing.T) { partial(t, true) }

func TestSyncOwnOldFile(t *testing.T) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a, b := newMachine(t), newMachine(t)
	cmds(a, "v1", "dropped")
	a.start(dir, false)
	b.start(dir, true)
	must(0, b.syn.Stop(ctx, false))
	must(b.DB.ExecContext(ctx, "DELETE FROM sync_records")) // as the earlier code did
	cmds(a, "v2")
	a.sync()
	cmds(b, "v1", "dropped", "b")
	at := fileOf(dir, a)
	must(0, os.Rename(at, at+"-late"))
	time.Sleep(3 * time.Millisecond)
	must(0, b.syn.Start(ctx, dir, syncPass, true))
	must(0, os.Rename(at+"-late", at))
	b.sync()
	a.sync()
	if names(a) != "v2," && names(a) != "v2,v1,dropped,b," {
		t.Error("reverted")
	}
}

func TestSyncIsBack(t *testing.T) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a, b := newMachine(t), newMachine(t)
	a.add(sessions.Session{Name: "s", Host: "h"})
	a.start(dir, false)
	b.start(dir, true)
	a.sync()
	must(0, b.syn.Stop(ctx, false))
	b.start(dir, true)
	for range 3 {
		b.sync()
		a.sync()
	}
	if o := a.syn.State().Others; len(o) != 1 {
		t.Error("b is on but a shows", o)
	}
}

func TestSyncCopiedData(t *testing.T) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a := newMachine(t)
	a.add(sessions.Session{Name: "s", Host: "h", Settings: sessions.Settings{ProxyCommand: "nc %h %p"}})
	a.start(dir, false)
	d2 := t.TempDir()
	must(0, a.DB.Backup(ctx, filepath.Join(d2, "geekterm.db")))
	c := must(NewCore(ctx, d2))
	t.Cleanup(func() { c.Close() })
	b := &machine{c, t, NewSessionService(c), NewSystemService(c), NewSyncService(c)}
	// The key is in the keychain of the other computer.
	b.Sync.one.Lock()
	b.Sync.conf.Key = "keychain:00000000-0000-4000-8000-000000000000"
	b.Sync.folder = nil
	b.Sync.one.Unlock()
	must(0, b.syn.Stop(ctx, false))
	b.start(dir, true)
	a.sync()
	b.sync()
	if a.Sync.conf.Device == b.Sync.conf.Device {
		t.Error("one name for two computers; others:", a.syn.State().Others, b.syn.State().Others)
	}
	// Both change something before the file of the other has come: the cloud keeps the last.
	p := fileOf(dir, a)
	before := must(os.ReadFile(p))
	m1 := a.add(sessions.Session{Name: "of a", Host: "a"})
	a.sync()
	must(0, a.syn.Stop(ctx, false)) // a goes home
	sent := must(os.ReadFile(p))
	must(0, os.WriteFile(p, before, 0o600)) // b has not got it yet
	b.add(sessions.Session{Name: "of b", Host: "b"})
	b.sync()                 // replaces the file of a
	if fileOf(dir, b) != p { // its own name: the cloud delivers both
		must(0, os.WriteFile(p, sent, 0o600))
	} // one name: the last writer, b, is what stays
	b.sync()
	n := newMachine(t)
	n.start(dir, true)
	if b.get(m1.ID) == nil || n.get(m1.ID) == nil {
		t.Error("what a sent is gone from the folder")
	}

}

func TestSyncOldCopyPutBack(t *testing.T) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a, b := newMachine(t), newMachine(t)
	x := a.add(sessions.Session{Name: "s", Host: "one"})
	a.start(dir, false)
	b.start(dir, true)
	must(0, b.syn.Stop(ctx, false))
	e := b.get(x.ID)
	e.Host = "two"
	b.add(*e)
	b.start(dir, true) // makes a copy of the data first
	a.sync()
	time.Sleep(3 * time.Millisecond)
	e = a.get(x.ID)
	e.Host = "three"
	a.add(*e)
	a.sync()
	b.sync()
	l, _ := filepath.Glob(filepath.Join(b.Dir, "*.bak"))
	if st0, st1 := must(os.Stat(l[0])), must(os.Stat(l[1])); st0.ModTime().After(st1.ModTime()) {
		l[0], l[1] = l[1], l[0]
	}
	b.Close()
	d2 := t.TempDir()
	must(0, os.WriteFile(filepath.Join(d2, "geekterm.db"), must(os.ReadFile(l[len(l)-1])), 0o600))
	c := must(NewCore(ctx, d2))
	defer c.Close()
	r := &machine{c, t, NewSessionService(c), NewSystemService(c), NewSyncService(c)}
	r.start(dir, true)
	a.sync()
	if h := a.get(x.ID).Host; h != "three" {
		t.Error("a was reverted to", h)
	}

}

func TestSyncAgainWithoutData(t *testing.T) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a := newMachine(t)
	a.start(dir, false)
	must(0, a.syn.Stop(ctx, false))
	must(0, a.syn.Start(ctx, dir, syncPass, true))
	if e := a.syn.State().Error; e != "" {
		t.Error(e)
	}
}

// b comes back without having changed anything; the newest file of a is still on its way.
func comesBack(t *testing.T, own bool) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a, b := newMachine(t), newMachine(t)
	x := a.add(sessions.Session{Name: "s", Host: "one"})
	a.start(dir, false)
	b.start(dir, true)
	if own {
		e := b.get(x.ID)
		e.Settings.LegacyAlgorithms = true
		b.add(*e)
	}
	b.sync()
	a.sync()
	must(0, b.syn.Stop(ctx, false))
	p := filepath.Join(dir, "GeekTerm", a.Sync.conf.Device+".gtsync")
	old := must(os.ReadFile(p))
	time.Sleep(3 * time.Millisecond)
	e := a.get(x.ID)
	e.Host = "two"
	a.add(*e)
	a.sync()
	sent := must(os.ReadFile(p))
	must(0, os.WriteFile(p, old, 0o600))
	time.Sleep(3 * time.Millisecond)
	b.start(dir, true)
	must(0, os.WriteFile(p, sent, 0o600))
	b.sync()
	a.sync()
	if h := a.get(x.ID).Host; h != "two" {
		t.Error("a was reverted to", h)
	}
}
func TestSyncComesBackEarly(t *testing.T)      { comesBack(t, true) }
func TestSyncComesBackEarlyPlain(t *testing.T) { comesBack(t, false) }

// a is only turned off and on; b deleted and changed something while it was off.
func TestSyncOtherCameBack(t *testing.T) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a, b := newMachine(t), newMachine(t)
	set := sessions.Settings{LegacyAlgorithms: true}
	x := a.add(sessions.Session{Name: "x", Host: "one", Settings: set})
	y := a.add(sessions.Session{Name: "y", Host: "one", Settings: set})
	a.start(dir, false)
	b.start(dir, true)
	a.sync()
	must(0, b.syn.Stop(ctx, false))
	e := b.get(x.ID)
	e.Host = "two"
	b.add(*e)
	must(0, b.ss.Delete(ctx, []string{y.ID}))
	time.Sleep(3 * time.Millisecond)
	must(0, a.syn.Stop(ctx, false))
	a.start(dir, true)
	b.start(dir, true)
	a.sync()
	b.sync()
	if b.get(y.ID) != nil || b.get(x.ID).Host != "two" {
		t.Error("undone at b: deleted is back:", b.get(y.ID) != nil, "host:", b.get(x.ID).Host)
	}
}

// An earlier version joined while nothing could be read: on, no join in the setting, nothing known. Then the update.
func TestSyncUpdatedWhileWaiting(t *testing.T) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a, b := newMachine(t), newMachine(t)
	l := []Command{{Name: "a1", Text: "x"}, {Name: "a2", Text: "y"}}
	must(0, a.sys.SaveCommands(ctx, l))
	must(0, b.sys.SaveCommands(ctx, []Command{{Name: "b", Text: "z"}}))
	a.start(dir, false)
	p := filepath.Join(dir, "GeekTerm", a.Sync.conf.Device+".gtsync")
	whole := must(os.ReadFile(p))
	must(0, os.WriteFile(p, whole[:20], 0o600)) // not fetched completely
	must(0, b.syn.Start(ctx, dir, syncPass, true))
	b.Sync.conf.Join = false
	must(0, os.WriteFile(p, whole, 0o600))
	b.sync()
	a.sync()
	if n := len(must(a.sys.Commands(ctx))); n != 3 {
		t.Error("commands of a are gone:", must(a.sys.Commands(ctx)))
	}
}

// a starts it with nothing at all; b joins; a adds a command before it has looked.
func TestSyncBeginsEmpty(t *testing.T) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a, b := newMachine(t), newMachine(t)
	must(0, b.sys.SaveCommands(ctx, []Command{{Name: "b1", Text: "z"}, {Name: "b2", Text: "zz"}}))
	a.start(dir, false)
	b.start(dir, true)
	must(0, a.sys.SaveCommands(ctx, []Command{{Name: "a", Text: "x"}}))
	a.sync()
	b.sync()
	if n := len(must(b.sys.Commands(ctx))); n != 3 {
		t.Error("commands of b are gone:", must(b.sys.Commands(ctx)))
	}
}

// The only computer; its file is not in the folder any more.
func TestSyncAloneAgain(t *testing.T) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a := newMachine(t)
	a.add(sessions.Session{Name: "x", Host: "one"})
	a.start(dir, false)
	must(0, a.syn.Stop(ctx, false))
	l, _ := filepath.Glob(filepath.Join(dir, "GeekTerm", "*.gtsync"))
	for _, p := range l {
		must(0, os.Remove(p))
	}
	must(0, a.syn.Start(ctx, dir, syncPass, true))
	for range 3 {
		if err := a.syn.Now(ctx); err != nil {
			t.Error(err)
		}
	}
}

// b changes nothing, but its records become newer. a changed and deleted something while it was off.
func bothBack(t *testing.T, how string) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a, b := newMachine(t), newMachine(t)
	set := sessions.Settings{LegacyAlgorithms: true}
	x := b.add(sessions.Session{Name: "x", Host: "one", Settings: set})
	y := b.add(sessions.Session{Name: "y", Host: "one", Settings: set})
	a.start(dir, false)
	b.start(dir, true)
	a.sync()
	b.sync()
	must(0, a.syn.Stop(ctx, false))
	e := a.get(x.ID)
	e.Host = "two"
	a.add(*e)
	must(0, a.ss.Delete(ctx, []string{y.ID}))
	time.Sleep(3 * time.Millisecond)
	must(0, b.syn.Stop(ctx, false))
	switch how {
	case "once":
		b.start(dir, true)
	case "stopped before it succeeded":
		ph := filepath.Join(dir, "GeekTerm", ".late.gtsync.icloud")
		must(0, os.WriteFile(ph, nil, 0o600))
		must(0, b.syn.Start(ctx, dir, syncPass, true))
		must(0, b.syn.Stop(ctx, false))
		must(0, os.Remove(ph))
		b.start(dir, true)
	case "setting not saved":
		must(b.DB.ExecContext(ctx, `CREATE TRIGGER z BEFORE UPDATE ON app_settings WHEN NEW.key='sync' AND NEW.value NOT LIKE '%"join"%' AND NEW.value<>'' BEGIN SELECT RAISE(FAIL,'disk'); END`))
		must(0, b.syn.Start(ctx, dir, syncPass, true))
		must(b.DB.ExecContext(ctx, "DROP TRIGGER z"))
		b.sync()
	}
	a.start(dir, true)
	b.sync()
	a.sync()
	for n, m := range map[string]*machine{"a": a, "b": b} {
		h := ""
		if s := m.get(x.ID); s != nil {
			h = s.Host
		}
		if m.get(y.ID) != nil || h != "two" {
			t.Error(n, "deleted is back:", m.get(y.ID) != nil, "host:", h)
		}
	}
}
func TestSyncBothCameBack(t *testing.T)        { bothBack(t, "once") }
func TestSyncStoppedWhileWaiting(t *testing.T) { bothBack(t, "stopped before it succeeded") }
func TestSyncBackNotSaved(t *testing.T)        { bothBack(t, "setting not saved") }

// The same detour must not revert what a changed while it was on.
func TestSyncStoppedWhileWaitingOthersOn(t *testing.T) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a, b, c := newMachine(t), newMachine(t), newMachine(t)
	x := b.add(sessions.Session{Name: "x", Host: "one", Settings: sessions.Settings{LegacyAlgorithms: true}})
	w := a.add(sessions.Session{Name: "w", Host: "one"})
	a.start(dir, false)
	b.start(dir, true)
	c.start(dir, true)
	a.sync()
	must(0, b.syn.Stop(ctx, false))
	f := b.get(w.ID)
	f.Host = "off" // an edit made while off, with a low stamp
	b.add(*f)
	p := filepath.Join(dir, "GeekTerm", a.Sync.conf.Device+".gtsync")
	old := must(os.ReadFile(p))
	e := a.get(x.ID)
	e.Host = "two"
	a.add(*e)
	a.sync()
	sent := must(os.ReadFile(p))
	must(0, os.WriteFile(p, old, 0o600))
	ph := filepath.Join(dir, "GeekTerm", ".late.gtsync.icloud")
	must(0, os.WriteFile(ph, nil, 0o600))
	must(0, b.syn.Start(ctx, dir, syncPass, true))
	must(0, b.syn.Stop(ctx, false))
	must(0, os.Remove(ph))
	b.start(dir, true)
	must(0, os.WriteFile(p, sent, 0o600))
	for range 2 {
		b.sync()
		a.sync()
		c.sync()
	}
	for _, m := range []*machine{a, b, c} {
		if m.get(x.ID).Host != "two" || m.get(w.ID).Host != "off" {
			t.Error(m.get(x.ID).Host, m.get(w.ID).Host)
		}
	}
}
