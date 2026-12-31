package app

import (
	"context"
	"testing"
	"time"

	"github.com/zalando/go-keyring"
)

// Commands and notes that are deleted stay deleted, also when they came from a
// computer that has just joined.

func rounds(n int, ms ...*machine) {
	for range n {
		for _, m := range ms {
			m.sync()
		}
	}
}

func (m *machine) wrongBy(d time.Duration) {
	m.Sync.one.Lock()
	m.Sync.now = func() time.Time { return time.Now().Add(d) }
	m.Sync.one.Unlock()
}

func allHave(t *testing.T, want string, ms ...*machine) {
	t.Helper()
	for i, m := range ms {
		if got := names(m); got != want {
			t.Errorf("computer %d has %q, not %q", i, got, want)
		}
	}
}

// The clock of b was a year ahead while it joined.
func aheadAtTheJoin(t *testing.T) (a, b *machine) {
	keyring.MockInit()
	dir := t.TempDir()
	a, b = newMachine(t), newMachine(t)
	cmds(a, "a")
	a.start(dir, false)
	cmds(b, "b")
	b.wrongBy(365 * 24 * time.Hour)
	b.start(dir, true)
	b.wrongBy(0)
	rounds(2, a, b)
	allHave(t, "a,b,", a, b)
	return
}

func TestSyncDeletedByAnotherAfterAJoinAhead(t *testing.T) {
	a, b := aheadAtTheJoin(t)
	cmds(a, "a")
	rounds(3, a, b)
	allHave(t, "a,", a, b)
}

func TestSyncDeletedByItselfAfterAJoinAhead(t *testing.T) {
	a, b := aheadAtTheJoin(t)
	cmds(b, "a")
	rounds(3, b, a)
	cmds(a, "a", "new")
	rounds(3, a, b)
	allHave(t, "a,new,", a, b)
}

func TestSyncDeletedWhereTheClockIsSlow(t *testing.T) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a, b := newMachine(t), newMachine(t)
	a.wrongBy(-2 * time.Hour)
	cmds(a, "a")
	a.start(dir, false)
	cmds(b, "b")
	must(0, b.sys.SaveScratchpad(ctx, "notes of b"))
	b.start(dir, true)
	rounds(2, a, b)
	cmds(a, "a")
	must(0, a.sys.SaveScratchpad(ctx, "corrected"))
	rounds(3, a, b)
	allHave(t, "a,", a, b)
	if p := must(b.sys.Scratchpad(ctx)); p != "corrected" {
		t.Errorf("%q", p)
	}
}

// All clocks are right. c deletes it while the synchronisation is off there.
func TestSyncDeletedWhileOff(t *testing.T) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a, b, c := newMachine(t), newMachine(t), newMachine(t)
	cmds(a, "a")
	a.start(dir, false)
	c.start(dir, true)
	cmds(b, "b")
	time.Sleep(3 * time.Millisecond)
	b.start(dir, true)
	rounds(2, a, b, c)
	allHave(t, "a,b,", a, b, c)
	must(0, c.syn.Stop(ctx, false))
	cmds(c, "a")
	time.Sleep(3 * time.Millisecond)
	c.start(dir, true)
	rounds(3, a, b, c)
	allHave(t, "a,", a, b, c)
}
