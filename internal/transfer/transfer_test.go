package transfer

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/credentials"
	"github.com/geekterm/geekterm/internal/database"
	"github.com/geekterm/geekterm/internal/sessions"
	"github.com/geekterm/geekterm/internal/testssh"
)

func stores(t testing.TB) (*sessions.Store, *credentials.Store) {
	t.Helper()
	ctx := context.Background()
	db, err := database.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	st, err := sessions.NewStore(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	return st, credentials.NewStore(db, credentials.NewRegistry(credentials.OnePassword{}))
}

func write(t testing.TB, path, text string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func home(t testing.TB) string {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	return h
}

func find(t testing.TB, p *Plan, name string) *sessions.Session {
	t.Helper()
	for _, s := range p.Sessions {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("no session %q", name)
	return nil
}

func has(p *Plan, what, name string) bool {
	for _, l := range p.Left {
		for _, x := range l.Items {
			if l.What == what && x.Name == name {
				return true
			}
		}
	}
	return false
}

func TestOpenSSH(t *testing.T) {
	h := home(t)
	write(t, filepath.Join(h, ".ssh", "lab_key"), "key")
	write(t, filepath.Join(h, ".ssh", "conf.d", "lab.conf"), "Host lab-*\n  User lab\n  IdentityFile ~/.ssh/lab_key\nHost lab-sw1\n  HostName 10.0.0.1\n")
	marker := filepath.Join(h, "ran")
	src := `# comment
Include conf.d/*.conf
Host core "edge" !never
  HostName=%h.example.net
  Port 2222
  ProxyJump admin@bastion:2200,mid
  LocalForward 8080 localhost:80
  ServerAliveInterval 1m
Host old
  KexAlgorithms +diffie-hellman-group1-sha1
  ForwardAgent yes
  RemoteCommand show version
  Port 23x
Host classic
  ProxyCommand ssh -q -W %h:%p bastion
Host custom
  ProxyCommand nc -X 5 %h %p # with secret
  IdentityFile ~/.ssh/none
Match exec "touch ` + marker + `"
  User hacked
Host loop1
  ProxyJump loop2
Host loop2
  ProxyJump loop1
Host bad;name
Host *
  User first
  User second
  ProxyJump none
  IdentityAgent "~/agent dir/agent.sock"
`
	path := write(t, filepath.Join(h, ".ssh", "config"), src)
	p, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	core := find(t, p, "core")
	if core.Host != "core.example.net" || *core.Settings.Port != 2222 || *core.Settings.Username != "first" || *core.Settings.KeepaliveSec != 60 {
		t.Fatalf("%+v", core)
	}
	byID := map[string]*sessions.Session{}
	for _, s := range p.Sessions {
		byID[s.ID] = s
	}
	mid := byID[*core.Settings.JumpHostID]
	if mid.Host != "mid" || mid.Settings.JumpHostID == nil {
		t.Fatalf("%+v", mid)
	}
	if b := byID[*mid.Settings.JumpHostID]; b.Host != "bastion" || *b.Settings.Port != 2200 || *b.Settings.Username != "admin" {
		t.Fatalf("%+v", b)
	}
	if e := find(t, p, "edge"); *e.Settings.JumpHostID != mid.ID {
		t.Error("the same route was made twice")
	}
	if s := find(t, p, "lab-sw1"); s.Host != "10.0.0.1" || *s.Settings.Username != "lab" || p.logins[s.ID].key != filepath.Join(h, ".ssh", "lab_key") || p.logins[s.ID].agent != filepath.Join(h, "agent dir", "agent.sock") {
		t.Fatalf("%+v %+v", s, p.logins[s.ID])
	}
	if s := find(t, p, "classic"); s.Settings.JumpHostID == nil || byID[*s.Settings.JumpHostID].Host != "bastion" {
		t.Error("ssh -W is a jump host")
	}
	old := find(t, p, "old")
	if old.Settings.LegacyAlgorithms || old.Settings.AgentForwarding != nil || len(core.Settings.Forwards) > 0 || find(t, p, "custom").Settings.ProxyCommand != "" {
		t.Error("consent came from a file")
	}
	for what, name := range map[string]string{NoLegacy: "old", NoAgent: "old", NoForwards: "core", NoCommand: "custom", NoKey: "custom", NoOption: "remotecommand", NoRow: "bad;name", NoJump: "loop2"} {
		if !has(p, what, name) {
			t.Errorf("%s for %s is not listed: %+v", what, name, p.Left)
		}
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("Match exec ran a program")
	}
	if b, _ := os.ReadFile(path); string(b) != src {
		t.Error("the source was changed")
	}

	st, prof := stores(t)
	ctx := context.Background()
	v, err := p.Preview(ctx, st, prof)
	if err != nil || len(v.Keys) != 2 || v.Existing != 0 {
		t.Fatalf("%+v %v", v, err)
	}
	n, err := p.Apply(ctx, st, prof, Choices{Keys: true})
	if err != nil || n != len(p.Sessions) {
		t.Fatal(n, err)
	}
	if l, _ := prof.List(ctx); len(l) != 2 {
		t.Fatalf("%+v", l)
	}
	got := st.Search("core", 5)[0]
	s, _ := st.Get(ctx, got.ID)
	hops, err := st.Route(ctx, s)
	if err != nil || len(hops) != 3 || hops[0].Session.Host != "bastion" || hops[2].Effective.Port != 2222 {
		t.Fatalf("%+v %v", hops, err)
	}
	// Again: everything is known now.
	if v, _ := p.Preview(ctx, st, prof); v.Existing != n {
		t.Fatalf("%d of %d known", v.Existing, n)
	}
	if _, err := p.Apply(ctx, st, prof, Choices{SkipExisting: true}); err == nil {
		t.Error("imported twice")
	}
}

func TestOpenSSHIncludeLoop(t *testing.T) {
	h := home(t)
	p := write(t, filepath.Join(h, ".ssh", "config"), "Include config\nHost a\n")
	if _, err := Read(p); err == nil {
		t.Fatal("endless include accepted")
	}
}

func TestRoundTrip(t *testing.T) {
	ctx := context.Background()
	st, prof := stores(t)
	cp := &credentials.Profile{Name: "Work", Username: "admin", PasswordRef: "op://vault/item/password"}
	if err := prof.Save(ctx, cp); err != nil {
		t.Fatal(err)
	}
	str, port, on := func(s string) *string { return &s }, 2022, true
	outside := &sessions.Session{Name: "bastion", Protocol: "ssh", Host: "b"}
	other := &sessions.Session{Name: "unrelated", Protocol: "ssh", Host: "u"}
	if err := st.Save(ctx, outside, other); err != nil {
		t.Fatal(err)
	}
	top, err := st.SaveFolder(ctx, sessions.Folder{Name: "Site", Settings: sessions.Settings{CredentialID: &cp.ID, JumpHostID: &outside.ID, AgentForwarding: &on}})
	if err != nil {
		t.Fatal(err)
	}
	sub, err := st.SaveFolder(ctx, sessions.Folder{Name: "Core", ParentID: top.ID})
	if err != nil {
		t.Fatal(err)
	}
	a := &sessions.Session{Name: "r1", FolderID: sub.ID, Protocol: "ssh", Host: "r1", Tags: []string{"x"}, Meta: map[string]string{"rack": "4", "netbox": "https://nb.internal/dcim/devices/1/"}, Favorite: true,
		Settings: sessions.Settings{Port: &port, CredentialID: str(""), ProxyCommand: "nc --password hunter2 %h %p", Forwards: []string{"D 1080"}, LegacyAlgorithms: true}}
	b := &sessions.Session{Name: "old", FolderID: sub.ID, Protocol: "telnet", Host: "o", Settings: sessions.Settings{AllowPlaintext: true}}
	if err := st.Save(ctx, a, b); err != nil {
		t.Fatal(err)
	}
	out, n, err := Export(ctx, st, prof, nil, sub.ID)
	if err != nil || n != 3 {
		t.Fatal(n, err)
	}
	for _, secret := range []string{"hunter2", "op://", "unrelated", cp.ID, "nb.internal"} {
		if strings.Contains(string(out), secret) {
			t.Errorf("the export contains %q", secret)
		}
	}

	// A file cannot say which device in NetBox a session is.
	p, err := Read(write(t, filepath.Join(t.TempDir(), "x.json"), strings.Replace(string(out), `"rack": "4"`, `"rack": "4", "netbox": "https://nb/dcim/devices/1/"`, 1)))
	if err != nil {
		t.Fatal(err)
	}
	if r1 := find(t, p, "r1"); len(r1.Meta) != 1 {
		t.Error(r1.Meta)
	}
	for what, name := range map[string]string{NoCommand: "r1", NoForwards: "r1", NoLegacy: "r1", NoPlaintext: "old", NoAgent: "Site"} {
		if !has(p, what, name) {
			t.Errorf("%s for %s is not listed", what, name)
		}
	}
	for _, use := range []bool{false, true} {
		if v, err := p.Preview(ctx, st, prof); err != nil || !reflect.DeepEqual(v.Profiles, []string{"Work"}) {
			t.Fatalf("%+v %v", v, err)
		}
		name := map[bool]string{false: "Copy", true: "Copy with logins"}[use]
		if _, err := p.Apply(ctx, st, prof, Choices{Folder: name, Profiles: use}); err != nil {
			t.Fatal(err)
		}
		folders, _ := st.Folders(ctx)
		root := ""
		for _, f := range folders {
			if f.Name == name {
				root = f.ID
			}
		}
		var got *sessions.Session
		all, _ := st.All(ctx)
		for _, s := range all {
			e, err := st.Effective(ctx, s)
			if err != nil {
				t.Fatal(err)
			}
			for id := s.FolderID; id != ""; {
				if id == root {
					if s.Name == "old" && (e.CredentialID != "") != use {
						t.Errorf("logins %v: %q", use, e.CredentialID)
					}
					if s.Name == "r1" {
						got = s
					}
				}
				next := ""
				for _, f := range folders {
					if f.ID == id {
						next = f.ParentID
					}
				}
				id = next
			}
		}
		if got == nil || got.ID == a.ID || !got.Favorite || got.Meta["rack"] != "4" || *got.Settings.Port != port || got.Settings.CredentialID == nil || *got.Settings.CredentialID != "" {
			t.Fatalf("%+v", got)
		}
		if hops, err := st.Route(ctx, got); err != nil || len(hops) != 2 || hops[0].Session.ID == outside.ID {
			t.Fatalf("%+v %v", hops, err)
		}
	}
	if x, _ := st.Get(ctx, a.ID); x.Settings.ProxyCommand == "" || x.Meta["netbox"] == "" {
		t.Error("the original was changed")
	}
}

func TestCSV(t *testing.T) {
	text := "\ufeffNavn;Host;Port;Gruppe;Password;Rack\nr1;10.0.0.1;22;Site/Core;hunter2;4\nr2;10.0.0.2;abc;;;\nr3;bad host;;;;\n\"r4\";10.0.0.4;;Site/Core;;\n"
	p, err := Read(write(t, filepath.Join(t.TempDir(), "x.csv"), text))
	if err != nil {
		t.Fatal(err)
	}
	r1 := find(t, p, "r1")
	if len(p.Sessions) != 2 || len(p.Folders) != 2 || r1.Meta["Rack"] != "4" || !has(p, NoSecret, "Password") || !has(p, NoRow, "3") || !has(p, NoRow, "4") {
		t.Fatalf("%+v %+v", p.Sessions, p.Left)
	}
	if b, _ := json.Marshal(p); strings.Contains(string(b), "hunter2") {
		t.Error("a password was read")
	}
	if _, err := Read(write(t, filepath.Join(t.TempDir(), "y.csv"), "a,b\n1,2\n")); err == nil {
		t.Error("a table without hosts was accepted")
	}
}

func TestHostileJSON(t *testing.T) {
	ctx := context.Background()
	st, prof := stores(t)
	mine := &sessions.Session{Name: "mine", Protocol: "ssh", Host: "m"}
	if err := st.Save(ctx, mine); err != nil {
		t.Fatal(err)
	}
	read := func(s string) (*Plan, error) {
		return Read(write(t, filepath.Join(t.TempDir(), "x.json"), `{"format":"geekterm-sessions","version":1,`+s+`}`))
	}
	// References to what exists here are not followed.
	p, err := read(`"folders":[{"id":"f","name":"F"}],"sessions":[{"id":"` + mine.ID + `","folderId":"f","name":"x","protocol":"ssh","host":"h","settings":{"credentialId":"c","proxyCredentialId":"c"}}]`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Apply(ctx, st, prof, Choices{Profiles: true}); err != nil {
		t.Fatal(err)
	}
	x, _ := st.Get(ctx, st.Search("x", 1)[0].ID)
	if x.ID == mine.ID || x.Settings.CredentialID != nil || x.Settings.JumpHostID != nil {
		t.Fatalf("%+v", x)
	}
	if m, _ := st.Get(ctx, mine.ID); m == nil || m.Host != "m" {
		t.Error("an existing session was replaced")
	}
	if _, err := read(`"sessions":[{"id":"s","name":"x","protocol":"ssh","host":"h","settings":{"jumpHostId":"` + mine.ID + `"}}]`); err == nil {
		t.Error("a jump host outside the file was accepted")
	}
	for name, s := range map[string]string{
		"folder loop":   `"folders":[{"id":"a","parentId":"b","name":"A"},{"id":"b","parentId":"a","name":"B"}],"sessions":[{"id":"s","folderId":"a","name":"n","protocol":"ssh","host":"h"}]`,
		"duplicate ids": `"sessions":[{"id":"s","name":"n","protocol":"ssh","host":"h"},{"id":"s","name":"m","protocol":"ssh","host":"h"}]`,
	} {
		p, err := read(s)
		if err != nil {
			t.Fatal(err)
		}
		before, _ := st.All(ctx)
		if _, err := p.Apply(ctx, st, prof, Choices{SkipExisting: true}); err == nil {
			t.Errorf("%s was accepted", name)
		}
		if after, _ := st.All(ctx); len(after) != len(before) {
			t.Errorf("%s left something behind", name)
		}
	}
	if _, err := Read(write(t, filepath.Join(t.TempDir(), "x.json"), `{"format":"geekterm-sessions","version":2}`)); err == nil {
		t.Error("a newer version was accepted")
	}
}

func FuzzOpenSSH(f *testing.F) {
	f.Add("Host a b\n ProxyJump b,c\nHost *\n User=\"x y\"\nMatch host a\n")
	f.Add("Host a\nProxyCommand ssh -W %h:%p a\nHostName %h%%")
	h := f.TempDir()
	f.Setenv("HOME", h)
	f.Setenv("USERPROFILE", h)
	f.Fuzz(func(t *testing.T, s string) {
		if strings.Contains(strings.ToLower(s), "include") {
			t.Skip()
		}
		p, err := Read(write(t, filepath.Join(t.TempDir(), "config"), s))
		if err != nil {
			return
		}
		for _, x := range p.Sessions {
			if x.Settings.ProxyCommand != "" || len(x.Settings.Forwards) > 0 {
				t.Fatal("consent came from a file")
			}
		}
	})
}

func TestOpenSSHTraps(t *testing.T) {
	h := home(t)
	t.Setenv("API_TOKEN", "ghp_secret")
	ssh := filepath.Join(h, ".ssh")
	write(t, filepath.Join(ssh, "d", ".old"), "Host r1\n HostName 10.9.9.9\n")
	write(t, filepath.Join(ssh, "d", "new"), "Host r1\n HostName 10.0.0.1\n")
	write(t, filepath.Join(ssh, "d", "sub", "x"), "Host never\n")
	p, err := Read(write(t, filepath.Join(ssh, "config"), "\ufeffHost a\n HostName 10.0.0.2\n User root\nHost *\nInclude d/*\nInclude /*/*/*/*\nHost leak\n HostName ${API_TOKEN}.example.net\n"+
		"Host b\n User bob\n ProxyJump %r@gate\n CanonicalizeHostname yes\n IdentityFile //server/share/key\nHost lost\n ProxyJump bas/tion\nHost self\n ProxyJump root@self:2222\n"))
	if err != nil {
		t.Fatal(err)
	}
	if s := find(t, p, "r1"); s.Host != "10.0.0.1" {
		t.Errorf("a hidden file was read: %s", s.Host)
	}
	b := find(t, p, "b")
	if b.Host != "b" || *b.Settings.Username != "bob" {
		t.Errorf("settings of another host: %+v", b)
	}
	if g := find(t, p, "gate"); *g.Settings.Username != "bob" || *b.Settings.JumpHostID != g.ID {
		t.Errorf("%+v", g)
	}
	for _, s := range p.Sessions {
		if s.Name == "lost" || s.Name == "never" || strings.Contains(s.Host, "ghp") {
			t.Errorf("imported %s %s", s.Name, s.Host)
		}
	}
	for what, name := range map[string]string{NoRoute: "lost", NoJump: "self", NoOption: "include", NoKey: "b", NoRow: "leak"} {
		if !has(p, what, name) {
			t.Errorf("%s for %s is not listed", what, name)
		}
	}
	if !has(p, NoOption, "canonicalizehostname") {
		t.Error("canonicalizehostname is not listed")
	}
}

func TestLargeOpenSSHEndsSoon(t *testing.T) {
	h := home(t)
	for name, s := range map[string]string{
		"keys":  strings.Repeat("IdentityFile /x\n", 3000) + "Host " + strings.Repeat("a", 3) + hosts(3000),
		"hosts": strings.ReplaceAll(hosts(60000), " ", "\nHost "),
	} {
		start := time.Now()
		p, err := Read(write(t, filepath.Join(h, ".ssh", name), s))
		if d := time.Since(start); d > 10*time.Second*testssh.Slow {
			t.Errorf("%s took %v", name, d)
		}
		if err == nil {
			for _, l := range p.Left {
				if len(l.Items) > maxShown {
					t.Errorf("%d items", len(l.Items))
				}
			}
		}
	}
}

func hosts(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, " h%d", i)
	}
	return b.String()
}

func TestLoginsAreNeverSwapped(t *testing.T) {
	ctx := context.Background()
	st, prof := stores(t)
	if err := prof.Save(ctx, &credentials.Profile{Name: "B"}); err != nil {
		t.Fatal(err)
	}
	p, err := Read(write(t, filepath.Join(t.TempDir(), "x.json"), `{"format":"geekterm-sessions","version":1,
		"folders":[{"id":"f","name":"F","login":"B","settings":{"proxy":"http://p.example:8080","logEnabled":true}},{"id":"g","name":"G","settings":{"jumpHostId":"gone"}}],
		"sessions":[{"id":"s","folderId":"f","name":"n\u200b","protocol":"ssh","host":"h","login":"A","settings":{"logEnabled":true}},{"id":"d","folderId":"g","name":"direct","protocol":"ssh","host":"h"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if !has(p, NoRoute, "direct") || !has(p, HasProxy, "F") || !has(p, HasLog, "n\ufffd") || len(p.Sessions) != 1 {
		t.Errorf("%+v", p.Left)
	}
	if _, err := p.Apply(ctx, st, prof, Choices{Profiles: true}); err != nil {
		t.Fatal(err)
	}
	all, _ := st.All(ctx)
	if e, _ := st.Effective(ctx, all[0]); e.CredentialID != "" {
		t.Error("the login of the folder was used instead")
	}
}

func TestCSVColumns(t *testing.T) {
	ctx := context.Background()
	st, prof := stores(t)
	p, err := Read(write(t, filepath.Join(t.TempDir(), "x.csv"), "Hostname,IP Address,PW,PSK,Rack\nsw1,10.0.0.1,hunter2,hunter2,4\n"))
	if err != nil {
		t.Fatal(err)
	}
	if s := find(t, p, "sw1"); s.Host != "10.0.0.1" || len(s.Meta) != 1 || !reflect.DeepEqual(p.Columns, []string{"Rack"}) {
		t.Fatalf("%+v", s)
	}
	for _, keep := range []bool{false, true} {
		if _, err := p.Apply(ctx, st, prof, Choices{Folder: fmt.Sprint(keep), Columns: keep}); err != nil {
			t.Fatal(err)
		}
		if all, _ := st.All(ctx); (len(all[0].Meta)+len(all[len(all)-1].Meta) > 0) != keep {
			t.Errorf("keep %v: %+v", keep, all)
		}
	}
}

func TestAnImportNeverTypes(t *testing.T) {
	p, err := Read(write(t, filepath.Join(t.TempDir(), "x.json"), `{"format":"geekterm-sessions","version":1,
		"folders":[{"id":"f","name":"F","settings":{"antiIdleSec":10,"antiIdleText":"reload\\r","configCommand":"reload","noPager":true,"maps":[{"key":"Enter","menu":"","text":"reload\\r"}]}}],
		"sessions":[{"id":"s","folderId":"f","name":"s","protocol":"ssh","host":"h","settings":{"configCommand":"write erase","deviceKind":"ios","antiIdleSec":5,"remoteCommand":"rm -rf x","promptNames":["cr2"],"loginSteps":[{"wait":"#","send":"text","text":"reload\\r"}],"logName":"../../{name}"}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	s := p.Sessions[0].Settings
	if s.RemoteCommand != "" || s.LoginSteps != nil || s.PromptNames != nil || s.AntiIdleSec != nil || p.Folders[0].Settings.AntiIdleSec != nil || p.Folders[0].Settings.AntiIdleText != nil || s.ConfigCommand != nil || p.Folders[0].Settings.ConfigCommand != nil || *s.DeviceKind != "ios" {
		t.Errorf("%+v", s)
	}
	if !has(p, NoIdle, "F") || !has(p, NoIdle, "s") || !has(p, NoRemote, "s") || !has(p, NoSteps, "s") || !has(p, NoConfig, "F") || !has(p, NoConfig, "s") || !has(p, NoPager, "F") || !has(p, NoKeys, "F") || p.Folders[0].Settings.NoPager != nil || p.Folders[0].Settings.Maps != nil {
		t.Errorf("%+v", p.Left)
	}
}

// A file must not choose a key by itself.
func TestKeyOfASession(t *testing.T) {
	ctx := context.Background()
	st, prof := stores(t)
	agent, file, bad := "agent:system:SHA256:"+strings.Repeat("a", 43), "~/.ssh/lab", "C:relative"
	f, err := st.SaveFolder(ctx, sessions.Folder{Name: "F", Settings: sessions.Settings{Key: &agent}})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Save(ctx, &sessions.Session{Name: "k1", FolderID: f.ID, Protocol: "ssh", Host: "a", Settings: sessions.Settings{Key: &file}}, &sessions.Session{Name: "k2", FolderID: f.ID, Protocol: "ssh", Host: "b"}); err != nil {
		t.Fatal(err)
	}
	out, _, err := Export(ctx, st, prof, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	read := func(text string) *Plan {
		p, err := Read(write(t, filepath.Join(t.TempDir(), "x.json"), text))
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	for _, use := range []bool{false, true} {
		p := read(string(out))
		if v, err := p.Preview(ctx, st, prof); err != nil || !reflect.DeepEqual(v.Keys, []string{agent, file}) {
			t.Fatalf("%+v %v", v, err)
		}
		st2, prof2 := stores(t)
		if _, err := p.Apply(ctx, st2, prof2, Choices{Folder: "x", Keys: use}); err != nil {
			t.Fatal(err)
		}
		all, _ := st2.All(ctx)
		for _, s := range all {
			e, err := st2.Effective(ctx, s)
			if want := map[bool]string{true: map[string]string{"k1": file, "k2": agent}[s.Name]}[use]; err != nil || e.Key != want || e.CredentialID != "" {
				t.Errorf("%s %v: %q %v", s.Name, use, e.Key, err)
			}
		}
		if l, _ := prof2.List(ctx); len(l) != 0 {
			t.Error(l)
		}
	}
	if p := read(strings.Replace(string(out), file, bad, 1)); !has(p, NoKey, "k1") || len(p.Sessions) != 2 {
		t.Errorf("%+v", p.Left)
	}
}

// A table from a spreadsheet that is not UTF-8 is read as Windows-1252, and says
// so with the letters to look at. What cannot be that is refused.
func TestCSVInOtherLetters(t *testing.T) {
	read := func(s string) (*Plan, error) { return Read(write(t, filepath.Join(t.TempDir(), "x.csv"), s)) }
	p, err := read("navn;v\xe6rt;gruppe;password;rack\nK\xf8ge \x80;10.0.0.1;\xc5rhus;hemmelig\xe6;\xe6\nplain;10.0.0.2;;;\n")
	if err != nil {
		t.Fatal(err)
	}
	find(t, p, "Køge €")
	if len(p.Folders) != 1 || p.Folders[0].Name != "Århus" || !has(p, HasCharset, "Køge € · Århus") {
		t.Fatalf("%+v %+v", p.Folders, p.Left)
	}
	if b, _ := json.Marshal(p); strings.Contains(string(b), "hemmelig") {
		t.Error("a password was read")
	}
	// A password can stand in a note.
	if p, err = read("host;notes;user;tags\n10.0.0.1;login hemmelig\xe6;hemmelig\xe6;hemmelig\xe6\n"); err != nil || !has(p, HasCharset, "x") {
		t.Fatal(err, p)
	}
	if b, _ := json.Marshal(p.Left); strings.Contains(string(b), "hemmelig") {
		t.Error("a note is shown", string(b))
	}
	// One bad byte does not make a whole table Windows-1252.
	if _, err = read("host,name\n10.0.0.1,K\xc3\xb8ge\n10.0.0.2,\xc3\x85rhus\n10.0.0.3,x\xff\n"); err == nil || !strings.Contains(err.Error(), "CSV UTF-8") {
		t.Error(err)
	}
	if p, err = read("host,name\n10.0.0.1,K\xf8ge \xc3\xb8 \xe6\n"); err != nil || len(p.Sessions) != 1 { // mostly not
		t.Error(err)
	}
	// It is said also when no session has such letters.
	if p, err = read("host;bem\xe6rkning\n10.0.0.1;\n"); err != nil || !has(p, HasCharset, "x") {
		t.Fatal(err, p)
	}
	for _, s := range []string{"host,name\n10.0.0.1,Køge\n", "\ufeffhost,name\n10.0.0.1,Køge\n"} {
		if p, err = read(s); err != nil || has(p, HasCharset, "Køge") || len(p.Left) != 0 {
			t.Error(err, p)
		}
		find(t, p, "Køge")
	}
	// UTF-16 says what it is.
	u := "\xff\xfe"
	for _, r := range "host\tname\n10.0.0.1\tKøge\n" {
		u += string([]byte{byte(r), byte(r >> 8)})
	}
	if p, err = read(u); err != nil || len(p.Left) != 0 {
		t.Fatal(err, p)
	}
	find(t, p, "Køge")
	for _, s := range []string{u[2:], "host,name\n10.0.0.1,\xe6\x81\n"} {
		if _, err = read(s); err == nil || !strings.Contains(err.Error(), "CSV UTF-8") {
			t.Error(err)
		}
	}
}

// A table goes out and in again as it was, and no cell of it is a formula.
func TestTableRoundTrip(t *testing.T) {
	ctx := context.Background()
	st, _ := stores(t)
	user, port := "admin", 2222
	f, err := st.SaveFolder(ctx, sessions.Folder{Name: "Site/A", Settings: sessions.Settings{Username: &user, Port: &port}})
	if err != nil {
		t.Fatal(err)
	}
	formula := `=HYPERLINK("http://x")`
	for _, s := range []*sessions.Session{
		{Name: formula, Host: "h1", Protocol: "ssh", FolderID: f.ID, Description: "+1, \"two\"\nlines; Køge", Tags: []string{"@a", "b"}, Meta: map[string]string{"Rack": "-4", "enable password": "hunter2", "=Site": "'quoted", "host": "wrong"}},
		{Name: "'=x", Host: "h2", Protocol: "ssh", Settings: sessions.Settings{Username: &formula}},
		{Name: "shell", Protocol: "local"},
	} {
		if err := st.Save(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	for _, comma := range ",;" {
		b, n, err := Table(ctx, st, "", comma)
		if err != nil || n != 3 || strings.Contains(string(b), "hunter2") {
			t.Fatal(n, err, string(b))
		}
		r := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(b), "\ufeff")))
		r.Comma = comma
		rows, err := r.ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range slices.Concat(rows...) {
			if c != "" && strings.Contains("=+-@\t\r", c[:1]) {
				t.Errorf("a formula: %q", c)
			}
		}
		// The name of the file does not matter.
		for _, name := range []string{"x.csv", "x.txt"} {
			p, err := Read(write(t, filepath.Join(t.TempDir(), name), string(b)))
			if err != nil {
				t.Fatal(err)
			}
			s := find(t, p, formula)
			if len(p.Sessions) != 3 || len(p.Left) != 0 || len(p.Folders) != 1 || p.Folders[0].Name != "Site-A" ||
				s.Host != "h1" || *s.Settings.Port != port || *s.Settings.Username != user || s.Description != "+1, \"two\"\nlines; Køge" ||
				!reflect.DeepEqual(s.Tags, []string{"@a", "b"}) || !reflect.DeepEqual(s.Meta, map[string]string{"Rack": "-4", "=Site": "'quoted"}) {
				t.Fatalf("%+v %+v %+v", s, p.Folders, p.Left)
			}
			if x := find(t, p, "'=x"); *x.Settings.Username != formula {
				t.Error(*x.Settings.Username)
			}
		}
	}
}

func TestFilesThatAreSomethingElse(t *testing.T) {
	read := func(name, text string) error {
		_, err := Read(write(t, filepath.Join(t.TempDir(), name), text))
		return err
	}
	for text, want := range map[string]string{
		"PK\x03\x04....xl/workbook.xml": "Excel", "\xd0\xcf\x11\xe0": "Excel", "PK\x03\x04....word/x": "packed", "SQLite format 3\x00": "Put Back a Backup",
	} {
		if err := read("x.csv", text); err == nil || !strings.Contains(err.Error(), want) {
			t.Error(want, err)
		}
	}
	if err := read("x.tsv", "name\thost\nr1\t10.0.0.1\n"); err != nil {
		t.Error(err)
	}
	if err := read("config", "Host r1,r2\n  HostName 10.0.0.1\n"); err != nil { // not a table
		t.Error(err)
	}
}
