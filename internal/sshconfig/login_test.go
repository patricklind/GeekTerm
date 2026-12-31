package sshconfig

import (
	"os"
	"os/user"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestLogin(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".ssh", "more"), 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(home, ".ssh", name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("MY_AGENT", filepath.Join(home, "mine"))
	write("more/a", "Host 10.0.0.9\n IdentityFile ~/.ssh/included\n")
	write("config", `Include more/*
Host core
  HostName 10.0.0.1
  IdentityFile ~/.ssh/core.pub
  IdentitiesOnly yes
Host 10.0.0.2
  IdentityFile "%d/.ssh/%r-%h"
  IdentityAgent none
Host 10.0.0.3
  IdentityAgent $MY_AGENT
  PubkeyAuthentication no
Host 10.0.0.4
  IdentityAgent SSH_AUTH_SOCK
Match exec "touch `+filepath.Join(home, "ran")+`"
  IdentityFile ~/.ssh/never
Host *
  IdentityAgent "~/the agent.sock"
`)
	c, err := Read(filepath.Join(home, ".ssh", "config"), home, nil)
	if err != nil {
		t.Fatal(err)
	}
	in := func(n string) string { return filepath.Join(home, n) }
	for _, x := range []struct {
		name, address string
		want          Login
	}{
		{"core", "10.0.0.1", Login{Agent: in("the agent.sock"), Files: []string{in(".ssh/core.pub")}, Only: true}},
		// The name is only the user's own; the configuration has another address.
		{"core", "10.0.0.8", Login{Agent: in("the agent.sock")}},
		{"x", "10.0.0.2", Login{Agent: "none", Files: []string{in(".ssh/admin-10.0.0.2")}}},
		{"", "10.0.0.3", Login{Agent: in("mine"), Off: true}},
		{"", "10.0.0.4", Login{}},
		{"", "10.0.0.9", Login{Agent: in("the agent.sock"), Files: []string{in(".ssh/included")}}},
	} {
		if got, err := c.Login(x.name, x.address, "admin", 22); err != nil || !reflect.DeepEqual(got, x.want) {
			t.Errorf("%s %s: %+v, %v; want %+v", x.name, x.address, got, err, x.want)
		}
	}
	if _, err := os.Stat(in("ran")); err == nil {
		t.Error("a command of the configuration was run")
	}
}

func TestNetworkPaths(t *testing.T) {
	for p, want := range map[string]bool{`\\srv\share`: true, "//srv/share": true, `/\srv\share`: true, `\/srv/share`: true, `\??\UNC\srv\x`: true, `C:\Users\a`: false, "/home/a": false, "key": false} {
		if Network(p) != want {
			t.Errorf("%s: %v", p, !want)
		}
	}
	for p, want := range map[string]bool{`\\.\pipe\openssh-ssh-agent`: true, `\\.\PIPE\x`: true, `\\.\pipe\..\UNC\srv\pipe\x`: false, `\\.\pipe\../UNC/srv/pipe/x`: false, `\\.\pipe\x\..`: false, `\\srv\pipe\x`: false} {
		if LocalPipe(p) != want {
			t.Errorf("%s: %v", p, !want)
		}
	}
}

func TestMatch(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}
	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	mine := me.Username[strings.LastIndex(me.Username, `\`)+1:]
	path := filepath.Join(home, ".ssh", "config")
	text := `Host core
  HostName 10.1.0.1
Match host 10.1.*,!10.1.0.9
  IdentityFile /k/net
Match originalhost core user admin
  IdentityFile /k/alias
Match !user admin
  IdentityFile /k/notadmin
Match user=root host="SRV.example"
  IdentityFile /k/root
Match localuser ` + mine + ` host 10.9.9.9
  IdentityFile /k/me
Match host 10.1.0.1 exec "touch ` + filepath.ToSlash(filepath.Join(home, "ran")) + `"
  IdentityFile /k/never
Match final host 10.1.0.1
  IdentityFile /k/never
Match all
  IdentityFile /k/all
`
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	var left []string
	c, err := Read(path, home, func(what, text string) { left = append(left, what+" "+text) })
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 2 || !strings.HasPrefix(left[0], "match host 10.1.0.1 exec") || !strings.HasPrefix(left[1], "match final") {
		t.Errorf("%q", left)
	}
	for _, x := range []struct{ name, address, user, want string }{
		{"core", "10.1.0.1", "admin", "net alias all"},
		{"core", "10.1.0.1", "other", "net notadmin all"},
		{"", "10.1.0.9", "admin", "all"},
		{"", "10.1.0.7", "admin", "net all"},
		{"", "srv.EXAMPLE", "root", "notadmin root all"},
		{"", "10.9.9.9", "admin", "me all"},
	} {
		l, err := c.Login(x.name, x.address, x.user, 22)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, f := range l.Files {
			got = append(got, filepath.Base(f))
		}
		if strings.Join(got, " ") != x.want {
			t.Errorf("%s@%s: %v, want %s", x.user, x.address, got, x.want)
		}
	}
	if _, err := os.Stat(filepath.Join(home, "ran")); err == nil {
		t.Error("a command of the configuration was run")
	}
	// Without a name from outside, the one that the file gives counts.
	if err := os.WriteFile(path, []byte("Host a\n User root\nMatch user root\n Port 2200\nMatch user "+mine+"\n Port 2300\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if c, err = Read(path, home, nil); err != nil {
		t.Fatal(err)
	}
	for host, want := range map[string]string{"a": "2200", "b": "2300"} {
		o, err := c.Options(host, "")
		if err != nil || o[len(o)-1].Args[0] != want {
			t.Errorf("%s: %+v %v", host, o, err)
		}
	}
}

func TestSystemConfig(t *testing.T) {
	home, etc := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}
	for path, text := range map[string]string{
		filepath.Join(home, ".ssh", "config"): "Host a\n IdentitiesOnly no\n",
		filepath.Join(etc, "ssh_config"):      "Include more\nHost *\n IdentitiesOnly yes\nHost named\n",
		filepath.Join(etc, "more"):            "Host *\n IdentityFile /k/system\n",
	} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	c, err := Read(filepath.Join(home, ".ssh", "config"), home, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Also(filepath.Join(etc, "ssh_config")); err != nil {
		t.Fatal(err)
	}
	if err := c.Also(filepath.Join(etc, "gone")); !os.IsNotExist(err) {
		t.Error(err)
	}
	for host, only := range map[string]bool{"a": false, "b": true} {
		l, err := c.Login("", host, "u", 22)
		if err != nil || l.Only != only || len(l.Files) != 1 || filepath.Base(l.Files[0]) != "system" {
			t.Errorf("%s: %+v %v", host, l, err)
		}
	}
	if len(c.Names) != 1 {
		t.Error("the hosts of the system were listed as the user's", c.Names)
	}
}

// A name or user found in a block does not end it, also around an Include.
func TestBlockIsDecidedOnce(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".ssh")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"config": "Match host sw1\n HostName 10.0.0.1\n User other\n Include more\n IdentitiesOnly yes\nMatch host sw2\n Include more\nHost *\n IdentityAgent ~/late\n",
		"more":   "IdentityFile ~/one\nHost sw1\n IdentityAgent none\nMatch host sw1\n IdentityFile ~/no\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	c, err := Read(filepath.Join(dir, "config"), home, nil)
	if err != nil {
		t.Fatal(err)
	}
	in := func(n string) string { return filepath.Join(home, n) } // as the system writes it
	for name, want := range map[string]Login{
		"sw1": {Agent: "none", Files: []string{in("one")}, Only: true},
		"sw2": {Agent: in("late"), Files: []string{in("one")}},
		"sw3": {Agent: in("late")},
	} {
		address := name
		if name == "sw1" {
			address = "10.0.0.1"
		}
		if got, err := c.Login(name, address, "", 22); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v, %v; want %+v", name, got, err, want)
		}
	}
}
