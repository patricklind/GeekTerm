package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/geekterm/geekterm/internal/transfer"
)

func core(t *testing.T) *Core {
	t.Helper()
	c, err := NewCore(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func TestWorkspace(t *testing.T) {
	ctx, c := context.Background(), core(t)
	save := func(w *Workspace, id uint, s string) {
		t.Helper()
		if err := w.save(ctx, id, json.RawMessage(s)); err != nil {
			t.Fatal(err)
		}
	}
	w := NewWorkspace(ctx, c)
	if w.Windows() != 1 || w.take(ctx, 1) != nil {
		t.Fatal("the first start is empty")
	}
	save(w, 1, `"a"`)
	save(w, 2, `"b"`)
	save(w, 3, `"c"`)
	w.Closed(ctx, 2, false)
	if w.save(ctx, 1, json.RawMessage(`{`)) == nil || w.save(ctx, 1, make(json.RawMessage, maxLayout+1)) == nil {
		t.Error("a damaged layout was kept")
	}

	w = NewWorkspace(ctx, c)
	if w.Windows() != 2 || string(w.take(ctx, 7)) != `"a"` || string(w.take(ctx, 7)) != `"a"` {
		t.Fatal("a window that loads again keeps its layout")
	}
	save(w, 7, `"a2"`) // the second window has not loaded yet
	w = NewWorkspace(ctx, c)
	if string(w.take(ctx, 1)) != `"a2"` || string(w.take(ctx, 2)) != `"c"` || w.take(ctx, 3) != nil {
		t.Fatal("a layout was lost")
	}
	// The last window is kept until another one takes over.
	w.Closed(ctx, 1, false)
	w.Closed(ctx, 2, true)
	if x := NewWorkspace(ctx, c); string(x.take(ctx, 1)) != `"c"` {
		t.Fatal("the last window was forgotten")
	}
	save(w, 9, `"new"`)
	if x := NewWorkspace(ctx, c); x.Windows() != 1 || string(x.take(ctx, 1)) != `"new"` {
		t.Fatal("a closed window came back")
	}

	sys := NewSystemService(c)
	p, _ := sys.Preferences(ctx)
	p.Restore = "off"
	if err := sys.SavePreferences(ctx, p); err != nil {
		t.Fatal(err)
	}
	save(w, 10, `"x"`)
	w.Closed(ctx, 10, false)
	if v, _ := c.DB.Setting(ctx, "workspace"); v != "" || w.take(ctx, 9) != nil {
		t.Error("the layout was kept although it is turned off")
	}
}

func TestPreferencesFromAnOlderVersion(t *testing.T) {
	ctx, c := context.Background(), core(t)
	if err := c.DB.SetSetting(ctx, "preferences", `{"theme":"dark","language":"en","fontSize":15,"scrollback":5}`); err != nil {
		t.Fatal(err)
	}
	if p, _ := NewSystemService(c).Preferences(ctx); p.Theme != "dark" || p.FontSize != 15 || p.Restore != "tabs" || !p.Reconnect {
		t.Fatalf("%+v", p)
	}
}

func TestImportNeedsItsOwnPreview(t *testing.T) {
	ctx, c := context.Background(), core(t)
	s := NewSessionService(c)
	path := filepath.Join(t.TempDir(), "x.csv")
	if err := os.WriteFile(path, []byte("host\nr1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	old, err := s.preview(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.preview(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Import(ctx, old.ID, transfer.Choices{}); err == nil {
		t.Error("an old preview was imported")
	}
	if n, err := s.Import(ctx, v.ID, transfer.Choices{}); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	if _, err := s.Import(ctx, v.ID, transfer.Choices{}); err == nil {
		t.Error("imported twice")
	}
	if len(c.Sessions.Search("r1", 5)) != 1 {
		t.Error("not there")
	}
}
