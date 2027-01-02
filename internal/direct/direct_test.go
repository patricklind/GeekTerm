package direct

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/cloud"
	"github.com/geekterm/geekterm/internal/vault"
)

type pc struct {
	*Node
	t    *testing.T
	f    *cloud.Folder
	meet Meeting
	done chan error
}

func (p *pc) write(what string) {
	p.t.Helper()
	b := p.Book()
	x := &cloud.File{Device: p.Device, Name: what, App: "test", At: 1, Peer: p.Me(), Vouched: b.Paired, Records: []cloud.Record{}}
	x.Removed = b.Gone()
	x.Peer.Addrs = []string{}
	if err := p.f.Write(context.Background(), x); err != nil {
		p.t.Fatal(err)
	}
}

// start makes a computer. They all have the same address, so they are reached
// at the one that was typed.
func start(t *testing.T) *pc {
	t.Helper()
	n, err := New(vault.NewKey(), Book{})
	if err != nil {
		t.Fatal(err)
	}
	if err := n.Listen(0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(n.Close)
	p := &pc{Node: n, t: t, done: make(chan error, 9)}
	begin := func(id string, key []byte) (*cloud.Folder, error) {
		p.f = n.Folder(filepath.Join(t.TempDir(), "x"), id, key)
		n.Use(p.f)
		p.write("first")
		return p.f, nil
	}
	p.meet = Meeting{
		Group: func() *cloud.Folder { return p.f },
		Begin: func(context.Context) (*cloud.Folder, error) { return begin("group", vault.NewKey()) },
		Join: func(_ context.Context, id, _ string, _ bool, key []byte) (*cloud.Folder, error) {
			return begin(id, key)
		},
		Done: func(_ string, _ bool, err error) { p.done <- err },
	}
	return p
}

func (p *pc) addr() string { return "127.0.0.1:" + strconv.Itoa(p.Port()) }

func pair(t *testing.T, shows, types *pc) {
	t.Helper()
	ctx := context.Background()
	code, _ := shows.Offer(ctx, shows.meet)
	if err := types.Pair(ctx, shows.addr(), strings.ToLower(code), types.meet); err != nil {
		t.Fatal(err)
	}
	if err := <-shows.done; err != nil {
		t.Fatal(err)
	}
	for _, p := range []*pc{shows, types} {
		p.write("paired")
	}
}

func reach(t *testing.T, from, to *pc) {
	t.Helper()
	if err := from.Change(func(b *Book) {
		if b.Reach == nil {
			b.Reach = map[string]string{}
		}
		b.Reach[to.Device] = to.addr()
	}); err != nil {
		t.Fatal(err)
	}
}

func names(p *pc) []string {
	out := []string{}
	for d := range p.Others() {
		out = append(out, d)
	}
	slices.Sort(out)
	return out
}

func TestPairAndExchange(t *testing.T) {
	t.Parallel()
	a, b := start(t), start(t)
	pair(t, a, b)
	if !bytes.Equal(a.f.Key, b.f.Key) || a.f.ID != b.f.ID {
		t.Fatal("not the same synchronisation")
	}
	reach(t, b, a)
	a.write("news from a")
	if !b.Round(context.Background(), true) || b.f.Heads()[a.Device].Name != "news from a" {
		t.Fatal("nothing came")
	}
	if b.Round(context.Background(), true) {
		t.Fatal("the same came twice")
	}
	// What b has goes the other way over the same connection.
	b.write("news from b")
	b.Round(context.Background(), true)
	wait(t, func() bool { return a.f.Heads()[b.Device].Name == "news from b" })
	// The code works once.
	c := start(t)
	if err := c.Pair(context.Background(), a.addr(), "0000-0000-0000", c.meet); !errors.Is(err, ErrNoCode) {
		t.Fatal(err)
	}
}

func wait(t *testing.T, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("it did not happen")
		}
	}
}

