package app

import (
	"context"
	"encoding/json"
	"math"
	"reflect"
	"testing"

	"github.com/geekterm/geekterm/internal/sessions"
)

func TestCoreServices(t *testing.T) {
	ctx := context.Background()
	c, err := NewCore(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ss, sys := NewSessionService(c), NewSystemService(c)
	x, err := ss.Save(ctx, sessions.Session{Protocol: "ssh", Host: "h", Settings: sessions.Settings{LegacyAlgorithms: true}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ss.Save(ctx, *x); err != nil {
		t.Fatal(err)
	}
	var n int
	c.DB.QueryRow("SELECT COUNT(*) FROM audit_events WHERE kind='session.legacy-algorithms'").Scan(&n)
	if n != 1 {
		t.Fatalf("audit events: %d", n)
	}
	if tr, err := ss.Tree(ctx); err != nil || tr.RootCount != 1 {
		t.Fatal(tr, err)
	}
	p, _ := sys.Preferences(ctx)
	p.FontFamily = `x"; } body { background: url(http://evil)`
	if sys.SavePreferences(ctx, p) == nil {
		t.Fatal("CSS injection accepted")
	}
	p.FontFamily, p.Scrollback = "JetBrains Mono", 1_000_000
	if err := sys.SavePreferences(ctx, p); err != nil {
		t.Fatal(err)
	}
	if q, _ := sys.Preferences(ctx); !reflect.DeepEqual(q, p) {
		t.Fatalf("%+v", q)
	}
}

func TestSettingsForAllSessions(t *testing.T) {
	ctx := t.Context()
	c, err := NewCore(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	sys, ss := NewSystemService(c), NewSessionService(c)
	str, num, yes := func(s string) *string { return &s }, func(n int) *int { return &n }, true
	p, _ := sys.Preferences(ctx)
	p.Defaults = sessions.Settings{Username: str("netadmin"), KeepaliveSec: num(45), LogEnabled: &yes}
	p.LogDir = t.TempDir()
	if err := sys.SavePreferences(ctx, p); err != nil {
		t.Fatal(err)
	}
	f, err := c.Sessions.SaveFolder(ctx, sessions.Folder{Name: "Core", Settings: sessions.Settings{KeepaliveSec: num(10)}})
	if err != nil {
		t.Fatal(err)
	}
	e, err := ss.Inherited(ctx, f.ID)
	if err != nil || e.Username != "netadmin" || e.Origin["username"] != "settings" || e.KeepaliveSec != 10 || !e.LogEnabled || e.ConnectTimeoutSec != 15 {
		t.Fatalf("%+v %v", e, err)
	}
	if c.Engine.LogDir() != p.LogDir {
		t.Error(c.Engine.LogDir())
	}
	for name, spoil := range map[string]func(*Preferences){
		"jump host for all":        func(p *Preferences) { p.Defaults.JumpHostID = str("x") },
		"old encryption for all":   func(p *Preferences) { p.Defaults.LegacyAlgorithms = true },
		"plain text for all":       func(p *Preferences) { p.Defaults.AllowPlaintext = true },
		"agent forwarding for all": func(p *Preferences) { p.Defaults.AgentForwarding = &yes },
		"timeout":                  func(p *Preferences) { p.Defaults.ConnectTimeoutSec = num(0) },
		"relative folder":          func(p *Preferences) { p.LogDir = "logs" },
		"scheme":                   func(p *Preferences) { p.DarkScheme = "x;}" },
		"contrast":                 func(p *Preferences) { p.Contrast = math.NaN() },
		"never locks":              func(p *Preferences) { p.LockMinutes = 0 },
	} {
		q := p
		spoil(&q)
		if sys.SavePreferences(ctx, q) == nil {
			t.Error(name, "accepted")
		}
	}
	// Only what is changed is replaced, and one bad value costs only itself.
	if err := sys.ChangePreferences(ctx, map[string]json.RawMessage{"fontSize": []byte("20"), "defaults": []byte(`{"termType":"vt100"}`)}); err != nil {
		t.Fatal(err)
	}
	if q, _ := sys.Preferences(ctx); q.FontSize != 20 || q.LogDir != p.LogDir || q.Defaults.Username != nil || *q.Defaults.TermType != "vt100" {
		t.Errorf("%+v", q)
	}
	if sys.ChangePreferences(ctx, map[string]json.RawMessage{"fontSize": []byte("0")}) == nil {
		t.Error("size 0 accepted")
	}
	c.DB.SetSetting(ctx, "preferences", `{"fontSize":999,"scrollback":"x","highlights":[{"pattern":"mine","color":"red"}],"theme":"dark"}`)
	if q, _ := sys.Preferences(ctx); q.FontSize != 13 || q.Scrollback != 10_000 || q.Theme != "dark" || len(q.Highlights) != 1 || q.Highlights[0].Pattern != "mine" {
		t.Errorf("%+v", q)
	}
	if c.prefs.Load().LockMinutes != 15 {
		t.Error("a refused choice was used")
	}
}

func TestCheckURL(t *testing.T) {
	for _, u := range []string{"file:///etc/passwd", "javascript:alert(1)", "https://", "ssh://x", "vscode://x"} {
		if _, err := checkURL(u); err == nil {
			t.Errorf("accepted %s", u)
		}
	}
	if _, err := checkURL("https://example.com/a?b=c"); err != nil {
		t.Error(err)
	}
}
