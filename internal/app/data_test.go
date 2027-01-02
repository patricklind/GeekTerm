package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/geekterm/geekterm/internal/sessions"
	"github.com/zalando/go-keyring"
)

// boot starts like the program does, and gives the core when it is open.
func boot(t *testing.T, home string) (*SetupService, **Core) {
	t.Helper()
	var c *Core
	s, err := NewSetupService(Home{Dir: home}, func(dir string) (string, error) {
		x := &Core{}
		if err := x.Load(context.Background(), dir); err != nil {
			return "", err
		}
		c = x
		return "", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Begin(context.Background()); err != nil {
		t.Fatal(err)
	}
	return s, &c
}

func TestFirstStart(t *testing.T) {
	keyring.MockInit()
	ctx, home, other := context.Background(), filepath.Join(t.TempDir(), "GeekTerm"), t.TempDir()
	s, c := boot(t, home)
	if *c != nil || s.State().Need != needPlace {
		t.Fatal(s.State())
	}
	if _, err := s.Use(ctx, "relative"); err == nil {
		t.Fatal("accepted")
	}
	if r, err := s.Use(ctx, other); err != nil || r.Need != "" || (*c).Dir != other {
		t.Fatal(r, err)
	}
	d := NewDataService(*c, Home{Dir: home})
	if on := must(d.Welcome(ctx)); !on {
		t.Fatal("no welcome")
	}
	must(0, d.WelcomeSeen(ctx))
	if on := must(d.Welcome(ctx)); on {
		t.Fatal("welcome again")
	}
	x := must(NewSessionService(*c).Save(ctx, sessions.Session{Protocol: "ssh", Host: "MARKER.example"}))
	(*c).Close()
	if hasData(home) {
		t.Fatal("data in the standard folder")
	}

	// The next start finds it by itself, and says so when it is not there.
	os.Rename(other, other+"-away")
	s, c = boot(t, home)
	if s.State().Need != needDrive || *c != nil {
		t.Fatal(s.State())
	}
	if _, err := s.Again(ctx); err == nil {
		t.Fatal("not there")
	}
	os.Rename(other+"-away", other)
	if r, err := s.Again(ctx); err != nil || r.Need != "" {
		t.Fatal(r, err)
	}

	// Encrypted, and then the keychain is gone.
	const pw = "a long test password"
	d = NewDataService(*c, Home{Dir: home})
	os.WriteFile(filepath.Join(other, dbName+".pre-v1-20260101-000000.bak"), []byte("MARKER.example"), 0o600)
	if d.Encrypt(ctx, "short") == nil || must(d.State()).Encrypted {
		t.Fatal("too short")
	}
	must(0, d.Encrypt(ctx, pw))
	if !must(d.State()).Encrypted || d.Encrypt(ctx, pw) == nil {
		t.Fatal("not once")
	}
	if _, err := (*c).Sessions.Get(ctx, x.ID); err != nil {
		t.Fatal(err)
	}
	if d.Password(ctx, "wrong password", "another long one") == nil {
		t.Fatal("wrong password")
	}
	must(0, d.Password(ctx, pw, "another long one"))
	(*c).Close()
	list, _ := filepath.Glob(filepath.Join(other, "*"))
	for _, f := range list {
		if b, _ := os.ReadFile(f); bytes.Contains(b, []byte("MARKER")) {
			t.Fatal("readable in", f)
		}
	}
	s, c = boot(t, home)
	if *c == nil {
		t.Fatal("the keychain has the key")
	}
	(*c).Close()
	keyring.MockInit()
	s, c = boot(t, home)
	if s.State().Need != needKey || *c != nil {
		t.Fatal(s.State())
	}
	if _, err := s.Unlock(ctx, pw); err == nil {
		t.Fatal("the old password")
	}
	if r, err := s.Unlock(ctx, "another long one"); err != nil || r.Need != "" {
		t.Fatal(r, err)
	}
	if _, err := (*c).Sessions.Get(ctx, x.ID); err != nil {
		t.Fatal(err)
	}

	// Moved back to the standard folder at the next start, with everything.
	d = NewDataService(*c, Home{Dir: home})
	os.MkdirAll(filepath.Join(other, "logs", "a"), 0o700)
	os.WriteFile(filepath.Join(other, "logs", "a", "x.log"), []byte("log"), 0o600)
	os.WriteFile(filepath.Join(other, "mine.txt"), []byte("not GeekTerm's"), 0o600)
	if d.Move(ctx, filepath.Join(other, "in")) == nil {
		t.Fatal("into itself")
	}
	must(0, d.Move(ctx, ""))
	(*c).Close()
	_, c = boot(t, home)
	if (*c).Dir != home {
		t.Fatal((*c).Dir, must(NewDataService(*c, Home{Dir: home}).State()))
	}
	if _, err := (*c).Sessions.Get(ctx, x.ID); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(home, "logs", "a", "x.log")); string(b) != "log" {
		t.Fatal("no logs")
	}
	d = NewDataService(*c, Home{Dir: home})
	if must(d.State()).Old != other || !hasData(other) {
		t.Fatal(must(d.State()))
	}
	must(0, d.DeleteOld(ctx))
	if l, _ := os.ReadDir(other); len(l) != 1 || l[0].Name() != "mine.txt" {
		t.Fatal("left or deleted too much", l)
	}

	// Decrypted again.
	if d.Decrypt(ctx, "wrong password") == nil {
		t.Fatal("wrong password")
	}
	must(0, d.Decrypt(ctx, "another long one"))
	(*c).Close()
	_, c = boot(t, home)
	if _, err := (*c).Sessions.Get(ctx, x.ID); err != nil {
		t.Fatal(err)
	}
	(*c).Close()
}

func TestMoveFails(t *testing.T) {
	keyring.MockInit()
	ctx, home, to := context.Background(), t.TempDir(), filepath.Join(t.TempDir(), "new")
	c := must(NewCore(ctx, home))
	d := NewDataService(c, Home{Dir: home})
	must(0, d.Move(ctx, to))
	if must(d.State()).Next != to {
		t.Fatal(must(d.State()))
	}
	os.WriteFile(filepath.Join(home, "known_hosts"), []byte("x"), 0o600)
	c.Close()
	os.MkdirAll(to, 0o700)
	os.WriteFile(filepath.Join(to, "known_hosts"), []byte("someone else's"), 0o600) // since then
	_, p := boot(t, home)
	st := must(NewDataService(*p, Home{Dir: home}).State())
	if st.Dir != home || st.Failed == "" || st.Next != "" {
		t.Fatal(st)
	}
	if l, _ := os.ReadDir(to); len(l) != 1 {
		t.Fatal("left something", l)
	}
	(*p).Close()
}

// An encrypted database without its key file is not taken for an empty one.
func TestKeyFileMissing(t *testing.T) {
	keyring.MockInit()
	ctx, home := context.Background(), t.TempDir()
	c := must(NewCore(ctx, home))
	must(0, NewDataService(c, Home{Dir: home}).Encrypt(ctx, "a long test password"))
	c.Close()
	before := must(os.ReadFile(filepath.Join(home, dbName)))
	os.Remove(filepath.Join(home, "geekterm.key"))
	if _, err := NewCore(ctx, home); err == nil || !strings.Contains(err.Error(), "geekterm.key") {
		t.Fatal(err)
	}
	if !bytes.Equal(before, must(os.ReadFile(filepath.Join(home, dbName)))) {
		t.Fatal("changed")
	}
}

// The key of an older backup is never replaced, and without room for the key
// nothing is written.
func TestBackupKeepsOtherKeys(t *testing.T) {
	keyring.MockInit()
	ctx, to := context.Background(), t.TempDir()
	c := must(NewCore(ctx, t.TempDir()))
	defer c.Close()
	must(0, NewDataService(c, Home{Dir: c.Dir}).Encrypt(ctx, "a long test password"))
	at := func(n string) string { return filepath.Join(to, n) }
	read := func(n string) string { b, _ := os.ReadFile(at(n)); return string(b) }
	mine := string(must(os.ReadFile(filepath.Join(c.Dir, "geekterm.key"))))

	must(0, c.backup(ctx, at("new.db")))
	if read("new.key") != mine || read("new.db") == "" {
		t.Fatal("no backup, or no key")
	}
	must(0, c.backup(ctx, at("new.db"))) // the same key is no other key

	must(0, os.WriteFile(at("old.key"), []byte("the only key"), 0o600))
	must(0, os.WriteFile(at("old.db"), []byte("the older backup"), 0o600))
	for _, n := range []string{"old.db", "old.bak", "old"} {
		if err := c.backup(ctx, at(n)); err == nil || !strings.Contains(err.Error(), at("old.key")) {
			t.Error(n, err)
		}
	}
	if read("old.key") != "the only key" || read("old.db") != "the older backup" {
		t.Error("the older backup or its key was replaced")
	}
	// Its key would take the place of the backup itself.
	for _, n := range []string{"x.key", "x.KEY"} {
		if c.backup(ctx, at(n)) == nil {
			t.Error(n)
		}
	}
	if l, _ := os.ReadDir(to); len(l) != 4 {
		t.Error("left something", l)
	}
	// When the backup cannot take its place, nothing is left, and a key that was
	// there stays.
	must(0, os.MkdirAll(at("dir.db/full"), 0o700))
	must(0, os.MkdirAll(at("new.x/full"), 0o700))
	for _, n := range []string{"dir.db", "new.x"} {
		if c.backup(ctx, at(n)) == nil {
			t.Error(n, "was replaced")
		}
		if _, err := os.Stat(at(n + ".partial")); err == nil {
			t.Error("a partial copy is left", n)
		}
	}
	if _, err := os.Stat(at("dir.key")); err == nil || read("new.key") != mine {
		t.Error("a key is left, or one that was there is gone")
	}
	// A link that goes nowhere is no key, and the key in use is no copy: a new
	// password or decrypting would change it.
	if err := os.Symlink(at("gone"), at("link.key")); err == nil {
		if c.backup(ctx, at("link.db")) == nil || read("link.db") != "" {
			t.Error("a backup without its key")
		}
	}
	if c.backup(ctx, filepath.Join(c.Dir, "geekterm.bak")) == nil {
		t.Error("the key in use was taken for the key of the backup")
	}
}

func TestOldDataGoesButNotTheLogFolderInUse(t *testing.T) {
	keyring.MockInit()
	ctx, root := t.Context(), t.TempDir()
	home, next := filepath.Join(root, "std"), filepath.Join(root, "new")
	c, err := NewCore(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	before := filepath.Join(home, "logs", "before.log")
	if err := errors.Join(os.MkdirAll(filepath.Dir(before), 0o700), os.WriteFile(before, []byte("one\n"), 0o600)); err != nil {
		t.Fatal(err)
	}
	// Chosen by hand, though it is the usual one, so it does not move along.
	logs, _ := json.Marshal(filepath.Join(home, "logs"))
	if err := NewSystemService(c).ChangePreferences(ctx, map[string]json.RawMessage{"logDir": logs}); err != nil {
		t.Fatal(err)
	}
	h := Home{Dir: home}
	if err := NewDataService(c, h).Move(ctx, next); err != nil {
		t.Fatal(err)
	}
	c.Close()
	dir, _, err := h.Find()
	if err != nil || dir != next {
		t.Fatal(dir, err)
	}
	if c, err = NewCore(ctx, dir); err != nil {
		t.Fatal(err)
	}
	after := filepath.Join(c.Engine.LogDir(), "after.log")
	if err := errors.Join(os.WriteFile(after, []byte("x"), 0o600), os.WriteFile(before, []byte("one\ntwo\n"), 0o600)); err != nil {
		t.Fatal(err)
	}
	if err := NewDataService(c, h).DeleteOld(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(after); err != nil {
		t.Error("a log written after the move is gone:", err)
	}
	if hasData(home) {
		t.Error("the old data is still there")
	}
	// And back again, where the logs are already, one of them longer now.
	if err := NewDataService(c, h).Move(ctx, home); err != nil {
		t.Fatal(err)
	}
	c.Close()
	if dir, _, err := h.Find(); err != nil || dir != home {
		l, _ := readLocation(home)
		t.Error(dir, err, l.Failed)
	}
	if b, _ := os.ReadFile(before); string(b) != "one\ntwo\n" {
		t.Errorf("the log is now %q", b)
	}
	other := filepath.Join(next, "other.log")
	if err := errors.Join(os.WriteFile(other, []byte("another\n"), 0o600), copyTree(before, other, new([]string))); err == nil {
		t.Error("a log with other text was taken for the same")
	}
}
