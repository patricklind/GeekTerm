package vault

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/geekterm/geekterm/internal/credentials"
	"github.com/zalando/go-keyring"
)

const pw = "correct horse battery"

func TestLock(t *testing.T) {
	key := NewKey()
	l, err := Lock(pw, key, "a")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := l.Open(pw, "a"); err != nil || !bytes.Equal(got, key) {
		t.Fatal(err)
	}
	if _, err := l.Open(pw+"x", "a"); !errors.Is(err, ErrPassword) {
		t.Fatal(err)
	}
	if _, err := l.Open(pw, "b"); err == nil {
		t.Fatal("opened as something else")
	}
	if _, err := Lock("short", key, "a"); !errors.Is(err, ErrShort) {
		t.Fatal(err)
	}
	for _, change := range []func(*Locked){func(l *Locked) { l.Memory = 1 << 30 }, func(l *Locked) { l.Time = 1 << 30 }, func(l *Locked) { l.Threads = 0 }, func(l *Locked) { l.Salt = nil }, func(l *Locked) { l.Sealed = nil }} {
		x := *l
		change(&x)
		if _, err := x.Open(pw, "a"); err == nil {
			t.Fatal("accepted")
		}
	}
	if _, err := (*Locked)(nil).Open(pw, "a"); err == nil {
		t.Fatal("accepted nothing")
	}
}

func TestKeeper(t *testing.T) {
	keyring.MockInit()
	ctx := context.Background()
	k := Keeper{Dir: t.TempDir(), Chain: credentials.Keychain{}}
	key, _, err := k.Make(pw)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(k.path())
	if bytes.Contains(b, key) {
		t.Fatal("the key is in the file")
	}
	if got, err := k.Key(ctx); err != nil || !bytes.Equal(got, key) {
		t.Fatal(err)
	}
	keyring.MockInit() // another computer, or a keychain that was reset
	if _, err := k.Key(ctx); !errors.Is(err, ErrNoKey) {
		t.Fatal(err)
	}
	if err := k.Recover("not the password"); !errors.Is(err, ErrPassword) {
		t.Fatal(err)
	}
	if err := k.Recover(pw); err != nil {
		t.Fatal(err)
	}
	if got, err := k.Key(ctx); err != nil || !bytes.Equal(got, key) {
		t.Fatal(err)
	}
	if made, err := k.CopyTo(filepath.Join(k.Dir, "copy.key")); err != nil || !made {
		t.Fatal(err)
	}
	if err := k.Forget(); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Key(ctx); err == nil || errors.Is(err, ErrNoKey) {
		t.Fatal(err)
	}
	keyring.MockInitWithError(errors.New("no keychain here"))
	if _, _, err := k.Make(pw); err == nil {
		t.Fatal("made without a keychain")
	}
	if _, err := os.Stat(k.path()); err == nil {
		t.Fatal("left a file")
	}
}
