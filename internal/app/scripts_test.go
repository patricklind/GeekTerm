package app

import (
	"context"
	"strings"
	"testing"
)

func TestScripts(t *testing.T) {
	ctx := context.Background()
	c, err := NewCore(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	s := NewScriptService(c)
	if l, err := s.List(ctx); err != nil || l == nil || len(l) != 0 {
		t.Fatal(l, err)
	}
	x, err := s.Save(ctx, Script{Name: " Backup ", Source: "print(1)\r\n"}, "")
	if err != nil || x.ID == "" || x.Name != "Backup" || x.Source != "print(1)\n" {
		t.Fatal(x, err)
	}
	for want, bad := range map[string]Script{
		"line 1":          {Name: "a", Source: "nope()"},
		"empty":           {Name: " ", Source: ""},
		"already":         {Name: "backup", Source: ""},
		"another window":  {ID: x.ID, Name: "b", Source: "print(3)"},
		"another  window": {ID: "gone", Name: "c", Source: ""},
	} {
		if _, err := s.Save(ctx, bad, "print(2)"); err == nil || !strings.Contains(err.Error(), strings.ReplaceAll(want, "  ", " ")) {
			t.Error(want, err)
		}
	}
	x.Source = "print(2)"
	if _, err := s.Save(ctx, *x, "print(1)\n"); err != nil {
		t.Error(err)
	}
	if f, err := s.Start(ctx, x.ID, []string{"nobody", ""}); err != nil || len(f) != 2 {
		t.Error(f, err)
	}
	if _, err := s.Start(ctx, "gone", nil); err == nil {
		t.Error("a script that does not exist was run")
	}
	if err := s.Delete(ctx, x.ID); err != nil {
		t.Error(err)
	}
	if l, _ := s.List(ctx); len(l) != 0 {
		t.Error(l)
	}
}
