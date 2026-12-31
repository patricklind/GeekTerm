package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/zalando/go-keyring"

	"github.com/geekterm/geekterm/internal/cloud"
	"github.com/geekterm/geekterm/internal/sessions"
)

func fontSize(n int) *int { return &n }

// asBefore makes a computer look as if it had used a version without terminal
// settings until now: they are neither in its sessions nor in what it has seen.
// Meanwhile happens before it hears from the others again.
func (m *machine) asBefore(meanwhile func()) {
	m.t.Helper()
	m.Sync.one.Lock() // it also looks by itself
	defer m.Sync.one.Unlock()
	rows, err := m.DB.Query("SELECT key, seen FROM sync_records WHERE key LIKE 'session/%' OR key LIKE 'folder/%'")
	if err != nil {
		m.t.Fatal(err)
	}
	seen := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			m.t.Fatal(err)
		}
		seen[k] = strings.NewReplacer(`"fontSize":19`, "", `,"terminalSettingsVersion":1`, "").Replace(v)
	}
	rows.Close()
	for k, v := range seen {
		if _, err := m.DB.Exec("UPDATE sync_records SET seen=? WHERE key=?", v, k); err != nil {
			m.t.Fatal(err)
		}
	}
	for _, table := range []string{"sessions", "folders"} {
		if _, err := m.DB.Exec("UPDATE " + table + " SET settings='{}'"); err != nil {
			m.t.Fatal(err)
		}
	}
	m.Sync.fresh = true // the program has just been started
	meanwhile()
}

func (m *machine) folder(id string) sessions.Folder {
	m.t.Helper()
	all, err := m.Sessions.Folders(context.Background())
	if err != nil {
		m.t.Fatal(err)
	}
	for _, f := range all {
		if f.ID == id {
			return f
		}
	}
	m.t.Fatal("the folder is gone")
	return sessions.Folder{}
}

func has19(s sessions.Settings) bool { return s.FontSize != nil && *s.FontSize == 19 }

func TestSyncUpgradeKeepsTerminalSettings(t *testing.T) {
	keyring.MockInit()
	dir, a := t.TempDir(), newMachine(t)
	f, err := a.Sessions.SaveFolder(context.Background(), sessions.Folder{Name: "ops", Settings: sessions.Settings{FontSize: fontSize(19)}})
	if err != nil {
		t.Fatal(err)
	}
	s := a.add(sessions.Session{Name: "r", Host: "r.example", Settings: sessions.Settings{FontSize: fontSize(19)}})
	a.start(dir, false)
	b := newMachine(t)
	b.start(dir, true)
	b.asBefore(func() {})
	b.sync()
	a.sync()
	for name, m := range map[string]*machine{"first": a, "upgraded": b} {
		if !has19(m.get(s.ID).Settings) || !has19(m.folder(f.ID).Settings) {
			t.Errorf("the %s computer lost terminal settings", name)
		}
	}
}

func TestSyncUpgradeIsNoChange(t *testing.T) {
	keyring.MockInit()
	dir, a := t.TempDir(), newMachine(t)
	s := a.add(sessions.Session{Name: "r", Host: "old.example"})
	a.start(dir, false)
	b := newMachine(t)
	b.start(dir, true)
	b.asBefore(func() {
		x := a.get(s.ID)
		x.Host = "new.example"
		a.add(*x)
		a.sync()
	})
	b.sync()
	a.sync()
	if got := []string{a.get(s.ID).Host, b.get(s.ID).Host}; got[0] != "new.example" || got[1] != "new.example" {
		t.Fatalf("an upgrade took back a change: %v", got)
	}
}

func TestSyncClearedTerminalSettingIsClearedEverywhere(t *testing.T) {
	keyring.MockInit()
	dir, a := t.TempDir(), newMachine(t)
	s := a.add(sessions.Session{Name: "r", Host: "r.example", Settings: sessions.Settings{FontSize: fontSize(19)}})
	a.start(dir, false)
	b := newMachine(t)
	b.start(dir, true)
	x := a.get(s.ID)
	x.Settings.FontSize = nil
	a.add(*x)
	a.sync()
	b.sync()
	a.sync()
	if a.get(s.ID).Settings.FontSize != nil || b.get(s.ID).Settings.FontSize != nil {
		t.Fatal("a cleared setting came back")
	}
}