func TestWrongCode(t *testing.T) {
	t.Parallel()
	a, b := start(t), start(t)
	ctx := context.Background()
	code, _ := a.Offer(ctx, a.meet)
	for range codeTries {
		if err := b.Pair(ctx, a.addr(), "0000-0000-0000", b.meet); !errors.Is(err, ErrCode) {
			t.Fatal(err)
		}
	}
	if err := <-a.done; !errors.Is(err, ErrTries) {
		t.Fatal(err)
	}
	if err := b.Pair(ctx, a.addr(), code, b.meet); !errors.Is(err, ErrNoCode) {
		t.Fatal("the right one still works", err)
	}
	if a.f != nil || b.f != nil {
		t.Fatal("something was begun")
	}
	// It ends with the window that shows it.
	ctx2, stop := context.WithCancel(ctx)
	code, _ = a.Offer(ctx2, a.meet)
	stop()
	wait(t, func() bool { return a.offering() == nil })
	if err := b.Pair(ctx, a.addr(), code, b.meet); !errors.Is(err, ErrNoCode) {
		t.Fatal(err)
	}
}

// Somebody in between has a TLS connection to each, and passes on all that is said.
func TestSomebodyInBetween(t *testing.T) {
	t.Parallel()
	a, b, m := start(t), start(t), start(t)
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{m.cert}, ClientAuth: tls.RequireAnyClientCert, NextProtos: []string{protoPair}})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		d, err := tls.Dial("tcp", a.addr(), m.clientTLS(protoPair, ""))
		if err != nil {
			return
		}
		defer d.Close()
		go func() {
			if x, err := receive(d, maxNote); err == nil {
				_ = send(c, x)
			}
			if x, err := receive(d, maxNote); err == nil {
				_ = send(c, x)
			}
		}()
		for {
			x, err := receive(c, maxNote)
			if err != nil || send(d, x) != nil {
				return
			}
		}
	}()
	code, _ := a.Offer(context.Background(), a.meet)
	if err := b.Pair(context.Background(), ln.Addr().String(), code, b.meet); !errors.Is(err, ErrCode) {
		t.Fatal(err)
	}
	if a.f != nil || b.f != nil || len(a.Book().Paired) > 0 {
		t.Fatal("somebody was let in")
	}
}

func TestStrangers(t *testing.T) {
	t.Parallel()
	a, b, x := start(t), start(t), start(t)
	pair(t, a, b)
	for _, c := range []*tls.Config{
		x.clientTLS(protoSync, a.Device),                       // not known
		x.clientTLS(protoPair, a.Device),                       // no code is shown
		b.clientTLS(protoPair, a.Device),                       // known, but not for this
		{InsecureSkipVerify: true},                             // no key, and not a word of what it wants
		{InsecureSkipVerify: true, NextProtos: []string{"h2"}}, // something else
		{InsecureSkipVerify: true, Certificates: b.clientTLS(protoSync, "").Certificates},
		{InsecureSkipVerify: true, MaxVersion: tls.VersionTLS12, Certificates: b.clientTLS(protoSync, "").Certificates, NextProtos: []string{protoSync}},
	} {
		c, err := tls.Dial("tcp", a.addr(), c)
		if err != nil {
			continue
		}
		_ = c.SetDeadline(time.Now().Add(5 * time.Second))
		if n, err := c.Read(make([]byte, 1)); err == nil || n > 0 || errors.Is(err, os.ErrDeadlineExceeded) {
			t.Fatal("it was talked to", err)
		}
		c.Close()
	}
	// Another computer at the address of a known one is not told anything.
	if _, _, err := b.connect(context.Background(), []string{x.addr()}, protoSync, a.Device); err == nil {
		t.Fatal("connected to the wrong one")
	}
}

