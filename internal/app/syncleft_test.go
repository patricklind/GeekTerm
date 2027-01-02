package app

import (
	"context"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/sessions"
	"github.com/zalando/go-keyring"
)

func inStep(n int, all ...*machine) {
	for range n {
		for _, x := range all {
			_ = x.syn.Now(context.Background())
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func reachAll(all ...*machine) {
	for _, x := range all {
		for _, y := range all {
			if d := y.Sync.node().Device; x != y && x.Sync.node().Others()[d] != nil {
				_ = x.syn.Reach(context.Background(), d, y.at())
			}
		}
	}
}

// x-a, a-b and b-c have met. b is turned off and comes back through c. The
// others know c only through the former b, and must not lose it.
func TestDirectOffAndOnInTheMiddle(t *testing.T) {
	keyring.MockInit()
	x, a, b, c := newNear(t), newNear(t), newNear(t), newNear(t)
	a.add(sessions.Session{Name: "s", Host: "s.example"})
	meet(t, a, x)
	meet(t, a, b)
	meet(t, b, c)
	all := []*machine{x, a, b, c}
	inStep(3, all...)
	reachAll(all...)
	inStep(3, all...)
	if err := b.syn.Stop(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	meet(t, c, b)
	inStep(3, all...)
	reachAll(all...)
	inStep(4, all...)
	s := b.add(sessions.Session{Name: "new on b", Host: "b.example"})
	u := a.add(sessions.Session{Name: "new on a", Host: "a.example"})
	inStep(5, all...)
	for i, m := range all {
		if n := len(m.syn.State().Computers); n != 3 || m.get(s.ID) == nil || m.get(u.ID) == nil {
			t.Errorf("%c: %d computers, has b's %v, has a's %v", "xabc"[i], n, m.get(s.ID) != nil, m.get(u.ID) != nil)
		}
	}
}

// b is turned off while a cannot be reached, and on again later. a must not go
// on showing the former b.
func TestDirectOffWhileTheOtherIsAway(t *testing.T) {
	keyring.MockInit()
	ctx := context.Background()
	a, b := newNear(t), newNear(t)
	a.add(sessions.Session{Name: "s", Host: "s.example"})
	meet(t, a, b)
	inStep(2, a, b)
	a.Sync.near.meeting.Add(1)
	f := a.Sync.folder
	a.Sync.node().Use(nil)
	if err := b.syn.Stop(ctx, false); err != nil {
		t.Fatal(err)
	}
	a.Sync.node().Use(f)
	a.Sync.near.meeting.Add(-1)
	meet(t, a, b)
	inStep(3, a, b)
	if l := a.syn.State().Computers; len(l) != 1 {
		t.Errorf("%+v", l)
	}
}
