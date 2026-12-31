package app

import (
	"context"
	"slices"
	"strings"
	"testing"
)

type fakeDesk struct {
	next  uint
	given map[uint]string
	title map[uint]string
}

func (f *fakeDesk) New(uint, *Spot) uint                                        { f.next++; return f.next }
func (f *fakeDesk) Give(to uint, parcel string) error                           { f.given[to] = parcel; return nil }
func (f *fakeDesk) Rename(id uint, name string)                                 { f.title[id] = name }
func (f *fakeDesk) Under(uint, float64, float64, float64, float64) (uint, Spot) { return 0, Spot{} }

func TestTerminalsGoToOtherWindows(t *testing.T) {
	ctx, c := context.Background(), core(t)
	w, d := NewWorkspace(ctx, c), &fakeDesk{next: 2, given: map[uint]string{}, title: map[uint]string{}}
	w.Desk = d
	w.open(ctx, 1)
	w.name(1, "core\x1b]0;x\a\u202e switch\n"+strings.Repeat("é", 200))
	w.name(2, "two")
	if got := w.others(1); !slices.Equal(got, []Place{{2, "two"}}) {
		t.Errorf("%+v", got)
	}
	if n := d.title[1]; !strings.HasPrefix(n, "core]0;x switch é") || len([]rune(n)) != 100 {
		t.Errorf("%q", n)
	}
	if err := w.give(1, 2, nil, `{"a":1}`); err != nil || d.given[2] != `{"a":1}` {
		t.Error(err, d.given)
	}
	// Not to itself, to one that is gone, or something that is no parcel.
	if w.give(1, 1, nil, `{}`) == nil || w.give(1, 9, nil, `{}`) == nil || w.give(1, 0, nil, `{`) == nil {
		t.Error("it was given away")
	}
	if err := w.give(1, 0, nil, `{"b":2}`); err != nil {
		t.Fatal(err)
	}
	// Only the new window gets it, once, and the layout of no other window.
	if o := w.open(ctx, 1); o.Parcel != "" {
		t.Errorf("%+v", o)
	}
	if o := w.open(ctx, 3); o.Parcel != `{"b":2}` || o.Layout != "" {
		t.Errorf("%+v", o)
	}
	if o := w.open(ctx, 3); o.Parcel != "" {
		t.Errorf("%+v", o)
	}
	w.Closed(ctx, 2, false)
	if w.give(1, 2, nil, `{}`) == nil || len(w.others(1)) != 0 {
		t.Error("a closed window is still there")
	}
}

func TestNewWindow(t *testing.T) {
	c := core(t)
	w, d := NewWorkspace(t.Context(), c), &fakeDesk{next: 2, given: map[uint]string{}, title: map[uint]string{}}
	w.Desk = d
	w.open(t.Context(), 1)
	if err := w.fresh(1); err != nil || d.next != 3 {
		t.Error(err, d.next)
	}
	if o := w.open(t.Context(), 3); o.Parcel != "" || o.Layout != "" {
		t.Errorf("%+v", o)
	}
}
