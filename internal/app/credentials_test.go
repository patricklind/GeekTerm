package app

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/credentials"
	"github.com/geekterm/geekterm/internal/sessions"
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
	c.Profiles.Erase = func(ref string) error {
		if ref == removed {
			again <- true
			return nil
		}
		<-free
		return nil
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
		t.Error("a password that is already removed was removed again")
	default:
	}
}

// The keychain does not answer. That must not hold up other profiles, and a
// password on its way out cannot be used again.
func TestStuckKeychain(t *testing.T) {
	keyring.MockInit()
	ctx := t.Context()
	c, err := NewCore(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := NewCredentialService(c)
	store := func() string {
		ref, err := s.StoreInKeychain("synthetic")
		if err != nil {
			t.Fatal(err)
		}
		return ref
	}
	// soon fails the test if f waits.
	soon := func(what string, limit time.Duration, f func()) {
		t.Helper()
		done := make(chan bool)
		go func() { f(); close(done) }()
		select {
		case <-done:
		case <-time.After(limit):
			t.Fatal(what, "waits for the keychain")
		}
	}
	cancelled, replaced := store(), store()
	p, err := s.Save(ctx, credentials.Profile{Name: "P", PasswordRef: replaced})
	if err != nil {
		t.Fatal(err)
	}
	erase, free, asked := c.Profiles.Erase, make(chan error), make(chan string, 8)
	ended := make(chan bool, 8)
	c.Profiles.Erase = func(ref string) error {
		defer func() { ended <- true }()
		asked <- ref
		if err := <-free; err != nil {
			return err
		}
		return erase(ref)
	}
	go s.DiscardFromKeychain(ctx, []string{cancelled})
	<-asked
	soon("saving a profile", 2*time.Second, func() {
		if _, err := s.Save(ctx, credentials.Profile{Name: "X"}); err != nil {
			t.Error(err)
		}
	})
	soon("the synchronisation", 2*time.Second, func() { c.arrived(ctx, written{changed: []string{"credentials"}, forget: []string{"", "op://a/b/c"}}) })
	soon("a save with the password that is being removed", 2*time.Second, func() {
		if _, err := s.Save(ctx, credentials.Profile{Name: "Y", PasswordRef: cancelled}); err == nil {
			t.Error("a profile was saved with a password that is being removed")
		}
	})
	// The keychain refuses in the end. The password is still there then, and
	// can be used.
	free <- errors.New("locked")
	var y *credentials.Profile
	for range 100 {
		if y, err = s.Save(ctx, credentials.Profile{Name: "Y", PasswordRef: cancelled}); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatal("a password that was not removed cannot be used:", err)
	}
	if v, err := (credentials.Keychain{}).Resolve(ctx, y.PasswordRef); err != nil || v.Reveal() != "synthetic" {
		t.Error(err)
	}

	// The last pass of the synchronisation brings P without its password, and
	// has a limit of its own. Quitting comes right after it.
	if _, err := c.DB.ExecContext(ctx, "DELETE FROM credential_profiles WHERE id=?", p.ID); err != nil {
		t.Fatal(err)
	}
	soon("the last pass and quitting", 9*time.Second, func() {
		short, stop := context.WithTimeout(ctx, time.Second)
		defer stop()
		c.arrived(short, written{changed: []string{"credentials"}, forget: []string{replaced}})
		if err := c.Close(); err != nil {
			t.Error(err)
		}
	})
	if got := <-asked; got != replaced {
		t.Error(got)
	}
	close(free)
	for range 2 { // the next test has a keychain of its own
		<-ended
	}
}

// Quitting gives removals that are under way the time to end.
func TestQuittingWaitsForRemovals(t *testing.T) {
	keyring.MockInit()
	ctx := t.Context()
	c, err := NewCore(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := NewCredentialService(c)
	var refs []string
	for range 3 {
		ref, err := s.StoreInKeychain("synthetic")
		if err != nil {
			t.Fatal(err)
		}
		refs = append(refs, ref)
	}
	p, err := s.Save(ctx, credentials.Profile{Name: "P", PasswordRef: refs[2]})
	if err != nil {
		t.Fatal(err)
	}
	erase, begun := c.Profiles.Erase, make(chan bool, 3)
	var one sync.Mutex // the keychain of the tests cannot take two at once
	c.Profiles.Erase = func(ref string) error {
		begun <- true
		time.Sleep(300 * time.Millisecond)
		one.Lock()
		defer one.Unlock()
		return erase(ref)
	}
	go s.DiscardFromKeychain(ctx, refs[:2])
	go func() {
		p.PasswordRef = ""
		s.Save(ctx, *p) // the one before is not used any more
	}()
	<-begun
	<-begun
	if err := c.Close(); err != nil {
		t.Error(err)
	}
	for i, ref := range refs {
		if _, err := (credentials.Keychain{}).Resolve(ctx, ref); !errors.Is(err, keyring.ErrNotFound) {
			t.Error("password", i, "is still in the keychain:", err)
		}
	}
}

// Everything that uses a profile is named, and until it is gone the profile stays.
func TestProfileUses(t *testing.T) {
	keyring.MockInit()
	ctx := context.Background()
	c := must(NewCore(ctx, t.TempDir()))
	defer c.Close()
	s := NewCredentialService(c)
	p := must(s.Save(ctx, credentials.Profile{Name: "P"}))
	if x := must(s.Uses(ctx, p.ID)); x.Count != 0 || x.Items == nil {
		t.Fatal(x)
	}
	must(0, NewSystemService(c).put(ctx, inventoriesKey, []Inventory{{ID: "i", Name: "NetBox", CredentialID: p.ID}}))
	if err := s.Delete(ctx, p.ID); err == nil || err.Error() != "the profile is used by the server NetBox" {
		t.Fatal(err)
	}
	must(NewSessionService(c).SaveFolder(ctx, sessions.Folder{Name: "Site", Settings: sessions.Settings{CredentialID: &p.ID}}))
	for i := range 12 {
		must(NewSessionService(c).Save(ctx, sessions.Session{Name: fmt.Sprintf("s%02d", i), Protocol: "ssh", Host: "h", Settings: sessions.Settings{LoginSteps: []sessions.LoginStep{{Wait: "x", Send: "password", CredentialID: p.ID}}}}))
	}
	x := must(s.Uses(ctx, p.ID))
	if x.Count != 14 || len(x.Items) != 10 || x.Items[0] != (credentials.Use{Kind: "source", Name: "NetBox"}) || x.Items[1] != (credentials.Use{Kind: "folder", Name: "Site"}) || x.Items[2] != (credentials.Use{Kind: "session", Name: "s00"}) {
		t.Fatal(x)
	}
	must(0, NewSystemService(c).put(ctx, inventoriesKey, []Inventory{}))
	if err := s.Delete(ctx, p.ID); err == nil || err.Error() != "the profile is used by 13 sessions or folders" {
		t.Fatal(err)
	}
}
