package sshconfig

import (
	"os"
	"path/filepath"
	"reflect"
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
