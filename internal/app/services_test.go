package app

import (
	"context"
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
