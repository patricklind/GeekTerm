package app

import (
	"context"
	"strings"
	"sync"
	"testing"
)

func TestLayouts(t *testing.T) {
	ctx, s := context.Background(), NewSystemService(core(t))
	if l, err := s.Layouts(ctx); err != nil || l == nil || len(l) != 0 {
		t.Fatal(l, err)
	}
	if err := s.SaveLayout(ctx, Layout{" Core ", `{"a":1}`}, false); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveLayout(ctx, Layout{"core", `{}`}, false); err == nil || !strings.Contains(err.Error(), "already") {
		t.Error("replaced without asking", err)
	}
	if err := s.SaveLayout(ctx, Layout{"core", `{"a":2}`}, true); err != nil {
		t.Error(err)
	}
	for _, bad := range []Layout{{"", `{}`}, {"a\nb", `{}`}, {"x", `{`}, {"x", `"` + strings.Repeat("x", maxLayout) + `"`}} {
		if s.SaveLayout(ctx, bad, false) == nil {
			t.Error("accepted", bad.Name)
		}
	}
	// Two windows at once lose nothing.
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() { s.SaveLayout(ctx, Layout{string(rune('a' + i)), `{}`}, false) })
	}
	wg.Wait()
	l, _ := s.Layouts(ctx)
	if len(l) != 21 || l[0] != (Layout{"core", `{"a":2}`}) {
		t.Error(len(l), l[0])
	}
	if err := s.DeleteLayout(ctx, "core"); err != nil {
		t.Error(err)
	}
	if l, _ := s.Layouts(ctx); len(l) != 20 {
		t.Error(len(l))
	}
}

func TestKeysAndScratchpad(t *testing.T) {
	ctx, s := context.Background(), NewSystemService(core(t))
	good := []Key{{Key: "Ctrl+Shift+KeyA", Text: `show ver\r`}, {Key: "F5", Menu: "reconnect"}, {Key: "Numpad1", Text: " "}}
	if err := s.SaveKeys(ctx, good, nil); err != nil {
		t.Fatal(err)
	}
	if l, err := s.Keys(ctx); err != nil || len(l) != 3 || l[0] != good[0] {
		t.Error(l, err)
	}
	for _, bad := range [][]Key{{{Key: "", Text: "x"}}, {{Key: "Shift+Ctrl+KeyA", Text: "x"}}, {{Key: "F5"}}, {{Key: "F5", Text: "a\x1b"}},
		{{Key: "F5", Menu: `open:{"x":1}`}}, {{Key: "F5", Text: "a"}, {Key: "F5", Text: "b"}}, make([]Key, 201)} {
		if s.SaveKeys(ctx, bad, good) == nil {
			t.Error("accepted", bad[0])
		}
	}
	if err := s.SaveKeys(ctx, good[:1], nil); err == nil || !strings.Contains(err.Error(), "another window") {
		t.Error("another window's keys were lost", err)
	}
	for _, v := range []string{"null", "{", `{"a":1}`} {
		s.c.DB.SetSetting(ctx, "keys", v)
		if l, _ := s.Keys(ctx); l == nil {
			t.Error(v, "gave null to the interface")
		}
		if err := s.SaveKeys(ctx, good, nil); err != nil {
			t.Error(v, "cannot be repaired", err)
		}
	}
	if err := s.SaveScratchpad(ctx, "vlan 10\n\tæøå"); err != nil {
		t.Error(err)
	}
	if s.SaveScratchpad(ctx, strings.Repeat("x", maxScratchpad+1)) == nil || s.SaveScratchpad(ctx, "\xff") == nil {
		t.Error("a bad text was kept")
	}
	if v, _ := s.Scratchpad(ctx); v != "vlan 10\n\tæøå" {
		t.Errorf("%q", v)
	}
}
