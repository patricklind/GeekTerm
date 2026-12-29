package app

import (
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/geekterm/geekterm/internal/keys"
	"github.com/geekterm/geekterm/internal/sessions"
	"github.com/geekterm/geekterm/internal/testssh"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

func TestKeyService(t *testing.T) {
	c := core(t)
	s := NewKeyService(c)
	s.home = t.TempDir()
	if l, err := s.List(); err != nil || l == nil || len(l) != 0 {
		t.Fatal(l, err)
	}
	os.Mkdir(s.dir(), 0o700)
	for name, text := range map[string]string{"config": "Host *", "known_hosts": "x", "authorized_keys": "x", "notes.txt": "hello"} {
		os.WriteFile(filepath.Join(s.dir(), name), []byte(text), 0o600)
	}
	k, err := keys.Generate("ed25519")
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(s.dir(), "id_test")
	made, err := s.write(p, k, "me", "phrase")
	if err != nil {
		t.Fatal(err)
	}
	l, err := s.List()
	if err != nil || len(l) != 1 || l[0].ID != made.ID || !l[0].Encrypted || l[0].Comment != "me" {
		t.Fatal(l, err)
	}
	if again, _ := s.List(); again[0].ID != made.ID {
		t.Error("the id changed")
	}
	if _, _, err := s.load(made.ID, "wrong"); err == nil {
		t.Error("a wrong passphrase was accepted")
	}
	if _, _, err := s.load(made.ID, "phrase"); err != nil {
		t.Error(err)
	}
	// Only ids that were handed out reach a file.
	for _, id := range []string{p, "../id_test", ""} {
		if _, _, err := s.load(id, "phrase"); err == nil {
			t.Error("read a file by its path", id)
		}
	}
	if _, err := s.Install(context.Background(), made.ID, "none", KeyTarget{}); err == nil || !strings.Contains(err.Error(), "not connected") {
		t.Error(err)
	}
	if runtime.GOOS != "windows" {
		t.Setenv("SSH_AUTH_SOCK", "")
		if err := s.AddToAgent(context.Background(), made.ID, "phrase", 0); err == nil || !strings.Contains(err.Error(), "no agent") {
			t.Error(err)
		}
	}
	if err := s.AddToAgent(context.Background(), made.ID, "phrase", -1); err == nil {
		t.Error("negative time accepted")
	}
	c.Memory.Put("x", "y")
	c.Lock()
	if _, ok := c.Memory.Get("x"); ok {
		t.Error("the lock forgot nothing")
	}
}
func TestKeyServiceInstallsAgentPublicKeyToConfirmedSession(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the remote install command uses a Unix shell")
	}
	dir, err := os.MkdirTemp("/tmp", "gt-agent")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	ring, sock := agent.NewKeyring(), filepath.Join(dir, "agent")
	key, err := keys.Generate("ed25519")
	if err != nil {
		t.Fatal(err)
	}
	pub, err := ssh.NewPublicKey(key.Public())
	if err != nil {
		t.Fatal(err)
	}
	if err := ring.Add(agent.AddedKey{PrivateKey: key, Comment: "from agent"}); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go agent.ServeAgent(ring, c)
		}
	}()
	t.Setenv("SSH_AUTH_SOCK", sock)

	x := newQuiet(t)
	remoteHome := t.TempDir()
	srv := testssh.Start(t, testssh.Options{Password: x.pw, Exec: func(command string, c ssh.Channel) uint32 {
		cmd := exec.Command("/bin/sh", "-c", command)
		cmd.Env = []string{"HOME=" + remoteHome, "PATH=/usr/bin:/bin"}
		cmd.Stdin, cmd.Stdout, cmd.Stderr = c, c, c.Stderr()
		if err := cmd.Run(); err != nil {
			if exit, ok := err.(*exec.ExitError); ok {
				return uint32(exit.ExitCode())
			}
			return 1
		}
		return 0
	}})
	id := x.session("server", sessions.ProtocolSSH, srv.Host, srv.Port, nil)
	term := x.open(id).term
	service := NewKeyService(x.c)
	target, err := service.Target(term)
	if err != nil || target.User != "lab" || target.Address != srv.Addr {
		t.Fatalf("unexpected connected target: %+v %v", target, err)
	}
	list, err := service.InAgent(x.ctx, "system")
	if err != nil || len(list) != 1 || list[0].Fingerprint != ssh.FingerprintSHA256(pub) {
		t.Fatalf("agent key not listed: %+v %v", list, err)
	}
	added, err := service.Install(x.ctx, list[0].Key, term, target)
	if err != nil || !added {
		t.Fatalf("agent key not installed: %t %v", added, err)
	}
	path := filepath.Join(remoteHome, ".ssh", "authorized_keys")
	got, err := os.ReadFile(path)
	if err != nil || string(got) != list[0].Public+"\n" {
		t.Fatalf("unexpected authorized_keys contents: %q %v", got, err)
	}
	if added, err := service.Install(x.ctx, list[0].Key, term, target); err != nil || added {
		t.Fatalf("duplicate key was not idempotent: %t %v", added, err)
	}
	changed := target
	changed.Address += ".wrong"
	if _, err := service.Install(x.ctx, list[0].Key, term, changed); err == nil || !strings.Contains(err.Error(), "server changed") {
		t.Fatalf("changed confirmation target was accepted: %v", err)
	}
	if err := ring.Remove(pub); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Install(x.ctx, list[0].Key, term, target); err == nil || !strings.Contains(err.Error(), "no longer available") {
		t.Fatalf("stale agent reference was accepted: %v", err)
	}
}
