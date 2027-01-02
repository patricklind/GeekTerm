package direct

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"testing"

	"github.com/geekterm/geekterm/internal/cloud"
)

// past puts the file of another computer into the folder of p, and lets it in.
func (p *pc) past(t *testing.T, left bool) {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	x := &cloud.File{Device: cloud.Device(pub), Name: "past", App: "test", At: 1, Left: left,
		Peer: &cloud.Peer{Key: pub, Port: 1, Addrs: []string{}}, Records: []cloud.Record{}}
	if err := cloud.Direct(p.f.Dir, p.f.ID, p.f.Key, key).Write(context.Background(), x); err != nil {
		t.Fatal(err)
	}
	if err := p.Change(func(b *Book) { b.Paired = append(b.Paired, x.Device) }); err != nil {
		t.Fatal(err)
	}
}

// Those that have left do not take the room of those that take part.
func TestManyThatHaveLeft(t *testing.T) {
	t.Parallel()
	a, b, c := start(t), start(t), start(t)
	pair(t, a, b)
	for range 2 * cloud.MaxComputers {
		a.past(t, true)
	}
	a.write("with many that have left")
	pair(t, a, c)
	reach(t, c, a)
	c.Round(context.Background(), true)
	if n := len(c.Others()); n != 2*cloud.MaxComputers+2 {
		t.Error("known:", n)
	}
	if c.Others()[b.Device] == nil {
		t.Error("c does not know b")
	}
}

// There is still a limit for those that take part.
func TestManyThatTakePart(t *testing.T) {
	t.Parallel()
	a := start(t)
	if _, err := a.meet.Begin(context.Background()); err != nil {
		t.Fatal(err)
	}
	for range cloud.MaxComputers + 5 {
		a.past(t, false)
	}
	if n := len(a.Others()); n != cloud.MaxComputers {
		t.Error("known:", n)
	}
}
