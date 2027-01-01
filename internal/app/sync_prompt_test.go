package app

import (
	"context"
	"testing"

	"github.com/geekterm/geekterm/internal/sessions"
	"github.com/zalando/go-keyring"
)

// A name that a computer has learned by itself stays there, and does not win
// over what somebody has changed or deleted on another.
func TestSyncLeavesLearnedNames(t *testing.T) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a, b := newMachine(t), newMachine(t)
	on := true
	s := a.add(sessions.Session{Name: "core", Host: "one", Settings: sessions.Settings{Production: &on}})
	gone := a.add(sessions.Session{Name: "old", Host: "two"})
	a.start(dir, false)
	b.start(dir, true)
	a.sync()

	y := a.get(s.ID)
	y.Description = "changed"
	a.add(*y)
	if err := a.Sessions.Delete(ctx, []string{gone.ID}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{s.ID, gone.ID} {
		if _, err := b.Sessions.KnowPrompt(ctx, id, "cr1"); err != nil {
			t.Fatal(err)
		}
	}
	a.sync()
	b.sync()
	a.sync()
	if got := a.get(s.ID); got.Description != "changed" || got.Settings.PromptNames != nil {
		t.Errorf("a has %q and %v", got.Description, got.Settings.PromptNames)
	}
	got := b.get(s.ID)
	if got.Description != "changed" || len(got.Settings.PromptNames) != 1 || got.Settings.Production == nil || !*got.Settings.Production {
		t.Errorf("b has %q and %v", got.Description, got.Settings.PromptNames)
	}
	if _, err := a.Sessions.Get(ctx, gone.ID); err == nil {
		t.Error("the deleted session is back")
	}

	// The names belong to the equipment at that address.
	y = a.get(s.ID)
	y.Host = "three"
	a.add(*y)
	a.sync()
	b.sync()
	if got := b.get(s.ID); got.Host != "three" || got.Settings.PromptNames != nil {
		t.Errorf("b has %q and %v after another address", got.Host, got.Settings.PromptNames)
	}
}
