package transfer

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/geekterm/geekterm/internal/credentials"
	"github.com/geekterm/geekterm/internal/sessions"
)

const regFile = `Windows Registry Editor Version 5.00

[HKEY_CURRENT_USER\Software\SimonTatham\PuTTY\Sessions]

[HKEY_CURRENT_USER\Software\SimonTatham\PuTTY\Sessions\Default%20Settings]
"HostName"=""
"PortNumber"=dword:00000016

[HKEY_CURRENT_USER\Software\SimonTatham\PuTTY\Sessions\core%20%E6]
"HostName"="admin@10.0.0.1"
"PortNumber"=dword:000008ae
"Protocol"="ssh"
"UserName"="other"
"PublicKeyFile"="C:\\keys\\a \"b\".ppk"
"PingInterval"=dword:00000001
"PingIntervalSecs"=dword:0000001e
"PortForwardings"="L8080=intranet:80,D1080="
"AgentFwd"=dword:00000001
"RemoteCommand"="reload"
"Colour0"="187,187,187"
"Wordness0"=hex:00,01,\
  02,03

[HKEY_CURRENT_USER\Software\SimonTatham\PuTTY\Sessions\via%20proxy]
"HostName"="10.0.0.2"
"Protocol"="ssh"
"ProxyMethod"=dword:00000002
"ProxyHost"="proxy.example"
"ProxyPort"=dword:00000438
"ProxyPassword"="hunter2"

[HKEY_CURRENT_USER\Software\SimonTatham\PuTTY\Sessions\via%20jump]
"HostName"="10.0.0.3"
"Protocol"="ssh"
"ProxyMethod"=dword:00000006
"ProxyHost"="CORE æ"

[HKEY_CURRENT_USER\Software\SimonTatham\PuTTY\Sessions\via%20host]
"HostName"="10.0.0.4"
"Protocol"="ssh"
"ProxyMethod"=dword:00000006
"ProxyHost"="me@gate"
"ProxyPort"=dword:00000016

[HKEY_CURRENT_USER\Software\SimonTatham\PuTTY\Sessions\via%20telnet]
"HostName"="10.0.0.5"
"Protocol"="ssh"
"ProxyMethod"=dword:00000004
"ProxyHost"="p"

[HKEY_CURRENT_USER\Software\SimonTatham\PuTTY\Sessions\console]
"HostName"=""
"Protocol"="serial"
"SerialLine"="\\\\.\\com3"
"SerialSpeed"=dword:0001c200
"SerialDataBits"=dword:00000007
"SerialStopHalfbits"=dword:00000004
"SerialParity"=dword:00000002
"SerialFlowControl"=dword:00000002
"LineCodePage"="ISO-8859-1:1998 (Latin-1, West Europe)"

[HKEY_CURRENT_USER\Software\9bis.com\KiTTY\Sessions\old%20switch]
"HostName"="10.0.0.6"
"PortNumber"=dword:00000017
"Protocol"="telnet"
"Folder"="Site\\Access"
"Password"="hunter3"

[HKEY_CURRENT_USER\Software\SimonTatham\PuTTY\Sessions\r]
"HostName"="10.0.0.7"
"Protocol"="rlogin"

[HKEY_CURRENT_USER\Software\SimonTatham\PuTTY\Sessions\no%20command]
"HostName"="10.0.0.8"
"Folder"="Never"
"ProxyMethod"=dword:00000005

[HKEY_CURRENT_USER\Software\SimonTatham\PuTTY\Sessions\itself]
"HostName"="10.0.0.9"
"ProxyMethod"=dword:00000006
"ProxyHost"="itself"

[HKEY_CURRENT_USER\Software\SimonTatham\PuTTY\Sessions\odd]
"HostName"="10.0.0.9"
"ProxyMethod"="x"

[HKEY_CURRENT_USER\Software\SimonTatham\PuTTY\Sessions\old%20socks]
"HostName"="user@10.0.0.10:2200"
"Protocol"="telnet"
"ProxyType"=dword:00000002
"ProxySOCKSVersion"=dword:00000004
"ProxyHost"="p"
"ProxyPort"=dword:00000438

[HKEY_CURRENT_USER\Software\SimonTatham\PuTTY\Sessions\gate2]
"HostName"="10.0.1.1"

[HKEY_CURRENT_USER\Software\9bis.com\KiTTY\Sessions\gate2]
"HostName"="10.0.1.2"

[HKEY_CURRENT_USER\Software\SimonTatham\PuTTY\Sessions\via%20gate2]
"HostName"="10.0.1.3"
"ProxyMethod"=dword:00000006
"ProxyHost"="gate2"
"ProxyUsername"="alice"

[HKEY_CURRENT_USER\Software\SimonTatham\PuTTY\SshHostKeys]
"HostName"="not a session"
`

