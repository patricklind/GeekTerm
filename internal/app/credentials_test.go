package app

import (
	"testing"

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
