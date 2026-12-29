package app

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/geekterm/geekterm/internal/keys"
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
