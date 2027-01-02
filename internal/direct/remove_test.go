package direct

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"slices"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/cloud"
	"github.com/google/uuid"
)

// says writes a file that names others as p likes.
func (p *pc) says(name string, vouched, removed []string) {
	p.t.Helper()
	x := &cloud.File{Device: p.Device, Name: name, At: 1, Peer: p.Me(), Vouched: vouched, Removed: removed, Records: []cloud.Record{}}
	x.Peer.Addrs = []string{}
	if err := p.f.Write(context.Background(), x); err != nil {
		p.t.Fatal(err)
	}
}

// three computers, where a has met both of the others.
func three(t *testing.T) (a, b, c *pc) {
	t.Helper()
	ctx := context.Background()
	a, b, c = start(t), start(t), start(t)
	pair(t, a, b)
	pair(t, a, c)
	all := []*pc{a, b, c}
	for _, x := range all {
		for _, y := range all {
			if x != y {
				reach(t, x, y)
			}
		}
	}
	for range 2 {
		for _, x := range all {
			x.Round(ctx, true)
		}
	}
	wait(t, func() bool { return len(names(a)) == 2 && len(names(b)) == 2 && len(names(c)) == 2 })
	return a, b, c
}

func TestLetInByTheRemoved(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a, b, c := three(t)
	if err := a.Remove(b.Device, "a"); err != nil {
		t.Fatal(err)
	}
	a.write("b is out")
	late := start(t)
	pair(t, b, late)
	late.says("late", late.Book().Paired, []string{uuid.NewString()})
	reach(t, b, late)
	b.Round(ctx, true)
	b.Round(ctx, true)
	wait(t, func() bool { return slices.Contains(names(c), late.Device) })
	a.Round(ctx, true)
	wait(t, func() bool { return !slices.Contains(names(c), b.Device) })
	if l := names(c); !slices.Equal(l, []string{a.Device}) {
		t.Fatal("still let in:", l)
	}
}

func TestManyNames(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a, b, c := three(t)
	many := []string{}
	for range cloud.MaxNamed {
		many = append(many, uuid.NewString())
	}
	b.says("b", b.Book().Paired, many)
	b.Round(ctx, true)
	wait(t, func() bool { return a.f.Heads()[b.Device].Name == "b" && c.f.Heads()[b.Device].Name == "b" })
	if err := a.Remove(b.Device, "a"); err != nil {
		t.Fatal(err)
	}
	a.write("b is out")
	a.Round(ctx, true)
	wait(t, func() bool { return !slices.Contains(names(c), b.Device) })

	// Also with a full book, what was removed here is said.
	book := Book{Removed: map[string]string{}, Mine: []string{b.Device}}
	book.Removed[b.Device] = "me"
	for _, d := range many {
		book.Removed[d] = "x"
	}
	if l := book.Gone(); len(l) != cloud.MaxNamed || !slices.Contains(l, b.Device) {
		t.Fatal(len(l))
	}
	if !book.room(nil, nil) || len(book.Removed) != 1 {
		t.Fatal("no room", len(book.Removed))
	}
}

// A file with more names than others take is not written.
func TestTooManyNames(t *testing.T) {
	t.Parallel()
	a := start(t)
	pair(t, a, start(t))
	x := &cloud.File{Device: a.Device, At: 1, Peer: a.Me(), Removed: make([]string, cloud.MaxNamed+1), Records: []cloud.Record{}}
	if a.f.Write(context.Background(), x) == nil || a.f.Heads()[a.Device] == nil {
		t.Fatal("it was written")
	}
}

func TestRemovedDuringConversation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a, b, _ := three(t)
	c, _, err := b.connect(ctx, []string{a.addr()}, protoSync, a.Device)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	var mine have
	if err := receiveNote(c, &mine); err != nil {
		t.Fatal(err)
	}
	if err := a.Remove(b.Device, "a"); err != nil {
		t.Fatal(err)
	}
	a.write("after the removal")
	_ = sendNote(c, have{a.f.ID, map[string]int64{}})
	var count int
	if err := receiveNote(c, &count); err != nil {
		t.Fatal(err)
	}
	if x, err := receive(c, cloud.MaxBlob); err == nil {
		t.Fatal("it was sent", len(x))
	}
}

func TestStrangersDoNotBlock(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a, b, _ := three(t)
	_, _ = a.Offer(ctx, a.meet)
	x := start(t)
	for range atOnce {
		raw, err := net.Dial("tcp", a.addr())
		if err != nil {
			t.Fatal(err)
		}
		defer raw.Close()
		c := tls.Client(raw, x.clientTLS(protoPair, ""))
		if c.Handshake() != nil {
			t.Fatal("no handshake")
		}
		go func() { _, _ = io.CopyN(io.Discard, c, 1); _, _ = c.Write([]byte{0}) }()
	}
	c, _, err := b.connect(ctx, []string{a.addr()}, protoSync, a.Device)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	var mine have
	if err := receiveNote(c, &mine); err != nil {
		t.Fatal("one that takes part is not answered", err)
	}
}

func TestWrongCodeAfterwards(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a, b, x := start(t), start(t), start(t)
	code, _ := a.Offer(ctx, a.meet)
	for range codeTries - 1 {
		if err := x.Pair(ctx, a.addr(), "0000-0000-0000", x.meet); err == nil {
			t.Fatal("let in")
		}
	}
	c, _, err := x.connect(ctx, []string{a.addr()}, protoPair, "")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	var salt []byte
	if err := receiveNote(c, &salt); err != nil {
		t.Fatal(err)
	}
	// The right one comes as the last that is counted, and a wrong one after it.
	if err := b.Pair(ctx, a.addr(), code, b.meet); err != nil {
		t.Fatal(err)
	}
	if err := <-a.done; err != nil {
		t.Fatal(err)
	}
	_ = send(c, make([]byte, 32))
	select {
	case err := <-a.done:
		t.Fatal("it ended twice", err)
	case <-time.After(300 * time.Millisecond):
	}
}

// One has lost the other, such as when somebody else removed it there.
func TestMeetAgain(t *testing.T) {
	t.Parallel()
	a, b := start(t), start(t)
	pair(t, a, b)
	if err := a.Change(func(x *Book) { x.Paired = nil }); err != nil {
		t.Fatal(err)
	}
	if len(names(a)) != 0 {
		t.Fatal("still known")
	}
	pair(t, a, b)
	if len(names(a)) != 1 || len(names(b)) != 1 {
		t.Fatal(names(a), names(b))
	}
	code, _ := a.Offer(context.Background(), a.meet)
	if err := b.Pair(context.Background(), a.addr(), code, b.meet); err != errAlready {
		t.Fatal(err)
	}
}

func TestLeftAloneForAWhile(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a, b := start(t), start(t)
	pair(t, a, b)
	reach(t, a, b)
	b.Close()
	for range 3 {
		a.Round(ctx, true)
	}
	a.mu.Lock()
	x := a.tried[b.Device]
	a.mu.Unlock()
	if x.fails != 3 || !x.wait() || (try{time.Now().Add(-most), 50}).wait() || (try{time.Now(), 2}).wait() {
		t.Fatal(x)
	}
}
