package app

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/cloud"
	"github.com/geekterm/geekterm/internal/sessions"
	"github.com/zalando/go-keyring"
)

// older writes what a version without terminal settings would send.
func (m *machine) older(device string, records ...cloud.Record) {
	m.t.Helper()
	time.Sleep(2 * time.Millisecond)
	for i := range records {
		records[i].At, records[i].By = time.Now().UnixMilli(), device
	}
	if err := m.Sync.folder.Write(context.Background(), &cloud.File{Device: device, Name: device, Records: records}); err != nil {
		m.t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
}

// An older version changes a session and a folder after their terminal settings
// were changed. A computer that heard of neither must not bring back its own.
func TestSyncOlderVersionAfterAChange(t *testing.T) {
	for name, x := range map[string]struct {
		to     *int // what a changes 19 to
		then   *int // what b changes that to, if anything
		aFirst bool
	}{
		"changed":                {fontSize(20), nil, false},
		"changed, a first":       {fontSize(20), nil, true},
		"cleared":                {nil, nil, false},
		"cleared, a first":       {nil, nil, true},
		"changed twice":          {fontSize(20), fontSize(21), false},
		"changed twice, a first": {fontSize(20), fontSize(21), true},
	} {
		t.Run(name, func(t *testing.T) {
			keyring.MockInit()
			ctx, dir := context.Background(), t.TempDir()
			a, b := newMachine(t), newMachine(t)
			f := must(a.Sessions.SaveFolder(ctx, sessions.Folder{Name: "ops", Settings: sessions.Settings{FontSize: fontSize(19)}}))
			s := a.add(sessions.Session{Name: "r", Host: "one", Settings: sessions.Settings{FontSize: fontSize(19)}})
			a.start(dir, false)
			b.start(dir, true)
			a.sync()
			change := func(m *machine, to *int) {
				y, g := m.get(s.ID), m.folder(f.ID)
				y.Settings.FontSize, g.Settings.FontSize = to, to
				m.add(*y)
				must(m.Sessions.SaveFolder(ctx, g))
				m.sync()
			}
			change(a, x.to)
			want := x.to
			if x.then != nil {
				b.sync()
				change(b, x.then)
				want = x.then
			}
			a.older("old",
				cloud.Record{Key: "session/" + s.ID, Value: pack(sessions.Session{ID: s.ID, Name: "r", Protocol: "ssh", Host: "two"})},
				cloud.Record{Key: "folder/" + f.ID, Value: pack(sessions.Folder{ID: f.ID, Name: "ops2"})})
			order := []*machine{b, a}
			if x.aFirst {
				order = []*machine{a, b}
			}
			for range 3 {
				for _, m := range order {
					m.sync()
				}
			}
			for n, m := range map[string]*machine{"a": a, "b": b} {
				y, g := m.get(s.ID), m.folder(f.ID)
				if y.Host != "two" || g.Name != "ops2" {
					t.Error(n, "the change of the older version is gone:", y.Host, g.Name)
				}
				if string(pack(y.Settings.FontSize)) != string(pack(want)) || string(pack(g.Settings.FontSize)) != string(pack(want)) {
					t.Errorf("%s has %s and %s, want %s", n, pack(y.Settings.FontSize), pack(g.Settings.FontSize), pack(want))
				}
			}
		})
	}
}

// A record that cannot be used here says nothing about what is here.
func TestSyncUnusableRecordIsNotSeen(t *testing.T) {
	keyring.MockInit()
	dir := t.TempDir()
	a, c := newMachine(t), newMachine(t)
	s := a.add(sessions.Session{Name: "r", Host: "one"})
	a.start(dir, false)
	c.start(dir, true)
	a.sync()
	y := c.get(s.ID)
	y.Settings.FontSize = fontSize(19)
	c.add(*y)
	c.sync()
	cs := "from-a-newer-version"
	z := sentSession{Session: *y, TerminalSettingsVersion: 1}
	z.Settings.Charset = &cs
	a.older("newer", cloud.Record{Key: "session/" + s.ID, Value: pack(z)})
	a.sync()
	if len(a.syn.State().Skipped) == 0 {
		t.Fatal("nothing was skipped")
	}
	a.Sync.one.Lock()
	a.Sync.fresh = true // as after a restart, perhaps with a version that can use it
	a.Sync.one.Unlock()
	a.sync()
	if len(a.syn.State().Skipped) == 0 {
		t.Error("it is not tried again")
	}
	y = a.get(s.ID)
	y.Description = "edited"
	a.add(*y)
	for range 2 {
		a.sync()
		c.sync()
	}
	if g := c.get(s.ID); !has19(g.Settings) || g.Description != "edited" {
		t.Error("the setting was cleared by a computer that never had it:", string(pack(g)))
	}
}

// sent is a record as this computer sends it on.
func (m *machine) sent(key string) (by, v string) {
	m.t.Helper()
	must(0, m.DB.QueryRow("SELECT device, value FROM sync_records WHERE key=?", key).Scan(&by, &v))
	return
}

// The folder of a session or folder that is sent on stays, also when it is
// unknown here.
func TestSyncPreservedKeepsItsFolder(t *testing.T) {
	keyring.MockInit()
	dir, a := t.TempDir(), newMachine(t)
	s := a.add(sessions.Session{Name: "r", Host: "one", Settings: sessions.Settings{FontSize: fontSize(19)}})
	f := must(a.Sessions.SaveFolder(context.Background(), sessions.Folder{Name: "ops", Settings: sessions.Settings{FontSize: fontSize(19)}}))
	a.start(dir, false)
	far := "7d3c0c0e-0000-4000-8000-000000000002"
	a.older("old",
		cloud.Record{Key: "session/" + s.ID, Value: pack(sessions.Session{ID: s.ID, Name: "r", Protocol: "ssh", Host: "two", FolderID: far})},
		cloud.Record{Key: "folder/" + f.ID, Value: pack(sessions.Folder{ID: f.ID, Name: "ops2", ParentID: far})})
	a.sync()
	a.sync()
	by, v := a.sent("session/" + s.ID)
	var x sentSession
	must(0, json.Unmarshal([]byte(v), &x))
	if by == "old" || x.FolderID != far || !has19(x.Settings) || a.get(s.ID).Host != "two" {
		t.Error(by, v)
	}
	by, v = a.sent("folder/" + f.ID)
	var g sentFolder
	must(0, json.Unmarshal([]byte(v), &g))
	if by == "old" || g.ParentID != far || !has19(g.Settings) || a.folder(f.ID).Name != "ops2" {
		t.Error(by, v)
	}
}

// A computer that comes back with another change does not bring back its old
// terminal settings together with it.
func TestSyncReturningKeepsTheirTerminalSettings(t *testing.T) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a, b := newMachine(t), newMachine(t)
	s := a.add(sessions.Session{Name: "r", Host: "one", Settings: sessions.Settings{FontSize: fontSize(19)}})
	a.start(dir, false)
	b.start(dir, true)
	a.sync()
	if a.Sync.conf.Device > b.Sync.conf.Device {
		a, b = b, a // the one with the higher name wins when the time is the same
	}
	must(0, a.syn.Stop(ctx, false))
	must(0, b.syn.Stop(ctx, false))
	x, y := a.get(s.ID), b.get(s.ID)
	x.Settings.FontSize, y.Host = fontSize(20), "changed"
	a.add(*x)
	b.add(*y)
	a.start(dir, true)
	a.older("old", cloud.Record{Key: "session/" + s.ID, Value: pack(sessions.Session{ID: s.ID, Name: "r2", Protocol: "ssh", Host: "one"})})
	b.start(dir, true)
	for range 2 {
		a.sync()
		b.sync()
	}
	for n, m := range map[string]*machine{"a": a, "b": b} {
		if g := m.get(s.ID); g.Settings.FontSize == nil || *g.Settings.FontSize != 20 {
			t.Error(n, "has the old terminal setting:", string(pack(g)))
		}
	}
}

// Terminal settings of a newer version, which cannot be used here, are not
// replaced by the older ones that are here.
func TestSyncNewerTerminalSettingsAreNotReplaced(t *testing.T) {
	keyring.MockInit()
	dir, a := t.TempDir(), newMachine(t)
	s := a.add(sessions.Session{Name: "r", Host: "one", Settings: sessions.Settings{FontSize: fontSize(19)}})
	a.start(dir, false)
	style := "from-a-newer-version"
	z := sentSession{Session: *a.get(s.ID), TerminalSettingsVersion: 1}
	z.Settings.FontSize, z.Settings.CursorStyle = fontSize(20), &style
	key := "session/" + s.ID
	a.older("newer", cloud.Record{Key: key, Value: pack(z)})
	a.older("old", cloud.Record{Key: key, Value: pack(sessions.Session{ID: s.ID, Name: "r", Protocol: "ssh", Host: "two"})})
	a.sync()
	a.sync()
	if by, v := a.sent(key); by != "old" || knowsTerminal(json.RawMessage(v)) || a.get(s.ID).Host != "two" {
		t.Error("something else was sent on:", by, v)
	}
}