func TestThirdAndRemoved(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a, b, c := start(t), start(t), start(t)
	pair(t, a, b)
	pair(t, b, c) // a has never met c
	reach(t, a, b)
	a.Round(ctx, true)
	if l := names(a); len(l) != 2 || !slices.Contains(l, c.Device) {
		t.Fatal(l)
	}
	a.write("knows c")
	reach(t, c, b)
	a.Round(ctx, true)
	c.Round(ctx, true)
	reach(t, a, c)
	reach(t, c, a)
	c.write("to a")
	if !a.Round(ctx, true) || a.f.Heads()[c.Device].Name != "to a" {
		t.Fatal("those that were let in by another do not talk")
	}

	// b is stolen. It lets a new one in, which it may until the others know.
	thief := start(t)
	pair(t, b, thief)
	if err := a.Remove(b.Device, "a"); err != nil {
		t.Fatal(err)
	}
	a.write("b is out")
	if slices.Contains(names(a), b.Device) || !slices.Contains(names(a), c.Device) {
		t.Fatal(names(a))
	}
	b.Round(ctx, true)
	reach(t, b, c)
	b.Round(ctx, true) // c learns of the thief before it knows better
	wait(t, func() bool { return slices.Contains(names(c), thief.Device) })
	a.Round(ctx, true)
	wait(t, func() bool { return len(c.Book().Removed) == 1 })
	if l := names(c); !slices.Equal(l, []string{a.Device}) {
		t.Fatal("still let in:", l)
	}
	reach(t, thief, c)
	thief.write("here I am")
	thief.Round(ctx, true)
	if s := thief.Seen()[c.Device]; !s.Refused {
		t.Fatal(s)
	}
	// Nobody who still takes part sends files of theirs on, either.
	blob, _ := thief.f.Blob(thief.Device)
	if taken, known, err := c.take(c.f, blob); taken || known || err != nil {
		t.Fatal(taken, known, err)
	}
	// Whoever is removed hears of it only from one that it still talks to.
	if b.Book().Out != "" {
		t.Fatal("the removed one was told by nobody")
	}
}

// The removed computer has the key of the synchronisation, but not that of another.
func TestForgedFile(t *testing.T) {
	t.Parallel()
	a, b, x := start(t), start(t), start(t)
	pair(t, a, b)
	forge := func(change func(*cloud.File)) []byte {
		f := x.Folder(t.TempDir(), a.f.ID, a.f.Key)
		y := &cloud.File{Device: x.Device, Name: "forged", Peer: x.Me(), Records: []cloud.Record{}}
		change(y)
		if err := f.Write(context.Background(), y); err != nil {
			t.Fatal(err)
		}
		l, _ := filepath.Glob(filepath.Join(f.Dir, "*.gtsync"))
		b, err := os.ReadFile(l[0])
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	for name, change := range map[string]func(*cloud.File){
		"its own":      func(*cloud.File) {},
		"another name": func(f *cloud.File) { f.Device = b.Device },
		"another key":  func(f *cloud.File) { f.Device, f.Peer = b.Device, b.Me() },
		"no key":       func(f *cloud.File) { f.Peer = nil },
	} {
		if taken, _, _ := a.take(a.f, forge(change)); taken {
			t.Error(name)
		}
	}
	// An old file does not come back.
	old, _ := b.f.Blob(b.Device)
	b.write("newer")
	now, _ := b.f.Blob(b.Device)
	if taken, _, err := a.take(a.f, now); !taken {
		t.Fatal(err)
	}
	if taken, _, _ := a.take(a.f, old); taken {
		t.Fatal("an old file was taken")
	}
	now[len(now)-1] ^= 1
	if taken, _, err := a.take(a.f, now); taken || err == nil {
		t.Fatal("a changed file was taken")
	}
}

func TestOwnFileComesBack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a, b := start(t), start(t)
	pair(t, a, b)
	reach(t, b, a)
	old, _ := b.f.Blob(b.Device)
	b.write("later")
	b.Round(ctx, true)
	// The data of b is put back from a copy of its disk.
	if err := os.WriteFile(filepath.Join(b.f.Dir, b.Device+".gtsync"), old, 0o600); err != nil {
		t.Fatal(err)
	}
	if !b.Round(ctx, true) || b.f.Heads()[b.Device].Name != "later" {
		t.Fatal("it did not get its own file back")
	}
}

