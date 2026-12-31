package app

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/geekterm/geekterm/internal/sessions"
)

func TestSpoken(t *testing.T) {
	for in, want := range map[string]string{
		"": "en", "da-DK": "da", "DA": "da", "da_DK.UTF-8": "da", "da@euro": "da", "en-GB": "en",
		"cs-CZ da-DK en-US": "da", "kl-GL en-US da-DK": "en", "dav-KE": "en", "sv-SE": "sv", " da": "da",
		"nb-NO": "nb", "nn-NO nb-NO": "nb", "no": "nb", "pt-PT": "pt", "pt_BR.UTF-8": "pt", "de-AT en": "de", "kl-GL da-GL": "da", "se-NO nb-NO": "nb", "fil-PH": "en", "system": "en",
	} {
		if got := spoken(strings.Split(in, " ")); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
	if l := SystemLanguage(); !slices.Contains(Languages, l) {
		t.Error(l)
	}
	if (Preferences{Language: "da"}).Spoken() != "da" || (Preferences{Language: "system"}).Spoken() != SystemLanguage() {
		t.Error("the choice is not followed")
	}
}

func TestLanguageThatWasChosenIsKept(t *testing.T) {
	ctx, s := context.Background(), NewSystemService(core(t))
	if p, _ := s.Preferences(ctx); p.Language != "system" {
		t.Error(p.Language)
	}
	// As every earlier version saved it.
	if err := s.c.DB.SetSetting(ctx, "preferences", `{"language":"da","fontSize":15}`); err != nil {
		t.Fatal(err)
	}
	if p, _ := s.Preferences(ctx); p.Language != "da" || p.FontSize != 15 {
		t.Error(p.Language)
	}
}

func TestEveryLanguageCanBeChosen(t *testing.T) {
	for _, l := range append([]string{"system"}, Languages...) {
		p := defaults()
		if p.Language = l; p.validate() != nil {
			t.Errorf("%s: %v", l, p.validate())
		}
	}
	for _, l := range []string{"", "no", "SV", "xx"} {
		p := defaults()
		if p.Language = l; p.validate() == nil {
			t.Errorf("%q was accepted", l)
		}
	}
}

func TestStartup(t *testing.T) {
	ctx, c := context.Background(), core(t)
	s := NewSystemService(c)
	var ids []string
	for _, n := range []string{"a", "b", "c"} {
		x := &sessions.Session{Name: n, Host: n, Protocol: "ssh"}
		if err := c.Sessions.Save(ctx, x); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, x.ID)
	}
	names := func() string {
		l, err := s.Startup(ctx)
		if err != nil {
			t.Fatal(err)
		}
		out := ""
		for _, i := range l {
			out += i.Name
		}
		return out
	}
	check := func(want string, err error) {
		t.Helper()
		if got := names(); err != nil || got != want {
			t.Fatal(got, want, err)
		}
	}
	check("", nil)
	check("ab", s.SetStartup(ctx, []string{ids[0], ids[1], "gone"}, true))
	check("abc", s.SetStartup(ctx, ids, true)) // none of them twice
	check("acb", s.MoveStartup(ctx, ids[2], false))
	check("cab", s.MoveStartup(ctx, ids[0], true))
	check("cab", s.MoveStartup(ctx, ids[2], false)) // already first
	check("cab", s.MoveStartup(ctx, ids[1], true))
	check("cb", s.SetStartup(ctx, ids[:1], false))

	// A deleted session takes up no room and is not opened.
	if err := c.Sessions.Delete(ctx, ids[2:]); err != nil {
		t.Fatal(err)
	}
	check("b", nil)
	check("ba", s.SetStartup(ctx, ids[:1], true))
	if l, _ := setting[string](ctx, c, "startup"); !slices.Equal(l, []string{ids[1], ids[0]}) {
		t.Fatal(l)
	}

	var many []string
	for range maxStartup {
		x := &sessions.Session{Name: "m", Host: "m", Protocol: "ssh"}
		if err := c.Sessions.Save(ctx, x); err != nil {
			t.Fatal(err)
		}
		many = append(many, x.ID)
	}
	if s.SetStartup(ctx, many, true) == nil {
		t.Fatal("too many")
	}
	check("ba", nil)

	// A list that is damaged stops nothing.
	c.DB.SetSetting(ctx, "startup", "{")
	check("a", s.SetStartup(ctx, ids[:1], true))
}

// Each window shows what it had, and every session opens once.
func TestStartupWithSeveralWindows(t *testing.T) {
	ctx, c := context.Background(), core(t)
	var ids []string
	for _, n := range []string{"a", "b", "c"} {
		x := &sessions.Session{Name: n, Host: n, Protocol: "ssh"}
		if err := c.Sessions.Save(ctx, x); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, x.ID)
	}
	if err := NewSystemService(c).SetStartup(ctx, ids, true); err != nil {
		t.Fatal(err)
	}
	has := func(id string) string { return `{"panes":{"p1":{"spec":{"sessionId":"` + id + `"}}}}` }
	c.DB.SetSetting(ctx, "workspace", "["+has("other")+","+has(ids[1])+"]")
	w := NewWorkspace(ctx, c)
	for _, x := range []struct {
		window       uint
		layout, want string
	}{{7, has("other"), "ac"}, {7, has("other"), ""}, {9, has(ids[1]), "b"}, {9, has(ids[1]), ""}, {12, "", ""}} {
		o, got := w.open(ctx, x.window), ""
		for _, i := range o.Sessions {
			got += i.Name
		}
		if o.Layout != x.layout || got != x.want || o.Error != "" {
			t.Errorf("%+v: %+v", x, o)
		}
	}
	// Without tabs that come back, all are opened; a damaged list is told.
	NewSystemService(c).ChangePreferences(ctx, map[string]json.RawMessage{"restore": []byte(`"off"`)})
	if o := NewWorkspace(ctx, c).open(ctx, 1); o.Layout != "" || len(o.Sessions) != 3 {
		t.Errorf("%+v", o)
	}
	c.DB.SetSetting(ctx, "startup", "{")
	if o := NewWorkspace(ctx, c).open(ctx, 1); o.Error == "" || o.Sessions == nil {
		t.Errorf("%+v", o)
	}
}