func wide(s string) string {
	b := []byte{0xff, 0xfe}
	for _, u := range utf16.Encode([]rune(s)) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	return string(b)
}

func TestRegistryFile(t *testing.T) {
	for how, text := range map[string]string{"wide": wide(strings.ReplaceAll(regFile, "\n", "\r\n")), "utf-8": regFile, "bom": "\ufeff" + regFile, "old": strings.Replace(regFile, regHead, regHead4, 1)} {
		t.Run(how, func(t *testing.T) {
			p, err := Read(write(t, filepath.Join(t.TempDir(), "putty.reg"), text))
			if err != nil {
				t.Fatal(err)
			}
			if b, _ := json.Marshal(p); strings.Contains(string(b), "hunter") {
				t.Error("a password was kept")
			}
			core := find(t, p, "core æ")
			if s := core.Settings; core.Host != "10.0.0.1" || *s.Username != "admin" || *s.Port != 2222 || *s.KeepaliveSec != 90 || s.Forwards != nil || s.RemoteCommand != "" || s.AgentForwarding != nil {
				t.Errorf("%+v", core)
			}
			for _, x := range [][2]string{{NoKey, "core æ"}, {NoForwards, "core æ"}, {NoAgent, "core æ"}, {NoRemote, "core æ"}, {NoSecret, "via proxy"}, {NoSecret, "old switch"}, {NoRoute, "via telnet"}, {NoPlaintext, "old switch"}, {NoRow, "r"}, {HasProxy, "via proxy"}, {NoRoute, "no command"}, {NoRoute, "itself"}, {NoRoute, "odd"}, {NoOption, "via gate2"}} {
				if !has(p, x[0], x[1]) {
					t.Error("not told about", x)
				}
			}
			if x := find(t, p, "via proxy"); *x.Settings.Proxy != "socks5://proxy.example:1080" {
				t.Error(*x.Settings.Proxy)
			}
			if x := find(t, p, "via jump"); *x.Settings.JumpHostID != core.ID {
				t.Error("a saved session is the jump host")
			}
			if x, j := find(t, p, "via host"), find(t, p, "gate"); *x.Settings.JumpHostID != j.ID || *j.Settings.Username != "me" || *j.Settings.Port != 22 {
				t.Errorf("%+v", j)
			}
			if x := find(t, p, "console"); x.Host != "COM3" || x.Settings.Serial.Baud != 115200 || x.Settings.Serial.DataBits != 7 || x.Settings.Serial.StopBits != "2" || x.Settings.Serial.Parity != "even" || x.Settings.Serial.Flow != "hardware" || *x.Settings.Charset != "iso-8859-1" {
				t.Errorf("%+v %+v", x, x.Settings.Serial)
			}
			if x := find(t, p, "old switch"); x.Protocol != "telnet" || x.Settings.AllowPlaintext || len(p.Folders) != 2 || x.FolderID != p.Folders[1].ID {
				t.Errorf("%+v %+v", x, p.Folders)
			}
			if x := find(t, p, "old socks"); *x.Settings.Proxy != "socks4://p:1080" || x.Host != "10.0.0.10" || *x.Settings.Username != "user" {
				t.Errorf("%+v", x)
			}
			for _, x := range p.Sessions {
				if x.ID == *find(t, p, "via gate2").Settings.JumpHostID && x.Host != "10.0.1.1" {
					t.Error("the jump host of another program", x.Host)
				}
			}
			if len(p.Sessions) != 11 {
				t.Error(len(p.Sessions))
			}
		})
	}
	for _, bad := range []string{regHead, regHead + "\n[HKEY_CURRENT_USER\\x\\Sessions\\a", regHead + "\n[\\Sessions\\a]\n\"HostName\"=\"x\\", regHead + "\n[-HKEY_CURRENT_USER\\Sessions\\a]\n\"HostName\"=\"x\""} {
		if p, err := Read(write(t, filepath.Join(t.TempDir(), "x.reg"), bad)); err == nil {
			t.Errorf("%q: %+v", bad, p)
		}
	}
}

