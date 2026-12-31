package app

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/cloud"
	"github.com/geekterm/geekterm/internal/sessions"
	"github.com/zalando/go-keyring"
)

// Terminal settings when an older version, or one that is off, takes part.

// An older version changes x; a changes it later; b, which has not heard from a, preserves.
func TestSyncPreservedIsNotNewer(t *testing.T) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a, b := newMachine(t), newMachine(t)
	s := a.add(sessions.Session{Name: "r", Host: "one", Settings: sessions.Settings{FontSize: fontSize(19)}})
	a.start(dir, false)
	b.start(dir, true)
	a.sync()
	p := fileOf(dir, a)
	old := must(os.ReadFile(p))
	r := cloud.Record{Key: "session/" + s.ID, Value: pack(sessions.Session{ID: s.ID, Name: "by old", Protocol: "ssh", Host: "one"}), At: time.Now().UnixMilli() + 2, By: "old"}
	time.Sleep(6 * time.Millisecond)
	x := a.get(s.ID)
	x.Host = "two" // the later change
	a.add(*x)
	a.sync()
	sent := must(os.ReadFile(p))
	must(0, os.WriteFile(p, old, 0o600))
	time.Sleep(3 * time.Millisecond)
	must(0, b.Sync.folder.Write(ctx, &cloud.File{Device: "old", Name: "Older", Records: []cloud.Record{r}}))
	b.sync()
	must(0, os.WriteFile(p, sent, 0o600))
	b.sync()
	a.sync()
	b.sync()
	if g, h := a.get(s.ID), b.get(s.ID); g.Host != "two" || h.Host != "two" || !has19(g.Settings) {
		t.Error("the later change is gone:", g.Host, h.Host, has19(g.Settings))
	}
}

// A record without terminal settings that cannot be used here.
func TestSyncPreservesOnlyWhatIsUsed(t *testing.T) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a := newMachine(t)
	s := a.add(sessions.Session{Name: "r", Host: "one", Settings: sessions.Settings{FontSize: fontSize(19)}})
	a.start(dir, false)
	cs := "from-a-newer-version"
	r := cloud.Record{Key: "session/" + s.ID, Value: pack(sessions.Session{ID: s.ID, Name: "new name", Protocol: "ssh", Host: "two", Settings: sessions.Settings{Charset: &cs}}), At: time.Now().UnixMilli() + 1, By: "other"}
	time.Sleep(4 * time.Millisecond)
	must(0, a.Sync.folder.Write(ctx, &cloud.File{Device: "other", Name: "o", Records: []cloud.Record{r}}))
	a.sync()
	var by, v string
	must(0, a.DB.QueryRow("SELECT device, value FROM sync_records WHERE key=?", r.Key).Scan(&by, &v))
	if by != "other" {
		t.Error("the old session was published over it:", v)
	}
}

// a clears a setting; b joins later and edits; c was off and still has the setting.
func TestSyncClearedStaysCleared(t *testing.T) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a, b, c := newMachine(t), newMachine(t), newMachine(t)
	s := a.add(sessions.Session{Name: "r", Host: "one", Settings: sessions.Settings{FontSize: fontSize(19)}})
	a.start(dir, false)
	c.start(dir, true)
	a.sync()
	must(0, c.syn.Stop(ctx, false))
	x := a.get(s.ID)
	x.Settings.FontSize = nil
	a.add(*x)
	a.sync()
	b.start(dir, true)
	x = b.get(s.ID)
	x.Host = "two"
	b.add(*x)
	b.sync()
	a.sync()
	c.start(dir, true)
	a.sync()
	b.sync()
	for n, m := range map[string]*machine{"a": a, "b": b, "c": c} {
		if g := m.get(s.ID); g.Settings.FontSize != nil || g.Host != "two" {
			t.Error(n, "cleared setting is back:", has19(g.Settings), g.Host)
		}
	}
}

// Coming back with preserved settings while a later change is on its way.
func TestSyncPreservedWhileComingBack(t *testing.T) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a, b := newMachine(t), newMachine(t)
	s := a.add(sessions.Session{Name: "r", Host: "one", Settings: sessions.Settings{FontSize: fontSize(19), LegacyAlgorithms: true}})
	a.start(dir, false)
	b.start(dir, true)
	a.sync()
	must(0, b.syn.Stop(ctx, false))
	p := fileOf(dir, a)
	old := must(os.ReadFile(p))
	r := cloud.Record{Key: "session/" + s.ID, Value: pack(sessions.Session{ID: s.ID, Name: "by old", Protocol: "ssh", Host: "one"}), At: time.Now().UnixMilli() + 2, By: "old"}
	time.Sleep(6 * time.Millisecond)
	x := a.get(s.ID)
	x.Host = "two"
	a.add(*x)
	a.sync()
	sent := must(os.ReadFile(p))
	must(0, os.WriteFile(p, old, 0o600))
	must(0, a.Sync.folder.Write(ctx, &cloud.File{Device: "old", Name: "Older", Records: []cloud.Record{r}}))
	b.start(dir, true)
	must(0, os.WriteFile(p, sent, 0o600))
	for range 2 {
		b.sync()
		a.sync()
	}
	for _, m := range []*machine{a, b} {
		if g := m.get(s.ID); g.Host != "two" || !has19(g.Settings) {
			t.Error(g.Host, has19(g.Settings))
		}
	}
}
