package app

import (
	"context"
	"errors"
	"net"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/cloud"
	"github.com/geekterm/geekterm/internal/credentials"
	"github.com/geekterm/geekterm/internal/direct"
	"github.com/geekterm/geekterm/internal/sessions"
	"github.com/geekterm/geekterm/internal/vault"
	"github.com/zalando/go-keyring"
)

// Several computers in one test have the same address, so each has a port of its
// own, and they know each other's.
func newNear(t *testing.T) *machine {
	t.Helper()
	m := newMachine(t)
	m.Sync.near.port.Store(int32(freePort(t)))
	return m
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func (m *machine) at() string { return "127.0.0.1:" + strconv.Itoa(m.Sync.node().Port()) }

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(15 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("it did not happen:", what)
		}
	}
}

func meet(t *testing.T, shows, types *machine) {
	t.Helper()
	ctx := context.Background()
	o, err := shows.syn.Offer(ctx)
	if err != nil {
		t.Fatal(err)
	}
	before := len(types.syn.State().Computers)
	if err := types.syn.Connect(ctx, shows.at(), o.Code); err != nil {
		t.Fatal(err)
	}
	eventually(t, "both know each other", func() bool {
		x := shows.syn.State()
		return x.Met != "" && x.Offer == nil && len(types.syn.State().Computers) > before
	})
	for _, p := range [][2]*machine{{shows, types}, {types, shows}} {
		if err := p[0].syn.Reach(ctx, p[1].Sync.node().Device, p[1].at()); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDirectTwoComputers(t *testing.T) {
	keyring.MockInit()
	ctx := context.Background()
	a, b := newNear(t), newNear(t)
	x := a.add(sessions.Session{Name: "sw1", Host: "sw1.example"})
	y := b.add(sessions.Session{Name: "only b", Host: "b.example"})
	if a.Sync.node() != nil {
		t.Fatal("something is open before it is turned on")
	}
	meet(t, a, b)
	eventually(t, "both have both", func() bool { return a.get(y.ID) != nil && b.get(x.ID) != nil })

	// A change goes over by itself, also when only the other end can connect.
	if err := a.syn.Reach(ctx, b.Sync.node().Device, ""); err != nil {
		t.Fatal(err)
	}
	x.Description = "changed"
	a.add(*x)
	a.sync()
	b.sync()
	eventually(t, "the change", func() bool { return b.get(x.ID).Description == "changed" })
	if err := b.ss.Delete(ctx, []string{x.ID}); err != nil {
		t.Fatal(err)
	}
	b.sync()
	eventually(t, "the deletion", func() bool { return a.get(x.ID) == nil })
	s := a.syn.State()
	if !s.On || !s.Direct || len(s.Computers) != 1 || s.Computers[0].Seen == 0 || s.Error != "" {
		t.Fatalf("%+v", s)
	}
	if err := a.syn.Password(ctx, syncPass); err == nil {
		t.Fatal("a password was set where there is none")
	}
	if err := a.syn.Start(ctx, t.TempDir(), syncPass, false); err == nil {
		t.Fatal("two at once")
	}

	// It settles: nothing is written again without a change.
	stamp := func() (out string) {
		for d, h := range a.Sync.node().Others() {
			out += d + strconv.FormatInt(h.Seq, 10)
		}
		return out
	}
	eventually(t, "it settles", func() bool {
		was := stamp()
		a.sync()
		b.sync()
		a.sync()
		return was == stamp()
	})

	// Turned off on one: the other is told, and the port is closed.
	at, own, key := b.at(), b.Sync.node().Device, b.Sync.conf.Key
	if err := b.syn.Stop(ctx, false); err != nil {
		t.Fatal(err)
	}
	eventually(t, "it is gone from the list", func() bool { a.sync(); return len(a.syn.State().Computers) == 0 })
	if c, err := net.DialTimeout("tcp", at, time.Second); err == nil {
		c.Close()
		t.Fatal("the port is still open")
	}
	// Only its own last file stays, and the key to it is gone from the keychain.
	if l, _ := os.ReadDir(b.Sync.place()); len(l) != 1 || l[0].Name() != cloud.FileName(own) {
		t.Fatal("other files are still there:", l)
	}
	if _, err := vault.FromChain(ctx, credentials.Keychain{}, key); err == nil {
		t.Fatal("the key is still there")
	}

	// What is deleted meanwhile is deleted when it comes back, and it is not
	// shown as two computers.
	if err := b.ss.Delete(ctx, []string{y.ID}); err != nil {
		t.Fatal(err)
	}
	meet(t, a, b)
	eventually(t, "deleted there too", func() bool { a.sync(); b.sync(); return a.get(y.ID) == nil })
	if s := a.syn.State(); len(s.Computers) != 1 {
		t.Fatal(s.Computers)
	}
}

func TestDirectThreeAndRemove(t *testing.T) {
	keyring.MockInit()
	ctx := context.Background()
	a, b, c := newNear(t), newNear(t), newNear(t)
	x := a.add(sessions.Session{Name: "from a", Host: "a.example"})
	meet(t, a, b)
	meet(t, c, b) // c shows the code, and takes part in what b is in
	eventually(t, "through b", func() bool { a.sync(); b.sync(); return c.get(x.ID) != nil && len(a.syn.State().Computers) == 2 })

	id := b.Sync.node().Device
	if err := a.syn.Reach(ctx, c.Sync.node().Device, c.at()); err != nil {
		t.Fatal(err)
	}
	if err := a.syn.Remove(ctx, id); err != nil {
		t.Fatal(err)
	}
	eventually(t, "c hears of it", func() bool { a.sync(); return len(c.syn.State().Computers) == 1 })
	if s := c.syn.State(); s.Computers[0].ID != a.Sync.node().Device {
		t.Fatal(s.Computers)
	}
	late := b.add(sessions.Session{Name: "late", Host: "late.example"})
	b.sync()
	a.sync()
	c.sync()
	if a.get(late.ID) != nil || c.get(late.ID) != nil {
		t.Fatal("the removed computer still changes things")
	}
	if b.get(x.ID) == nil {
		t.Fatal("it lost what it had")
	}
	s := b.syn.State()
	for _, o := range s.Computers {
		if !o.Refused {
			t.Errorf("%+v", o)
		}
	}
	if s.Error != errSyncOut.Error() {
		t.Errorf("it is not told: %q", s.Error)
	}
	if s := a.syn.State(); s.Error != "" {
		t.Error(s.Error)
	}
}

func TestDirectAfterRestart(t *testing.T) {
	keyring.MockInit()
	ctx := context.Background()
	a, b := newNear(t), newNear(t)
	meet(t, a, b)
	dir, port := b.Dir, b.Sync.near.port.Load()
	b.Close()
	x := a.add(sessions.Session{Name: "meanwhile", Host: "a.example"})
	a.sync()
	c, err := NewCore(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	c.Sync.near.port.Store(port)
	m := &machine{c, t, NewSessionService(c), NewSystemService(c), NewSyncService(c)}
	eventually(t, "it goes on", func() bool { _ = m.syn.Now(ctx); return m.get(x.ID) != nil })

	// Without the keychain it says so, and can be turned off.
	c.Close()
	keyring.MockInit()
	c, err = NewCore(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	s := NewSyncService(c)
	eventually(t, "it says so", func() bool { return strings.Contains(s.State().Error, "keychain") })
	if err := s.Stop(ctx, false); err != nil || s.State().On {
		t.Fatal(err)
	}
}

func TestDirectCodeAndLock(t *testing.T) {
	keyring.MockInit()
	ctx := context.Background()
	a, b := newNear(t), newNear(t)
	o := must(a.syn.Offer(ctx))
	at := a.at()
	if err := b.syn.Connect(ctx, at, "0000-0000-0000"); err == nil || err.Error() != direct.ErrCode.Error() {
		t.Fatal(err)
	}
	if b.Sync.node() != nil || b.syn.State().On {
		t.Fatal("something is left of it")
	}
	a.syn.Withdraw()
	if a.Sync.node() != nil || a.syn.State().Offer != nil {
		t.Fatal("still open")
	}
	if err := b.syn.Connect(ctx, at, o.Code); err == nil {
		t.Fatal("the code still works")
	}

	// A lock ends it too.
	if err := a.sys.SetLock(ctx, "", "a lock password", 0); err != nil {
		t.Fatal(err)
	}
	must(a.syn.Offer(ctx))
	if err := a.LockApp(); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the port is closed", func() bool { return a.Sync.node() == nil })
	if _, err := a.syn.Offer(ctx); err == nil {
		t.Fatal("a code while it is locked")
	}
}

func TestDirectNotWithAnother(t *testing.T) {
	keyring.MockInit()
	ctx := context.Background()
	a, b, c, d := newNear(t), newNear(t), newNear(t), newMachine(t)
	meet(t, a, b)
	d.start(t.TempDir(), false)
	if _, err := d.syn.Offer(ctx); err == nil || err.Error() != errSyncCloud.Error() {
		t.Fatal(err)
	}
	e := newNear(t)
	meet(t, c, e)
	o := must(a.syn.Offer(ctx))
	if err := c.syn.Connect(ctx, a.at(), o.Code); err == nil || !strings.Contains(err.Error(), "already") {
		t.Fatal(err)
	}
	if !c.syn.State().On || len(c.syn.State().Computers) != 1 || len(a.syn.State().Computers) != 1 {
		t.Fatal("what they had is not as it was")
	}
}

// The passwords in the keychain and what is allowed stay where they are, as with
// a folder.
func TestDirectKeepsSecrets(t *testing.T) {
	keyring.MockInit()
	a, b := newNear(t), newNear(t)
	x := a.add(sessions.Session{Name: "old", Host: "old.example", Settings: sessions.Settings{LegacyAlgorithms: true}})
	ref := must(credentials.Keychain{}.Store("MARKER"))
	p, err := NewCredentialService(a.Core).Save(context.Background(), credentials.Profile{Name: "core", Username: "me", PasswordRef: ref})
	if err != nil {
		t.Fatal(err)
	}
	meet(t, a, b)
	eventually(t, "it came", func() bool { return b.get(x.ID) != nil })
	if b.get(x.ID).Settings.LegacyAlgorithms {
		t.Fatal("a permission came along")
	}
	l := must(b.Profiles.List(context.Background()))
	if len(l) != 1 || l[0].ID != p.ID || l[0].PasswordRef != "" {
		t.Fatalf("%+v", l)
	}
}

// A new code works also when the one before it was never withdrawn.
func TestDirectNewCode(t *testing.T) {
	keyring.MockInit()
	ctx := context.Background()
	a, b := newNear(t), newNear(t)
	must(a.syn.Offer(ctx))
	o := must(a.syn.Offer(ctx))
	time.Sleep(200 * time.Millisecond)
	if x := a.syn.State(); x.Offer == nil || x.Port == 0 {
		t.Fatal("the code is not shown, or nobody can reach it", x.Offer, x.Port)
	}
	if err := b.syn.Connect(ctx, a.at(), o.Code); err != nil {
		t.Fatal(err)
	}

	// The port is closed when the code has ended by itself.
	c := newNear(t)
	c.Sync.expire(must(c.syn.Offer(ctx)))
	if c.Sync.node() != nil || c.syn.State().Offer != nil {
		t.Fatal("open after it expired")
	}
	must(c.syn.Offer(ctx))
	at := c.at()
	for range 5 {
		_ = b.syn.Connect(ctx, at, "0000-0000-0000")
	}
	eventually(t, "open after too many tries", func() bool { return c.Sync.node() == nil && c.syn.State().MetError != "" })
}

// What was changed while it was off is not lost when two do not get to meet.
func TestDirectFailedMeeting(t *testing.T) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a, b := newNear(t), newNear(t)
	x := a.add(sessions.Session{Name: "s", Host: "s.example", Description: "old"})
	z := a.add(sessions.Session{Name: "z", Host: "z.example"})
	a.start(dir, false)
	b.start(dir, true)
	a.sync()
	b.sync()
	if err := b.syn.Stop(ctx, false); err != nil {
		t.Fatal(err)
	}
	y := *b.get(x.ID)
	y.Description = "changed while off"
	b.add(y)
	if err := b.ss.Delete(ctx, []string{z.ID}); err != nil {
		t.Fatal(err)
	}
	n := must(b.Sync.ready(ctx))
	m := b.Sync.meeting(n, false)
	if _, err := m.Begin(ctx); err != nil {
		t.Fatal(err)
	}
	m.Done("", false, errors.New("the connection broke"))
	b.Sync.idle()
	if b.syn.State().On || b.Sync.node() != nil {
		t.Fatal("still on")
	}
	b.start(dir, true)
	a.sync()
	b.sync()
	if a.get(x.ID).Description != "changed while off" || b.get(x.ID).Description != "changed while off" || b.get(z.ID) != nil {
		t.Fatal(a.get(x.ID), b.get(x.ID), b.get(z.ID))
	}
}

// GeekTerm is closed while two computers meet.
func TestDirectQuitWhileMeeting(t *testing.T) {
	keyring.MockInit()
	ctx := context.Background()
	a := newNear(t)
	n := must(a.Sync.ready(ctx))
	m := a.Sync.meeting(n, true)
	if _, err := m.Begin(ctx); err != nil {
		t.Fatal(err)
	}
	m.Done("", false, errors.New("closed")) // the conversation ends first
	a.Sync.endTalks()
	if v, _ := a.DB.Setting(ctx, syncKey); v != "" {
		t.Fatal("it is on the next time, with nobody")
	}
	if err := a.Sync.pass(ctx, true); err != nil {
		t.Fatal(err)
	}
}
