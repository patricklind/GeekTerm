package sessions

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/geekterm/geekterm/internal/connection"
	"github.com/geekterm/geekterm/internal/database"
)

func newStore(t testing.TB) *Store {
	t.Helper()
	db, err := database.Open(context.Background(), filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	st, err := NewStore(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func p[T any](v T) *T { return &v }

func must[T any](v T, err error) func(testing.TB) T {
	return func(t testing.TB) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func TestInheritanceAndRoute(t *testing.T) {
	ctx, st := context.Background(), newStore(t)
	bastion := &Session{Name: "bastion", Protocol: "ssh", Host: "b.example"}
	if err := st.Save(ctx, bastion); err != nil {
		t.Fatal(err)
	}
	root := must(st.SaveFolder(ctx, Folder{Name: "Prod", Settings: Settings{Username: p("netops"), Port: p(2222), JumpHostID: &bastion.ID, LegacyAlgorithms: true}}))(t)
	sub := must(st.SaveFolder(ctx, Folder{Name: "DC", ParentID: root.ID, Settings: Settings{Port: p(2022)}}))(t)
	s := &Session{Name: "core", Protocol: "ssh", Host: "[2001:db8::1]", FolderID: sub.ID}
	if err := st.Save(ctx, s); err != nil {
		t.Fatal(err)
	}
	if err := st.Move(ctx, []string{bastion.ID}, root.ID); err != nil {
		t.Fatal(err)
	}
	bastion.FolderID = root.ID
	e := must(st.Effective(ctx, s))(t)
	if e.Username != "netops" || e.Port != 2022 || e.Origin["port"] != "DC" || e.Origin["username"] != "Prod" || e.Origin["termType"] != "default" {
		t.Fatalf("%+v", e)
	}
	if e.LegacyAlgorithms {
		t.Fatal("legacy algorithms were inherited")
	}
	hops := must(st.Route(ctx, s))(t)
	if len(hops) != 2 || hops[0].Session.Name != "bastion" || hops[1].Session.Host != "2001:db8::1" {
		t.Fatalf("%+v", hops)
	}
	// An explicit empty value overrides the inherited one.
	s.Settings.JumpHostID = p("")
	if hops = must(st.Route(ctx, s))(t); len(hops) != 1 {
		t.Fatal("jump host override ignored")
	}
	// Loop: bastion -> core -> bastion.
	s.Settings.JumpHostID = &bastion.ID
	bastion.Settings.JumpHostID = &s.ID
	if err := st.Save(ctx, s, bastion); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Route(ctx, s); err == nil {
		t.Fatal("loop not detected")
	}
}

func TestTerminalPreferencesResolveIndependentlyAndPersist(t *testing.T) {
	ctx, st := context.Background(), newStore(t)
	globalSize, globalBlink, globalBell, globalReconnect, globalRetries := 13, true, "mark", true, 30
	st.Defaults = func() Settings {
		return Settings{FontSize: p(globalSize), CursorBlink: p(globalBlink), Bell: p(globalBell), Reconnect: p(globalReconnect), Retries: p(globalRetries)}
	}
	folderSize, folderBlink := 16, false
	f := must(st.SaveFolder(ctx, Folder{Name: "ops", Settings: Settings{FontSize: p(folderSize), CursorBlink: p(folderBlink)}}))(t)
	localSize := 19
	a := &Session{Name: "a", Protocol: ProtocolSSH, Host: "a.example", FolderID: f.ID, Settings: Settings{FontSize: p(localSize)}}
	b := &Session{Name: "b", Protocol: ProtocolSSH, Host: "b.example", FolderID: f.ID}
	if err := st.Save(ctx, a, b); err != nil {
		t.Fatal(err)
	}
	ea := must(st.Effective(ctx, a))(t)
	if ea.FontSize != localSize || ea.Origin["fontSize"] != "session" || ea.CursorBlink || ea.Origin["cursorBlink"] != "ops" || ea.Bell != globalBell || ea.Origin["bell"] != "settings" || !ea.Reconnect || ea.Retries != globalRetries {
		t.Fatalf("unexpected effective values: %+v", ea)
	}
	eb := must(st.Effective(ctx, b))(t)
	if eb.FontSize != folderSize || eb.Origin["fontSize"] != "ops" || eb.CursorBlink || eb.Origin["cursorBlink"] != "ops" {
		t.Fatalf("sibling session did not resolve independently: %+v", eb)
	}
	a.Settings.FontSize = nil // reset to the folder value
	if err := st.Save(ctx, a); err != nil {
		t.Fatal(err)
	}
	reopened := must(st.Get(ctx, a.ID))(t)
	if reopened.Settings.FontSize != nil {
		t.Fatal("reset override was not persisted")
	}
	ea = must(st.Effective(ctx, reopened))(t)
	if ea.FontSize != folderSize || ea.Origin["fontSize"] != "ops" {
		t.Fatalf("reset did not inherit folder setting: %+v", ea)
	}
}

func TestUnknownSettingsSurviveSessionEditsAndKeySave(t *testing.T) {
	ctx, st := context.Background(), newStore(t)
	var session *Session
	if err := json.Unmarshal([]byte(`{"name":"router","protocol":"ssh","host":"router.example","settings":{"key":"~/keys/old","futurePreference":{"enabled":true,"mode":"new"}}}`), &session); err != nil {
		t.Fatal(err)
	}
	if err := st.Save(ctx, session); err != nil {
		t.Fatal(err)
	}
	session, err := st.Get(ctx, session.ID)
	if err != nil {
		t.Fatal(err)
	}
	session.Settings.FontSize = p(18)
	if err := st.Save(ctx, session); err != nil {
		t.Fatal(err)
	}
	if err := st.SetKey(ctx, session.ID, "~/keys/new"); err != nil {
		t.Fatal(err)
	}
	session, err = st.Get(ctx, session.ID)
	if err != nil {
		t.Fatal(err)
	}
	var encoded map[string]json.RawMessage
	if err := json.Unmarshal([]byte(js(session.Settings)), &encoded); err != nil {
		t.Fatal(err)
	}
	var future struct {
		Enabled bool   `json:"enabled"`
		Mode    string `json:"mode"`
	}
	if err := json.Unmarshal(encoded["futurePreference"], &future); err != nil || !future.Enabled || future.Mode != "new" {
		t.Fatalf("unknown setting was lost or changed: %s (%v)", encoded["futurePreference"], err)
	}
	if session.Settings.Key == nil || *session.Settings.Key != "~/keys/new" || session.Settings.FontSize == nil || *session.Settings.FontSize != 18 {
		t.Fatalf("known settings were not saved: %+v", session.Settings)
	}
}

func TestSetKeyChangesOnlyTheSavedSessionKey(t *testing.T) {
	ctx, st := context.Background(), newStore(t)
	fontSize := 17
	one := &Session{Name: "one", Protocol: ProtocolSSH, Host: "one.example", Settings: Settings{FontSize: p(fontSize)}}
	two := &Session{Name: "two", Protocol: ProtocolSSH, Host: "two.example"}
	local := &Session{Name: "local", Protocol: ProtocolLocal}
	if err := st.Save(ctx, one, two, local); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.ExecContext(ctx, "UPDATE sessions SET settings=? WHERE id=?", `{"fontSize":17,"futureSetting":{"kept":true}}`, one.ID); err != nil {
		t.Fatal(err)
	}
	key := "agent:system:SHA256:" + strings.Repeat("a", 43)
	if err := st.SetKey(ctx, one.ID, key); err != nil {
		t.Fatal(err)
	}
	got := must(st.Get(ctx, one.ID))(t)
	if got.Settings.Key == nil || *got.Settings.Key != key || got.Settings.FontSize == nil || *got.Settings.FontSize != fontSize {
		t.Fatalf("key update changed unrelated settings: %+v", got.Settings)
	}
	var raw string
	if err := st.db.QueryRowContext(ctx, "SELECT settings FROM sessions WHERE id=?", one.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var preserved map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &preserved); err != nil || len(preserved["futureSetting"]) == 0 {
		t.Fatalf("an unknown setting was dropped: %s (%v)", raw, err)
	}
	other := must(st.Get(ctx, two.ID))(t)
	if other.Settings.Key != nil {
		t.Fatalf("another session was modified: %+v", other.Settings)
	}
	if err := st.SetKey(ctx, local.ID, "/tmp/key"); err == nil {
		t.Fatal("a local session accepted an SSH key")
	}
}

func TestFolderCycleAndCascade(t *testing.T) {
	ctx, st := context.Background(), newStore(t)
	a := must(st.SaveFolder(ctx, Folder{Name: "a"}))(t)
	b := must(st.SaveFolder(ctx, Folder{Name: "b", ParentID: a.ID}))(t)
	a.ParentID = b.ID
	if _, err := st.SaveFolder(ctx, *a); err == nil {
		t.Fatal("cycle accepted")
	}
	if err := st.Save(ctx, &Session{Name: "deep", Protocol: "ssh", Host: "h", FolderID: b.ID}); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteFolder(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if n := len(st.Search("deep", 10)); n != 0 {
		t.Fatal("deleted session is still searchable")
	}
}

func TestValidation(t *testing.T) {
	ctx, st := context.Background(), newStore(t)
	for _, s := range []*Session{
		{Protocol: "ssh", Host: ""},
		{Protocol: "ssh", Host: "-oProxyCommand=x"},
		{Protocol: "ssh", Host: "a b"},
		{Protocol: "ssh", Host: "h", Name: "x\x1b]0;"},
		{Protocol: "gopher", Host: "h"},
		{Protocol: "ssh", Host: "h", Settings: Settings{Port: p(70000)}},
		{Protocol: "ssh", Host: "h", Settings: Settings{Forwards: []string{"L nope"}}},
		{Protocol: "ssh", Host: "h", ID: "../x"},
	} {
		if err := st.Save(ctx, s); err == nil {
			t.Errorf("accepted %+v", s)
		}
	}
}

func TestSearchRanking(t *testing.T) {
	ctx, st := context.Background(), newStore(t)
	err := st.Save(ctx,
		&Session{Name: "DK-CORE-01", Protocol: "ssh", Host: "10.0.0.1", Tags: []string{"xr"}},
		&Session{Name: "SE-CORE-01", Protocol: "ssh", Host: "10.0.0.2", Meta: map[string]string{"site": "Malmö"}},
		&Session{Name: "CORELAB", Protocol: "ssh", Host: "10.0.0.3"})
	if err != nil {
		t.Fatal(err)
	}
	for q, want := range map[string]string{"core": "CORELAB,DK-CORE-01,SE-CORE-01", "dk 01": "DK-CORE-01", "MALMÖ": "SE-CORE-01", "dc1": "DK-CORE-01", "xr": "DK-CORE-01", "zzz": ""} {
		var got []string
		for _, i := range st.Search(q, 10) {
			got = append(got, i.Name)
		}
		if g := strings.Join(got, ","); g != want {
			t.Errorf("%q: got %s want %s", q, g, want)
		}
	}
}

func TestSearchPutsTheWholeWordFirst(t *testing.T) {
	ctx, st := context.Background(), newStore(t)
	err := st.Save(ctx,
		&Session{Name: "acc-sw10", Protocol: "ssh", Host: "10.0.0.10"},
		&Session{Name: "acc-sw11", Protocol: "ssh", Host: "10.0.0.11"},
		&Session{Name: "core-sw1", Protocol: "ssh", Host: "10.0.0.1"},
		&Session{Name: "sw1x-sw1", Protocol: "ssh", Host: "10.0.0.2"})
	if err != nil {
		t.Fatal(err)
	}
	for q, want := range map[string]string{"sw1": "sw1x-sw1,core-sw1,acc-sw10,acc-sw11", "SW1 core": "core-sw1", "10.0.0.1": "core-sw1,acc-sw10,acc-sw11"} {
		var got []string
		for _, i := range st.Search(q, 10) {
			got = append(got, i.Name)
		}
		if g := strings.Join(got, ","); g != want {
			t.Errorf("%q: got %s want %s", q, g, want)
		}
	}
}

func fill(t testing.TB, st *Store, n int) {
	list := make([]*Session, n)
	for i := range list {
		list[i] = &Session{Name: fmt.Sprintf("DK-SITE%03d-SW-%05d", i%500, i), Protocol: "ssh", Host: fmt.Sprintf("10.%d.%d.%d", i>>16, i>>8&255, i&255), Tags: []string{"access"}}
	}
	if err := st.Save(context.Background(), list...); err != nil {
		t.Fatal(err)
	}
}

func BenchmarkSearch100k(b *testing.B) {
	st := newStore(b)
	fill(b, st, 100_000)
	for _, q := range []string{"dk", "site042 sw", "s42w9", "nomatch-at-all"} {
		b.Run(q, func(b *testing.B) {
			for b.Loop() {
				st.Search(q, 200)
			}
		})
	}
	b.Run("reindex-at-startup", func(b *testing.B) {
		for b.Loop() {
			if err := st.reindex(context.Background()); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("page-deep", func(b *testing.B) {
		for b.Loop() {
			if _, err := st.Children(context.Background(), "", 99_000, 200); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func TestNestedJumpHostsAreNotSkipped(t *testing.T) {
	ctx, st := context.Background(), newStore(t)
	outer := &Session{Name: "outer", Protocol: "ssh", Host: "outer"}
	if err := st.Save(ctx, outer); err != nil {
		t.Fatal(err)
	}
	o := must(st.SaveFolder(ctx, Folder{Name: "O", Settings: Settings{JumpHostID: &outer.ID}}))(t)
	i := must(st.SaveFolder(ctx, Folder{Name: "I", ParentID: o.ID}))(t)
	inner := &Session{Name: "inner", Protocol: "ssh", Host: "inner", FolderID: i.ID}
	sw := &Session{Name: "sw", Protocol: "ssh", Host: "sw", FolderID: i.ID}
	if err := st.Save(ctx, inner, sw); err != nil {
		t.Fatal(err)
	}
	i.Settings.JumpHostID = &inner.ID
	must(st.SaveFolder(ctx, *i))(t)
	var got []string
	for _, h := range must(st.Route(ctx, sw))(t) {
		got = append(got, h.Session.Name)
	}
	if strings.Join(got, " ") != "outer inner sw" {
		t.Fatalf("route %v", got)
	}

	// Jump hosts in use are protected, except from what goes with them.
	if st.Delete(ctx, []string{outer.ID}) == nil || st.Delete(ctx, []string{inner.ID}) == nil {
		t.Fatal("a jump host in use was deleted")
	}
	if err := st.DeleteFolder(ctx, i.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.Delete(ctx, []string{sw.ID}); err != nil {
		t.Fatal(err)
	}
	if st.Delete(ctx, []string{outer.ID}) == nil {
		t.Fatal("the folder still uses it")
	}
}

func TestCloserProfileBeatsFolderUserName(t *testing.T) {
	name, prof := Settings{Username: p("admin")}, Settings{CredentialID: p("c")}
	for _, c := range []struct {
		layers []layer
		want   bool
	}{
		{[]layer{{"session", prof}, {"f", name}}, true},
		{[]layer{{"session", name}, {"f", prof}}, false},
		{[]layer{{"session", Settings{Username: p("admin"), CredentialID: p("c")}}}, false},
	} {
		if got := resolve(c.layers).ProfileFirst; got != c.want {
			t.Errorf("%+v: %v", c.layers, got)
		}
	}
}

// The closest choice of how to log in counts.
func TestKeyAndProfile(t *testing.T) {
	key, prof, none := Settings{Key: p("/k")}, Settings{CredentialID: p("c")}, Settings{Key: p("")}
	for _, c := range []struct {
		layers     []layer
		want, from string
	}{
		{[]layer{{"session", key}, {"f", prof}}, "/k", "session"},
		{[]layer{{"session", Settings{}}, {"f", key}}, "/k", "f"},
		{[]layer{{"session", prof}, {"f", key}}, "", "default"},
		{[]layer{{"session", none}, {"f", key}}, "", "session"},
		{[]layer{{"session", Settings{Key: p("/k"), CredentialID: p("c")}}}, "/k", "session"},
	} {
		if e := resolve(c.layers); e.Key != c.want || e.Origin["key"] != c.from {
			t.Errorf("%+v: %q %q", c.layers, e.Key, e.Origin["key"])
		}
	}
	if (&Settings{Key: p("id_rsa")}).Check() == nil {
		t.Error("a path that depends on where GeekTerm was started")
	}
}

func TestPlaintextIsNeverInheritedOrImplied(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	port := 2222
	f, err := st.SaveFolder(ctx, Folder{Name: "f", Settings: Settings{Port: &port, AllowPlaintext: true}})
	if err != nil || f.Settings.AllowPlaintext {
		t.Fatal("a folder can allow unencrypted protocols", err)
	}
	s := &Session{FolderID: f.ID, Name: "old", Protocol: ProtocolTelnet, Host: "10.0.0.1"}
	if err := st.Save(ctx, s); err != nil {
		t.Fatal(err)
	}
	if e, err := st.Effective(ctx, s); err != nil || e.Port != 23 {
		t.Fatal(e.Port, err)
	}
	if err := st.Save(ctx, &Session{Name: "raw", Protocol: ProtocolTCP, Host: "10.0.0.1"}); err == nil {
		t.Fatal("raw TCP without a port")
	}
	x := &Session{Name: "ssh", Protocol: ProtocolSSH, Host: "10.0.0.1", Settings: Settings{AllowPlaintext: true}}
	if err := st.Save(ctx, x); err != nil || x.Settings.AllowPlaintext {
		t.Fatal("the permission survives a change of protocol", err)
	}
}

func TestProxyLoginFollowsItsProxy(t *testing.T) {
	ctx, st := context.Background(), newStore(t)
	f := must(st.SaveFolder(ctx, Folder{Name: "Office", Settings: Settings{Proxy: p("socks5://office"), ProxyCredentialID: p("secret"), ProxyCommand: "x", Serial: &connection.Serial{}}}))(t)
	if f.Settings.ProxyCommand != "" || f.Settings.Serial != nil {
		t.Fatal("a folder can run a program", f.Settings)
	}
	for _, c := range []struct {
		set              Settings
		proxy, id, wants string
	}{
		{Settings{}, "socks5://office", "secret", ""},
		{Settings{Proxy: p("http://other")}, "http://other", "", ""},
		{Settings{Proxy: p("http://other"), ProxyCredentialID: p("own")}, "http://other", "own", ""},
		{Settings{Proxy: p("")}, "", "", ""},
		{Settings{ProxyCredentialID: p("stray")}, "socks5://office", "secret", ""},
		{Settings{ProxyCommand: "nc %h %p"}, "", "", "nc %h %p"},
	} {
		s := &Session{Name: "a", Host: "h", Protocol: "ssh", FolderID: f.ID, Settings: c.set}
		if err := st.Save(ctx, s); err != nil {
			t.Fatal(err)
		}
		e := must(st.Effective(ctx, s))(t)
		if e.Proxy != c.proxy || e.ProxyCredentialID != c.id || e.ProxyCommand != c.wants {
			t.Errorf("%+v: %+v", c, e)
		}
	}
	for _, s := range []Settings{{Proxy: p("http://u:p@h")}, {ProxyCommand: "x %z"}, {ProxyCommand: "x", Proxy: p("http://h")}, {ProxyCommand: "x\r\ny"}} {
		if st.Save(ctx, &Session{Name: "a", Host: "h", Protocol: "ssh", Settings: s}) == nil {
			t.Errorf("accepted %+v", s)
		}
	}
}

func TestSerialSession(t *testing.T) {
	ctx, st := context.Background(), newStore(t)
	s := &Session{Protocol: "serial", Host: " COM3 ", Settings: Settings{ProxyCommand: "x"}}
	if err := st.Save(ctx, s); err != nil || s.Name != "COM3" || s.Settings.Serial == nil || s.Settings.ProxyCommand != "" {
		t.Fatal(s, err)
	}
	if st.Save(ctx, &Session{Protocol: "serial", Host: "/etc/passwd"}) == nil {
		t.Fatal("accepted a file")
	}
}

func TestUnusedSettingsAreDropped(t *testing.T) {
	ctx, st := context.Background(), newStore(t)
	on := true
	full := func() Settings {
		return Settings{AllowPlaintext: true, LegacyAlgorithms: true, Proxy: p("socks5://"), ProxyCredentialID: p("c"), JumpHostID: p("?"),
			CredentialID: p("c"), ProxyCommand: "x %z", Forwards: []string{"bad"}, LogEnabled: &on, Serial: &connection.Serial{Baud: 1200}}
	}
	for _, s := range []*Session{{Protocol: ProtocolSerial, Host: "COM3"}, {Protocol: ProtocolLocal, Name: "l"}} {
		s.Settings = full()
		if err := st.Save(ctx, s); err != nil {
			t.Fatal(err)
		}
		g := s.Settings
		if g.AllowPlaintext || g.LegacyAlgorithms || g.Proxy != nil || g.ProxyCredentialID != nil || g.JumpHostID != nil || g.CredentialID != nil || g.ProxyCommand != "" || g.Forwards != nil || g.LogEnabled == nil {
			t.Errorf("%+v", g)
		}
		if (g.Serial != nil) != (s.Protocol == ProtocolSerial) {
			t.Error("serial settings", g.Serial)
		}
	}
	s := &Session{Protocol: ProtocolTelnet, Host: "h", Settings: Settings{LegacyAlgorithms: true, AllowPlaintext: true, Forwards: []string{"bad"}}}
	if err := st.Save(ctx, s); err != nil || s.Settings.LegacyAlgorithms || !s.Settings.AllowPlaintext {
		t.Fatal(s.Settings, err)
	}
}

func TestEditSeveral(t *testing.T) {
	ctx, st := context.Background(), newStore(t)
	user, port, on, bad := "old", 2222, true, "a\x00b"
	a := &Session{Name: "a", Protocol: "ssh", Host: "a", Tags: []string{"x", "y"}, Settings: Settings{Username: &user, Port: &port, LegacyAlgorithms: true, Forwards: []string{"D 1080"}}}
	b := &Session{Name: "b", Protocol: "ssh", Host: "b"}
	if err := st.Save(ctx, a, b); err != nil {
		t.Fatal(err)
	}
	ids := []string{a.ID, b.ID}
	if err := st.Edit(ctx, Change{IDs: ids, Keys: []string{"username", "logEnabled"}, Settings: Settings{LogEnabled: &on, Port: &port}, AddTags: []string{"y", "z"}, RemoveTags: []string{"x"}}); err != nil {
		t.Fatal(err)
	}
	a, _ = st.Get(ctx, a.ID)
	b, _ = st.Get(ctx, b.ID)
	if s := a.Settings; s.Username != nil || *s.Port != 2222 || !*s.LogEnabled || !s.LegacyAlgorithms || len(s.Forwards) != 1 || strings.Join(a.Tags, ",") != "y,z" {
		t.Errorf("%+v %v", s, a.Tags)
	}
	if s := b.Settings; s.Port != nil || !*s.LogEnabled || s.LegacyAlgorithms {
		t.Errorf("a setting that was not chosen was changed: %+v", s)
	}
	for name, c := range map[string]Change{
		"columns":   {IDs: ids, Keys: []string{"columns"}, Settings: Settings{Columns: new(5)}},
		"legacy":    {IDs: ids, Keys: []string{"legacyAlgorithms"}, Settings: Settings{LegacyAlgorithms: true}},
		"command":   {IDs: ids, Keys: []string{"remoteCommand"}},
		"agent":     {IDs: ids, Keys: []string{"agentForwarding"}, Settings: Settings{AgentForwarding: &on}},
		"invalid":   {IDs: ids, Keys: []string{"username"}, Settings: Settings{Username: &bad}},
		"self jump": {IDs: ids, Keys: []string{"username", "jumpHostId"}, Settings: Settings{Username: &user, JumpHostID: &b.ID}},
		"gone":      {IDs: append(ids, "nope"), Keys: []string{"username"}, Settings: Settings{Username: &user}},
	} {
		if st.Edit(ctx, c) == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if a, _ = st.Get(ctx, a.ID); a.Settings.Username != nil {
		t.Error("a refused change was carried out in part")
	}
}

func TestKeys(t *testing.T) {
	if b, err := Keys(`a\r\x1b\\\e`); err != nil || string(b) != "a\r\x1b\\\x1b" {
		t.Errorf("%q %v", b, err)
	}
	for _, s := range []string{`\`, `\q`, `\x1`, `\xzz`} {
		if _, err := Keys(s); err == nil {
			t.Errorf("%q was accepted", s)
		}
	}
}

func TestBelow(t *testing.T) {
	ctx, st := context.Background(), newStore(t)
	f, _ := st.SaveFolder(ctx, Folder{Name: "f"})
	g, _ := st.SaveFolder(ctx, Folder{Name: "g", ParentID: f.ID})
	st.Save(ctx, &Session{Name: "1", Protocol: "ssh", Host: "1", FolderID: f.ID}, &Session{Name: "2", Protocol: "ssh", Host: "2", FolderID: g.ID}, &Session{Name: "3", Protocol: "ssh", Host: "3"})
	if l, err := st.Below(ctx, f.ID, 10); err != nil || len(l) != 2 {
		t.Errorf("%v %v", l, err)
	}
}

func TestTelnetTLS(t *testing.T) {
	ctx, st, port := context.Background(), newStore(t), 2222
	f, err := st.SaveFolder(ctx, Folder{Name: "f", Settings: Settings{Port: &port, LegacyAlgorithms: true}})
	if err != nil {
		t.Fatal(err)
	}
	s := &Session{FolderID: f.ID, Name: "a", Protocol: ProtocolTelnetTLS, Host: "10.0.0.1", Settings: Settings{AllowPlaintext: true, RemoteCommand: "x"}}
	if err := st.Save(ctx, s); err != nil {
		t.Fatal(err)
	}
	if e, err := st.Effective(ctx, s); err != nil || e.Port != 992 || e.LegacyAlgorithms || s.Settings.AllowPlaintext || e.RemoteCommand != "" {
		t.Fatalf("%+v %v", e, err)
	}
	s.Settings.Port, s.Settings.LegacyAlgorithms = &port, true
	if err := st.Save(ctx, s); err != nil {
		t.Fatal(err)
	}
	if e, err := st.Effective(ctx, s); err != nil || e.Port != 2222 || !e.LegacyAlgorithms {
		t.Fatalf("%+v %v", e, err)
	}
}

func TestAJumpHostInUseIsNotDeletedAndItsUsersAreNamed(t *testing.T) {
	ctx, st := context.Background(), newStore(t)
	f := must(st.SaveFolder(ctx, Folder{Name: "Jump hosts"}))(t)
	b := &Session{Name: "bastion", Protocol: "ssh", Host: "b.example", FolderID: f.ID}
	if err := st.Save(ctx, b); err != nil {
		t.Fatal(err)
	}
	for i := range 11 {
		if err := st.Save(ctx, &Session{Name: fmt.Sprintf("sw%02d", i), Protocol: "ssh", Host: "10.0.0.1", Settings: Settings{JumpHostID: &b.ID}}); err != nil {
			t.Fatal(err)
		}
	}
	want := "used by 11 other sessions or folders; choose another one in them first: sw00, sw01, sw02, sw03, sw04, sw05, sw06, sw07, sw08, sw09, …"
	for what, err := range map[string]error{"session": st.Delete(ctx, []string{b.ID}), "folder": st.DeleteFolder(ctx, f.ID)} {
		if err == nil || !strings.HasSuffix(err.Error(), want) {
			t.Errorf("%s: %v", what, err)
		}
	}
	if _, err := st.Get(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
}

func TestSerialAndLocalSessionsKeepHowTheyLook(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)
	// Every setting of the terminal itself, so that a new one is not forgotten.
	var all Settings
	text := `{"scheme":"dracula","fontFamily":"Menlo","fontSize":20,"scrollback":5000,"screenReader":true,"lineHeight":1.2,"letterSpacing":1,"cursorStyle":"bar","cursorBlink":false,"boldBright":false,"contrast":4.5,"bell":"off","activity":true,"scrollSpeed":2,"fastScroll":6,"typeScrolls":false,"keepErased":true,"separators":" ","rightClick":"paste","middlePaste":false,"confirmPaste":false,"copySelect":true,"linkClick":true,"forceSelect":true,"reconnect":false,"retries":3,"optionMeta":true}`
	if err := json.Unmarshal([]byte(text), &all); err != nil {
		t.Fatal(err)
	}
	for _, s := range []*Session{{Protocol: ProtocolSSH, Host: "h"}, {Protocol: ProtocolSerial, Host: "COM3"}, {Protocol: ProtocolLocal, Name: "l"}} {
		s.Settings = all
		if err := st.Save(ctx, s); err != nil {
			t.Fatal(err)
		}
		g, err := st.Get(ctx, s.ID)
		if err != nil {
			t.Fatal(err)
		}
		g.Settings.Serial = nil
		b, _ := json.Marshal(g.Settings)
		var got, want map[string]any
		_ = json.Unmarshal(b, &got)
		_ = json.Unmarshal([]byte(text), &want)
		for k, v := range want {
			if got[k] != v {
				t.Errorf("%s: %s is %v", s.Protocol, k, got[k])
			}
		}
	}
}
