package app

import (
	"context"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/credentials"
	"github.com/zalando/go-keyring"
)

// A password goes to the keychain while a profile is still being written. It
// leaves again if the profile is cancelled, and nothing else does.
func TestCancelledProfileLeavesNoPassword(t *testing.T) {
	keyring.MockInit()
	ctx := t.Context()
	there := func(ref string) bool { _, err := (credentials.Keychain{}).Resolve(ctx, ref); return err == nil }
	before, err := credentials.Keychain{}.Store("synthetic-before") // unused, but not of this dialog
	if err != nil {
		t.Fatal(err)
	}
	c, err := NewCore(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := NewCredentialService(c)
	store := func(v string) string {
		t.Helper()
		ref, err := s.StoreInKeychain(v)
		if err != nil || !there(ref) {
			t.Fatal(ref, err)
		}
		return ref
	}
	saved, err := s.Save(ctx, credentials.Profile{Name: "P", PasswordRef: store("synthetic-1")})
	if err != nil {
		t.Fatal(err)
	}
	other := store("synthetic-2") // of a dialog in another window

	// The user writes a new password for P, and cancels.
	typed := store("synthetic-3")
	s.DiscardFromKeychain(ctx, []string{typed, saved.PasswordRef, before})
	s.DiscardFromKeychain(ctx, nil)
	if there(typed) {
		t.Error("the cancelled password is still in the keychain")
	}
	for name, ref := range map[string]string{"the password of the profile": saved.PasswordRef, "one from before": before, "one of another dialog": other} {
		if !there(ref) {
			t.Error(name, "was removed")
		}
	}

	// The window of the other dialog is closed, and GeekTerm quits.
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	if there(other) {
		t.Error("a password that nothing uses is left after quitting")
	}
	if !there(saved.PasswordRef) || !there(before) {
		t.Error("quitting removed a password that was not cancelled")
	}
}

// A profile is saved just as its password is being removed. Either the password
// stays, or the profile is not saved without it.
func TestSaveWhileThePasswordIsRemoved(t *testing.T) {
	keyring.MockInit()
	ctx := t.Context()
	c, err := NewCore(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	s := NewCredentialService(c)
	ref, err := s.StoreInKeychain("synthetic")
	if err != nil {
		t.Fatal(err)
	}
	saved := make(chan error, 1)
	was, first := c.Profiles.Elsewhere, true
	c.Profiles.Elsewhere = func(ctx context.Context, r string) bool {
		if first { // the list of profiles has been read
			first = false
			go func() {
				_, err := s.Save(t.Context(), credentials.Profile{Name: "R", PasswordRef: ref})
				saved <- err
			}()
			time.Sleep(300 * time.Millisecond)
		}
		return was(ctx, r)
	}
	s.DiscardFromKeychain(ctx, []string{ref})
	err = <-saved
	_, missing := credentials.Keychain{}.Resolve(ctx, ref)
	if err == nil && missing != nil {
		t.Error("the profile was saved without its password")
	}
	if list, _ := s.List(ctx); err != nil && len(list) != 0 {
		t.Error("a save that failed left a profile", list)
	}
}

func TestEveryReferenceOfAProfileIsInUse(t *testing.T) {
	keyring.MockInit()
	ctx := t.Context()
	c, err := NewCore(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	s := NewCredentialService(c)
	var refs [4]string
	for i := range refs {
		if refs[i], err = s.StoreInKeychain("synthetic"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Save(ctx, credentials.Profile{Name: "P", UsernameRef: refs[0], PasswordRef: refs[1], OTPRef: refs[2], PassphraseRef: refs[3]}); err != nil {
		t.Fatal(err)
	}
	s.DiscardFromKeychain(ctx, refs[:])
	for i, ref := range refs {
		if _, err := (credentials.Keychain{}).Resolve(ctx, ref); err != nil {
			t.Error(i, err)
		}
	}
}

// The keychain is locked and waits for the user. What was removed before is not
// asked about again.
func TestQuittingDoesNotWaitForTheKeychain(t *testing.T) {
	keyring.MockInit()
	ctx := t.Context()
	c, err := NewCore(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := NewCredentialService(c)
	removed, _ := s.StoreInKeychain("synthetic-1")
	if _, err := s.StoreInKeychain("synthetic-2"); err != nil {
		t.Fatal(err)
	}
	s.DiscardFromKeychain(ctx, []string{removed})
	free, again := make(chan bool), make(chan bool, 1)
	defer close(free)
	// It is asked right before the keychain is, and stands in for it.
	c.Profiles.Elsewhere = func(_ context.Context, ref string) bool {
		if ref == removed {
			again <- true
			return true
		}
		<-free
		return true
	}
	closed := make(chan error, 1)
	go func() { closed <- c.Close() }()
	select {
	case err := <-closed:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(15 * time.Second):
		t.Error("quitting waits for the keychain")
	}
	select {
	case <-again:
		t.Error("a password that is already removed was looked at again")
	default:
	}
}
