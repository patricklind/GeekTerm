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
	b.Sync.conf.Key = "keychain:00000000-0000-4000-8000-000000000000"
	b.Sync.folder = nil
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
