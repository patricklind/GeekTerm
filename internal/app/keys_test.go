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

	"github.com/geekterm/geekterm/internal/connection"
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
	if _, err := s.Install(context.Background(), made.ID, "none", "", KeyTarget{}); err == nil || !strings.Contains(err.Error(), "not connected") {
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
	c.Memory.Put("x", "y", c.Memory.Generation())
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
	already, err := keys.Generate("ed25519")
	if err != nil {
		t.Fatal(err)
	}
	alreadyPub, err := ssh.NewPublicKey(already.Public())
	if err != nil {
		t.Fatal(err)
	}
	if err := ring.Add(agent.AddedKey{PrivateKey: already, Comment: "already present"}); err != nil {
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
	if err := os.MkdirAll(filepath.Join(remoteHome, ".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}
	alreadyLine := string(ssh.MarshalAuthorizedKey(alreadyPub))
	if err := os.WriteFile(filepath.Join(remoteHome, ".ssh", "authorized_keys"), []byte(alreadyLine), 0o600); err != nil {
		t.Fatal(err)
	}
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
	siblingID := x.session("sibling", sessions.ProtocolSSH, srv.Host, srv.Port, nil)
	term := x.open(id).term
	service := NewKeyService(x.c)
	target, err := service.Target(term)
	if err != nil || target.User != "lab" || target.Address != srv.Addr {
		t.Fatalf("unexpected connected target: %+v %v", target, err)
	}
	list, err := service.InAgent(x.ctx, "system")
	if err != nil || len(list) != 2 {
		t.Fatalf("agent key not listed: %+v %v", list, err)
	}
	var fresh, present connection.AgentKey
	for _, candidate := range list {
		if candidate.Fingerprint == ssh.FingerprintSHA256(pub) {
			fresh = candidate
		}
		if candidate.Fingerprint == ssh.FingerprintSHA256(alreadyPub) {
			present = candidate
		}
	}
	if fresh.Key == "" || present.Key == "" {
		t.Fatalf("agent keys are missing: %+v", list)
	}
	if _, err := service.Install(x.ctx, fresh.Key, term, "wrong-session", target); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("session mismatch was accepted: %v", err)
	}
	beforeMismatch, err := os.ReadFile(filepath.Join(remoteHome, ".ssh", "authorized_keys"))
	if err != nil || string(beforeMismatch) != alreadyLine {
		t.Fatalf("mismatched session changed authorized_keys: %q %v", beforeMismatch, err)
	}
	added, err := service.Install(x.ctx, fresh.Key, term, id, target)
	if err != nil || !added.Added || !added.SessionSaved {
		t.Fatalf("agent key not installed: %+v %v", added, err)
	}
	saved, err := x.c.Sessions.Get(x.ctx, id)
	if err != nil || saved.Settings.Key == nil || *saved.Settings.Key != fresh.Key {
		t.Fatalf("agent reference was not stored on the active session: %+v %v", saved, err)
	}
	sibling, err := x.c.Sessions.Get(x.ctx, siblingID)
	if err != nil || sibling.Settings.Key != nil {
		t.Fatalf("another session was modified: %+v %v", sibling, err)
	}
	path := filepath.Join(remoteHome, ".ssh", "authorized_keys")
	got, err := os.ReadFile(path)
	if err != nil || string(got) != alreadyLine+fresh.Public+"\n" {
		t.Fatalf("unexpected authorized_keys contents: %q %v", got, err)
	}
	if added, err := service.Install(x.ctx, present.Key, term, id, target); err != nil || added.Added || !added.SessionSaved {
		t.Fatalf("existing key was not saved on the session: %+v %v", added, err)
	}
	saved, err = x.c.Sessions.Get(x.ctx, id)
	if err != nil || saved.Settings.Key == nil || *saved.Settings.Key != present.Key {
		t.Fatalf("existing agent key was not selected: %+v %v", saved, err)
	}
	if added, err := service.Install(x.ctx, fresh.Key, term, id, target); err != nil || added.Added || !added.SessionSaved {
		t.Fatalf("duplicate key was not idempotent: %+v %v", added, err)
	}
	privatePath := filepath.Join(dir, "chosen-key")
	if err := keys.Save(privatePath, key, "local key", nil); err != nil {
		t.Fatal(err)
	}
	fileInfo, err := keys.Look(privatePath)
	if err != nil {
		t.Fatal(err)
	}
	fileInfo = service.add(fileInfo)
	if _, err := service.Install(x.ctx, fileInfo.ID, term, id, target); err != nil {
		t.Fatal(err)
	}
	saved, err = x.c.Sessions.Get(x.ctx, id)
	if err != nil || saved.Settings.Key == nil || *saved.Settings.Key != privatePath {
		t.Fatalf("file key stored as a temporary id instead of its path: %+v %v", saved, err)
	}
	changed := target
	changed.Address += ".wrong"
	if _, err := service.Install(x.ctx, fresh.Key, term, id, changed); err == nil || !strings.Contains(err.Error(), "server changed") {
		t.Fatalf("changed confirmation target was accepted: %v", err)
	}
	beforeQuick, err := x.c.Sessions.All(x.ctx)
	if err != nil {
		t.Fatal(err)
	}
	quickTerm := x.openQuick(srv.Host, srv.Port, "lab").term
	quickTarget, err := service.Target(quickTerm)
	if err != nil {
		t.Fatal(err)
	}
	quickResult, err := service.Install(x.ctx, fresh.Key, quickTerm, "", quickTarget)
	if err != nil || quickResult.Added || quickResult.SessionSaved || quickResult.SaveError != "" {
		t.Fatalf("Quick Connect changed session state: %+v %v", quickResult, err)
	}
	afterQuick, err := x.c.Sessions.All(x.ctx)
	if err != nil || len(afterQuick) != len(beforeQuick) {
		t.Fatalf("Quick Connect created a saved session: before=%d after=%d err=%v", len(beforeQuick), len(afterQuick), err)
	}
	movedID := x.session("edited while connected", sessions.ProtocolSSH, srv.Host, srv.Port, nil)
	movedTerm := x.open(movedID).term
	movedTarget, err := service.Target(movedTerm)
	if err != nil {
		t.Fatal(err)
	}
	original, err := x.c.Sessions.Get(x.ctx, movedID)
	if err != nil {
		t.Fatal(err)
	}
	other, port := "somebody else", srv.Port+1
	for name, edit := range map[string]func(*sessions.Session){
		"host": func(s *sessions.Session) { s.Host = "other.example" },
		"port": func(s *sessions.Session) { s.Settings.Port = &port },
		"user": func(s *sessions.Session) { s.Settings.Username = &other },
	} {
		edited := *original
		edit(&edited)
		if err := x.c.Sessions.Save(x.ctx, &edited); err != nil {
			t.Fatal(err)
		}
		moved, err := service.Install(x.ctx, present.Key, movedTerm, movedID, movedTarget)
		if err != nil || moved.SessionSaved || !strings.Contains(moved.SaveError, "another server or user") {
			t.Fatalf("%s: a key was chosen for another login: %+v %v", name, moved, err)
		}
		if now, err := x.c.Sessions.Get(x.ctx, movedID); err != nil || now.Settings.Key != nil {
			t.Fatalf("%s: the key was stored: %+v %v", name, now, err)
		}
	}
	renamed := *original
	renamed.Name = "renamed while connected"
	if err := x.c.Sessions.Save(x.ctx, &renamed); err != nil {
		t.Fatal(err)
	}
	if kept, err := service.Install(x.ctx, present.Key, movedTerm, movedID, movedTarget); err != nil || !kept.SessionSaved {
		t.Fatalf("a new name prevented saving the key: %+v %v", kept, err)
	}
	missingID := x.session("removed while connected", sessions.ProtocolSSH, srv.Host, srv.Port, nil)
	missingTerm := x.open(missingID).term
	missingTarget, err := service.Target(missingTerm)
	if err != nil {
		t.Fatal(err)
	}
	if err := x.c.Sessions.Delete(x.ctx, []string{missingID}); err != nil {
		t.Fatal(err)
	}
	partial, err := service.Install(x.ctx, present.Key, missingTerm, missingID, missingTarget)
	if err != nil || partial.SaveError == "" || partial.SessionSaved {
		t.Fatalf("partial success was not reported: %+v %v", partial, err)
	}
	if err := ring.Remove(pub); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Install(x.ctx, fresh.Key, term, id, target); err == nil || !strings.Contains(err.Error(), "no longer available") {
		t.Fatalf("stale agent reference was accepted: %v", err)
	}
}