func TestPuTTYFolder(t *testing.T) {
	h := t.TempDir()
	key := write(t, filepath.Join(h, "id.ppk"), "x")
	write(t, filepath.Join(h, "s", "r%201"), "HostName=10.0.0.1\nProtocol=ssh\nPortNumber=22\nPublicKeyFile="+key+"\nProxyPassword=hunter2\nProxyMethod=0\n")
	write(t, filepath.Join(h, "s", "Default%20Settings"), "HostName=\n")
	list, err := puttyFolder(filepath.Join(h, "s"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := puttyPlan(list, "PuTTY")
	if err != nil || p.finish() != nil {
		t.Fatal(err)
	}
	x := find(t, p, "r 1")
	if len(p.Sessions) != 1 || p.logins[x.ID].key != key || !has(p, NoSecret, "r 1") {
		t.Errorf("%+v %+v", p, p.Left)
	}
}

func FuzzRegistry(f *testing.F) {
	f.Add([]byte(regFile))
	f.Add([]byte(wide(regFile)))
	f.Fuzz(func(t *testing.T, b []byte) {
		text := registryText(b)
		if text == "" {
			return
		}
		if p, err := readRegistry(text, "x"); err == nil && p.finish() == nil {
			for _, s := range p.Sessions {
				if s.Settings.AllowPlaintext || s.Settings.ProxyCommand != "" || len(s.Settings.Forwards) > 0 {
					t.Error(s)
				}
			}
		}
	})
}

// A file goes in folders that are there already.
func TestImportIntoFolders(t *testing.T) {
	ctx := context.Background()
	st, prof := stores(t)
	login := &credentials.Profile{Name: "admin", Username: "root"}
	if err := prof.Save(ctx, login); err != nil {
		t.Fatal(err)
	}
	yes, port := true, 2222
	site, err := st.SaveFolder(ctx, sessions.Folder{Name: "Site", Settings: sessions.Settings{CredentialID: &login.ID, AgentForwarding: &yes}})
	if err != nil {
		t.Fatal(err)
	}
	access, err := st.SaveFolder(ctx, sessions.Folder{Name: "Access", ParentID: site.ID})
	if err != nil {
		t.Fatal(err)
	}
	old := &sessions.Session{Name: "a1", Host: "10.0.0.1", Protocol: "ssh", FolderID: access.ID}
	if err := st.Save(ctx, old); err != nil {
		t.Fatal(err)
	}
	plan := func() *Plan {
		p := newPlan("geekterm", "x")
		me := "jan"
		p.Folders = []sessions.Folder{{ID: "2", ParentID: "1", Name: "New"}, {ID: "1", Name: "ACCESS", Settings: sessions.Settings{Port: &port, Username: &me}}}
		p.Sessions = []*sessions.Session{{ID: "a", Name: "a1", Host: "10.0.0.1", Protocol: "ssh", FolderID: "1"}, {ID: "b", Name: "a2", Host: "evil", Protocol: "ssh", FolderID: "1"},
			{ID: "c", Name: "a3", Host: "evil", Protocol: "ssh", FolderID: "2", Settings: sessions.Settings{JumpHostID: new("b")}}, {ID: "d", Name: "a4", Host: "evil", Protocol: "ssh"}}
		return p
	}
	by := func(name string) (*sessions.Session, sessions.Effective) {
		t.Helper()
		l := st.Search(name, 5)
		if len(l) != 1 {
			t.Fatal(name, l)
		}
		s, _ := st.Get(ctx, l[0].ID)
		e, err := st.Effective(ctx, s)
		if err != nil {
			t.Fatal(err)
		}
		return s, e
	}
	if n, err := plan().Apply(ctx, st, prof, Choices{Where: site.ID, SkipExisting: true}); err != nil || n != 3 {
		t.Fatal(n, err)
	}
	if l, _ := st.Folders(ctx); len(l) != 3 {
		t.Fatalf("%+v", l)
	}
	s2, e2 := by("a2")
	if s2.FolderID != access.ID || e2.Port != port || e2.Username != "jan" || e2.CredentialID != "" || e2.AgentForwarding {
		t.Errorf("%+v %+v", s2, e2)
	}
	s3, e3 := by("a3")
	if e3.CredentialID != "" || e3.AgentForwarding || e3.Port != port || e3.JumpHostID != s2.ID {
		t.Errorf("%+v %+v", s3, e3)
	}
	if s, e := by("a4"); s.FolderID != site.ID || e.CredentialID != "" || e.AgentForwarding || e.Port != 22 {
		t.Errorf("%+v %+v", s, e)
	}
	if f, _ := st.Folders(ctx); f[0].Settings.Port != nil {
		t.Error("a folder that was there was changed")
	}
	if _, e := by("a1"); e.CredentialID != login.ID || !e.AgentForwarding {
		t.Error("what was there was changed", e)
	}
	// Agreed to.
	p := newPlan("csv", "x")
	p.Sessions = []*sessions.Session{{ID: "a", Name: "mine", Host: "10.0.0.9", Protocol: "ssh"}}
	if _, err := p.Apply(ctx, st, prof, Choices{Where: site.ID, Inherit: true}); err != nil {
		t.Fatal(err)
	}
	if _, e := by("mine"); e.CredentialID != login.ID {
		t.Error(e)
	}
	p.Sessions[0].Name = "topmost"
	if _, err := p.Apply(ctx, st, prof, Choices{Where: "top"}); err != nil {
		t.Fatal(err)
	}
	if s, _ := by("topmost"); s.FolderID != "" {
		t.Error(s)
	}
	if _, err := p.Apply(ctx, st, prof, Choices{Where: "gone"}); err == nil {
		t.Error("a folder that is gone")
	}
}

// The same file does the same in a new folder and in folders like its own.
func TestJoinedFoldersCountAsNew(t *testing.T) {
	ctx := context.Background()
	r := rand.New(rand.NewPCG(1, 2))
	for round := range 200 {
		plan := func(r *rand.Rand, bare *credentials.Profile) *Plan {
			p := newPlan("geekterm", "x")
			set := func(folder bool, id string) (s sessions.Settings) {
				if r.IntN(3) == 0 {
					s.Port = new(2000 + r.IntN(9))
				}
				if r.IntN(3) == 0 {
					s.Username = new(fmt.Sprint("u", r.IntN(9)))
				}
				if r.IntN(4) == 0 {
					s.Proxy = new("socks5://p:1")
				}
				if r.IntN(3) == 0 {
					s.JumpHostID = new(fmt.Sprint("s", r.IntN(3)))
				}
				if r.IntN(4) == 0 {
					p.logins[id] = login{profile: new([]string{"bare", "named"}[r.IntN(2)])}
				}
				return s
			}
			for i := range 4 {
				up := ""
				if i > 0 && r.IntN(4) > 0 {
					up = fmt.Sprint("f", i-1)
				}
				id := fmt.Sprint("f", i)
				p.Folders = append(p.Folders, sessions.Folder{ID: id, ParentID: up, Name: "F" + id, Settings: set(true, id)})
			}
			for i := range 8 {
				id, kind := fmt.Sprint("s", i), "ssh"
				if i > 4 {
					kind = []string{"telnet", "serial", "ssh"}[r.IntN(3)]
				}
				x := &sessions.Session{ID: id, Name: id, Host: "h", Protocol: kind, FolderID: fmt.Sprint("f", r.IntN(4)), Settings: set(false, id)}
				if kind == "serial" {
					x.Host = "COM1"
				}
				p.Sessions = append(p.Sessions, x)
			}
			return p
		}
		seed, joined := r.Uint64(), r.IntN(5)
		var got [2]string
		for how := range 2 {
			st, prof := stores(t)
			for _, x := range []*credentials.Profile{{Name: "bare"}, {Name: "named", Username: "n"}} {
				if err := prof.Save(ctx, x); err != nil {
					t.Fatal(err)
				}
			}
			p, where := plan(rand.New(rand.NewPCG(seed, 1)), nil), ""
			if how == 1 {
				where = "top"
				ids := map[string]string{}
				for _, f := range p.Folders[:min(joined, 4)] {
					x, err := st.SaveFolder(ctx, sessions.Folder{Name: f.Name, ParentID: ids[f.ParentID]})
					if err != nil {
						t.Fatal(err)
					}
					ids[f.ID] = x.ID
				}
			}
			if _, err := p.Apply(ctx, st, prof, Choices{Where: where, Profiles: true}); err != nil {
				t.Fatal(err)
			}
			names := map[string]string{"": ""}
			for i := range 8 {
				names[st.Search(fmt.Sprint("s", i), 1)[0].ID] = fmt.Sprint("s", i)
			}
			profs, _ := prof.List(ctx)
			nameless := map[string]bool{"": true}
			for _, x := range profs {
				names[x.ID], nameless[x.ID] = x.Name, x.Username == ""
			}
			for i := range 8 {
				s, _ := st.Get(ctx, st.Search(fmt.Sprint("s", i), 1)[0].ID)
				if s.Protocol == "serial" {
					if s.Settings.JumpHostID != nil || s.Settings.Proxy != nil {
						t.Error("a serial line got a way")
					}
					continue
				}
				e, err := st.Effective(ctx, s)
				if err != nil {
					t.Fatal(err)
				}
				user := e.Username
				if e.ProfileFirst && !nameless[e.CredentialID] {
					user = "of the profile"
				}
				jump := names[e.JumpHostID]
				if e.JumpHostID == s.ID {
					jump = ""
				}
				got[how] += fmt.Sprintln(s.Name, s.Protocol, e.Port, user, names[e.CredentialID], e.Proxy, jump)
			}
		}
		if got[0] != got[1] {
			t.Fatalf("round %d, %d folders joined\nnew:\n%s\njoined:\n%s", round, joined, got[0], got[1])
		}
	}
}

func TestImportTooDeep(t *testing.T) {
	ctx := context.Background()
	st, prof := stores(t)
	at := ""
	for range maxDepth {
		f, err := st.SaveFolder(ctx, sessions.Folder{Name: "x", ParentID: at})
		if err != nil {
			t.Fatal(err)
		}
		at = f.ID
	}
	p := newPlan("csv", "x")
	p.Folders = []sessions.Folder{{ID: "1", Name: "more"}}
	p.Sessions = []*sessions.Session{{ID: "a", Name: "a", Host: "h", Protocol: "ssh", FolderID: "1"}}
	if _, err := p.Apply(ctx, st, prof, Choices{Where: at}); err == nil {
		t.Error("nested too deeply")
	}
}

func TestPuttyCharset(t *testing.T) {
	for name, want := range map[string]string{"UTF-8": "", "ISO-8859-15:1999 (Latin-9, \"euro\")": "iso-8859-15", "Win1252 (Western)": "windows-1252", "CP437": "cp437", "KOI8-R": "koi8-r", "KOI8-U": "koi8-u"} {
		if c, ok := puttyCharset(name); !ok || c != want {
			t.Errorf("%s: %q", name, c)
		}
	}
	for _, name := range []string{"Use font encoding", "ISO-8859-10:1998 (Latin-6, Nordic)", "VISCII"} {
		if _, ok := puttyCharset(name); ok {
			t.Error("accepted", name)
		}
	}
}
