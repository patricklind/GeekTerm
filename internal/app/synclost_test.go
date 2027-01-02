package app

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/geekterm/geekterm/internal/credentials"
	"github.com/geekterm/geekterm/internal/sessions"
	"github.com/zalando/go-keyring"
)

// Both turn it off, b goes on working, and they connect again in some way.
func TestSyncOffOnBoth(t *testing.T) {
	keyring.MockInit()
	ctx := context.Background()
	direct := func(shows, types *machine, _ string) { meet(t, shows, types) }
	byCloud := func(first, second *machine, dir string) {
		first.start(dir, false)
		first.sync()
		second.start(dir, true)
	}
	type way = func(x, y *machine, dir string)
	for name, c := range map[string]struct {
		before, after way
		swap          bool
	}{
		"direct, b types":     {direct, direct, false},
		"direct, b shows":     {direct, direct, true},
		"cloud to direct":     {byCloud, direct, false},
		"direct to cloud":     {direct, byCloud, false},
		"direct to cloud, b":  {direct, byCloud, true},
		"another cloud, a":    {byCloud, byCloud, false},
		"another cloud, b":    {byCloud, byCloud, true},
		"cloud to direct, b.": {byCloud, direct, true},
	} {
		t.Run(name, func(t *testing.T) {
			a, b := newNear(t), newNear(t)
			x := a.add(sessions.Session{Name: "x", Host: "x", Description: "old"})
			y := a.add(sessions.Session{Name: "y", Host: "y"})
			c.before(a, b, t.TempDir())
			eventually(t, "there", func() bool { b.sync(); return b.get(x.ID) != nil && b.get(y.ID) != nil })
			a.sync()
			must(0, a.syn.Stop(ctx, false))
			must(0, b.syn.Stop(ctx, false))
			z := *b.get(x.ID)
			z.Description = "new"
			b.add(z)
			must(0, b.ss.Delete(ctx, []string{y.ID}))
			if c.swap {
				c.after(b, a, t.TempDir())
			} else {
				c.after(a, b, t.TempDir())
			}
			eventually(t, "the change and the deletion on both", func() bool {
				a.sync()
				b.sync()
				return a.get(x.ID).Description == "new" && b.get(x.ID).Description == "new" && a.get(y.ID) == nil && b.get(y.ID) == nil
			})
		})
	}
}

// What both have of the same kind is kept when they meet, as far as it fits, and
// the user is told when it does not.
func TestSyncMeetKeepsBoth(t *testing.T) {
	keyring.MockInit()
	ctx := context.Background()
	a, b := newNear(t), newNear(t)
	must(0, a.sys.SaveKeys(ctx, []Key{{Key: "F5", Text: "show version"}}, nil))
	must(0, b.sys.SaveKeys(ctx, []Key{{Key: "F5", Text: "show clock"}, {Key: "F6", Text: "six"}, {Key: "F7", Text: "seven"}}, nil))
	must(0, a.sys.SaveLayout(ctx, Layout{Name: "Work", Layout: `{"of":"a"}`}, false))
	must(0, b.sys.SaveLayout(ctx, Layout{Name: "Work", Layout: `{"of":"b"}`}, false))
	many := func(name string) (l []Command) {
		for i := range 120 {
			l = append(l, Command{Name: name, Text: strings.Repeat(name, i+1)})
		}
		return
	}
	must(0, a.sys.SaveCommands(ctx, many("a")))
	must(0, b.sys.SaveCommands(ctx, many("b")))
	meet(t, a, b)
	eventually(t, "the same on both", func() bool {
		a.sync()
		b.sync()
		return len(must(a.sys.Keys(ctx))) == 3 && len(must(a.sys.Layouts(ctx))) == 2 && len(must(a.sys.Commands(ctx))) == 200
	})
	for _, m := range []*machine{a, b} {
		keys := must(m.sys.Keys(ctx))
		if len(keys) != 3 || keys[0].Text != "show version" {
			t.Error("keys:", keys)
		}
		has := func(name, layout string) bool {
			return slices.ContainsFunc(must(m.sys.Layouts(ctx)), func(l Layout) bool { return l.Name == name && l.Layout == layout })
		}
		if !has("Work", `{"of":"a"}`) || !has("Work (2)", `{"of":"b"}`) {
			t.Error("layouts:", must(m.sys.Layouts(ctx)))
		}
		if n := len(must(m.sys.Commands(ctx))); n != 200 {
			t.Error("commands:", n)
		}
	}
	if s := b.syn.State().Skipped; !slices.Contains(s, errLost.Error()) {
		t.Error("b was not told:", s)
	}
	if s := a.syn.State().Skipped; len(s) > 0 {
		t.Error("a lost nothing:", s)
	}
}

// A profile that only a server with equipment or a proxy here uses stays when
// another computer deletes it, and so does its password.
func TestSyncKeepsUsedProfiles(t *testing.T) {
	keyring.MockInit()
	ctx := context.Background()
	a, b := newNear(t), newNear(t)
	source := must(NewCredentialService(a.Core).Save(ctx, credentials.Profile{Name: "source", Username: "u"}))
	proxy := must(NewCredentialService(a.Core).Save(ctx, credentials.Profile{Name: "proxy", Username: "u"}))
	unused := must(NewCredentialService(a.Core).Save(ctx, credentials.Profile{Name: "unused", Username: "u"}))
	meet(t, a, b)
	eventually(t, "there", func() bool { b.sync(); return len(must(b.Profiles.List(ctx))) == 3 })
	refs := map[string]string{}
	for _, id := range []string{source.ID, proxy.ID} {
		x := must(b.Profiles.Get(ctx, id))
		x.PasswordRef = must(credentials.Keychain{}.Store("secret"))
		refs[id] = x.PasswordRef
		must(NewCredentialService(b.Core).Save(ctx, *x))
	}
	must(0, b.sys.put(ctx, inventoriesKey, []Inventory{{ID: "i", Name: "NetBox", CredentialID: source.ID}}))
	b.sync()
	a.sync()
	for _, id := range []string{source.ID, proxy.ID, unused.ID} {
		must(0, NewCredentialService(a.Core).Delete(ctx, id))
	}
	must(b.sys.SaveProxy(ctx, sessions.Proxy{Name: "jump", Address: "socks5://proxy.example:1080", CredentialID: proxy.ID}, sessions.Proxy{}))
	eventually(t, "back on a, and the unused one gone", func() bool {
		a.sync()
		b.sync()
		return len(must(a.Profiles.List(ctx))) == 2 && len(must(b.Profiles.List(ctx))) == 2
	})
	for id, ref := range refs {
		if x, err := b.Profiles.Get(ctx, id); err != nil || x.PasswordRef != ref {
			t.Error(x, err)
		}
		if _, err := (credentials.Keychain{}).Resolve(ctx, ref); err != nil {
			t.Error("the password is gone:", err)
		}
	}
}
