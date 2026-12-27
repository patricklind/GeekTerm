package app

import (
	"context"
	"testing"
)

func TestCommands(t *testing.T) {
	ctx := context.Background()
	c, err := NewCore(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	s := NewSystemService(c)
	if l, err := s.Commands(ctx); err != nil || l == nil || len(l) != 0 {
		t.Fatal(l, err)
	}
	if err := s.SaveCommands(ctx, []Command{{Name: "v", Text: "show version\r\nshow clock", Enter: true}}); err != nil {
		t.Fatal(err)
	}
	if l, err := s.Commands(ctx); err != nil || len(l) != 1 || l[0].Text != "show version\nshow clock" || !l[0].Enter {
		t.Fatal(l, err)
	}
	for _, bad := range []Command{{Text: "x"}, {Name: "x"}, {Name: "x", Text: "a\x1b[A"}, {Name: "a\nb", Text: "x"}, {Name: "a", Text: "x", Folder: "a\nb"}} {
		if s.SaveCommands(ctx, []Command{bad}) == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}

func TestHighlightPreferences(t *testing.T) {
	p := defaults()
	if err := p.validate(); err != nil || p.Highlight || len(p.Highlights) == 0 {
		t.Fatal("defaults", err)
	}
	p.Highlights = []Highlight{{Pattern: "x", Color: "url(evil)"}}
	if p.validate() == nil {
		t.Fatal("unknown colour accepted")
	}
}