func TestBadMessages(t *testing.T) {
	t.Parallel()
	a, other := start(t), start(t)
	a.f = a.Folder(t.TempDir(), "g", vault.NewKey())
	a.write("x")
	for name, b := range map[string][]byte{
		"nothing": {}, "a long one": {0xff, 0xff, 0xff, 0xff, 1}, "half": {0, 0, 0, 9, '{'}, "not JSON": {0, 0, 0, 1, '{'},
		"another group":   append([]byte{0, 0, 0, 13}, `{"group":"h"}`...),
		"too many":        append(append([]byte{0, 0, 0, 13}, `{"group":"g"}`...), 0, 0, 0, 3, '9', '9', '9'),
		"fewer than none": append(append([]byte{0, 0, 0, 13}, `{"group":"g"}`...), 0, 0, 0, 2, '-', '1'),
	} {
		c, d := net.Pipe()
		go func() { _, _ = d.Write(b); _, _ = d.Read(make([]byte, 1<<16)); d.Close() }()
		if news, err := a.exchange(c, a.f, other.Device); err == nil || news {
			t.Error(name)
		}
	}
}

func TestAddresses(t *testing.T) {
	t.Parallel()
	for s, want := range map[string]string{
		"10.0.0.5": "10.0.0.5:47470", " mac.tail1234.ts.net ": "mac.tail1234.ts.net:47470", "pc:5000": "pc:5000", "fd7a::1": "[fd7a::1]:47470",
		"[fd7a::1]:99": "[fd7a::1]:99", "[fd7a::1]": "[fd7a::1]:47470", "": "", "a b": "", "http://pc": "", "pc:0": "", "pc:99999": "", "me@pc": "",
	} {
		if got, err := Address(s); got != want || (err == nil) != (want != "") {
			t.Errorf("%q: %q %v", s, got, err)
		}
	}
	for s, want := range map[string]bool{
		"192.168.1.2": true, "10.1.1.1": true, "172.16.0.9": true, "100.100.1.2": true, "127.0.0.1": true, "fd7a:115c:a1e0::1": true, "fe80::1%en0": true,
		"::ffff:10.0.0.1": true, "8.8.8.8": false, "100.128.0.1": false, "2606:4700::1": false, "::ffff:8.8.8.8": false,
	} {
		if near(netip.MustParseAddr(s)) != want {
			t.Error(s)
		}
	}
	for s, want := range map[string]string{
		"10.77.1.12/24": "10.77.1.255", "192.168.1.1/24": "192.168.1.255", "172.16.5.4/20": "172.16.15.255", "10.0.0.129/25": "10.0.0.255", "10.1.2.3/8": "10.255.255.255", "192.168.1.5/30": "192.168.1.7",
	} {
		if got := last(netip.MustParsePrefix(s)).String(); got != want {
			t.Errorf("%s: %s", s, got)
		}
	}
	if l := places([]string{"10.250.3.4", "8.8.8.8", "127.0.0.1", "x", "0.0.0.0", "224.0.0.1"}, 5000); !slices.Equal(l, []string{"10.250.3.4:5000"}) {
		t.Error(l)
	}
	if l := places([]string{"10.250.3.4"}, 22); l != nil {
		t.Error("a port of the system", l)
	}
	if s := plain("a\x1b[31m\u202eb\n" + strings.Repeat("x", 99)); len(s) != 63 || strings.ContainsAny(s, "\x1b\n\u202e") {
		t.Errorf("%q", s)
	}
	if Tidy("k7om-4irt 9wpl") != "K70M41RT9WP1" {
		t.Error(Tidy("k7om-4irt 9wpl"))
	}
}