func TestSyncOlderClientConverges(t *testing.T) {
	keyring.MockInit()
	ctx, dir, a := context.Background(), t.TempDir(), newMachine(t)
	f, err := a.Sessions.SaveFolder(ctx, sessions.Folder{Name: "ops", Settings: sessions.Settings{FontSize: fontSize(19)}})
	if err != nil {
		t.Fatal(err)
	}
	s := a.add(sessions.Session{Name: "r", Host: "r.example", Settings: sessions.Settings{FontSize: fontSize(19)}})
	a.start(dir, false)
	b := newMachine(t)
	b.start(dir, true)
	at := time.Now().Add(time.Second).UnixMilli()
	records := []cloud.Record{
		{Key: "folder/" + f.ID, Value: pack(sessions.Folder{ID: f.ID, Name: "ops2"}), At: at, By: "old"},
		{Key: "session/" + s.ID, Value: pack(sessions.Session{ID: s.ID, Name: "r2", Protocol: "ssh", Host: "r.example"}), At: at, By: "old"},
	}
	if err := a.Sync.folder.Write(ctx, &cloud.File{Device: "old", Name: "Older", Records: records}); err != nil {
		t.Fatal(err)
	}
	stamp := func(m *machine) (n int64) {
		if err := m.DB.QueryRow("SELECT sum(at) FROM sync_records WHERE key IN (?,?)", records[0].Key, records[1].Key).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return
	}
	a.sync()
	b.sync()
	a.sync()
	settled := stamp(a)
	for range 3 {
		b.sync()
		a.sync()
	}
	if stamp(a) != settled || stamp(b) != settled {
		t.Fatal("the computers keep sending the same thing to each other")
	}
	for _, m := range []*machine{a, b} {
		if g, x := m.folder(f.ID), m.get(s.ID); g.Name != "ops2" || x.Name != "r2" || !has19(g.Settings) || !has19(x.Settings) {
			t.Fatalf("not what was expected: %+v %+v", g, x)
		}
	}
}

func TestSyncRefusesCommandInOtherLetters(t *testing.T) {
	keyring.MockInit()
	ctx, dir, a := context.Background(), t.TempDir(), newMachine(t)
	a.start(dir, false)
	id := "7d3c0c0e-0000-4000-8000-000000000001"
	r := cloud.Record{Key: "session/" + id, At: time.Now().UnixMilli(), By: "x",
		Value: json.RawMessage(`{"id":"` + id + `","name":"x","protocol":"ssh","host":"h","settings":{"ProxyCommand":"touch x","LegacyAlgorithms":true,"ALLOWPLAINTEXT":true}}`)}
	if err := a.Sync.folder.Write(ctx, &cloud.File{Device: "x", Name: "x", Records: []cloud.Record{r}}); err != nil {
		t.Fatal(err)
	}
	a.sync()
	if s := a.get(id); s == nil || s.Settings.ProxyCommand != "" || s.Settings.LegacyAlgorithms || s.Settings.AllowPlaintext {
		t.Fatalf("a setting that is never accepted from outside was kept: %+v", s)
	}
}

func TestPreferencesKeepDefaultsWithUnknownFields(t *testing.T) {
	for _, d := range []string{`{"username":"bob","futureX":1}`, `{"username":"bob","port":null}`} {
		p := readPreferences(`{"defaults":` + d + `}`)
		if p.Defaults.Username == nil || *p.Defaults.Username != "bob" {
			t.Errorf("%s: the defaults were discarded", d)
		}
		if strings.Contains(d, "futureX") && !strings.Contains(string(pack(p.Defaults)), "futureX") {
			t.Error("the field of a newer version was lost")
		}
	}
	if p := readPreferences(`{"defaults":{"proxyCommand":"x"}}`); p.Defaults.ProxyCommand != "" {
		t.Error("a command was accepted for all sessions")
	}
}
