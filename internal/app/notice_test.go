package app

import (
	"context"
	"reflect"
	"testing"
)

type fakeIcon struct {
	away  bool
	drawn []uint
}

func (f *fakeIcon) Away() bool       { return f.away }
func (f *fakeIcon) Draw(window uint) { f.drawn = append(f.drawn, window) }

func TestNotices(t *testing.T) {
	ctx, c := context.Background(), core(t)
	f := &fakeIcon{}
	s := NewNoticeService(c, f)
	tell := func(what string, window uint, want ...uint) {
		t.Helper()
		if err := s.tell(ctx, what, window); err != nil {
			t.Fatal(err)
		}
		if len(want)+len(f.drawn) > 0 && !reflect.DeepEqual(f.drawn, want) {
			t.Fatalf("%v, not %v", f.drawn, want)
		}
	}
	tell("lost", 2) // the user looks at GeekTerm
	f.away = true
	tell("lost", 2, 2)
	tell("lost", 3, 2) // the same from another window
	tell("done", 3, 2, 3)
	if err := c.DB.SetSetting(ctx, "preferences", `{"notices":false}`); err != nil {
		t.Fatal(err)
	}
	tell("more", 3, 2, 3)
	if s.Tell(ctx, "x") == nil {
		t.Fatal("told without a window")
	}
}
