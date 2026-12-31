package files

import (
	"context"
	"crypto/rand"
	"net"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/geekterm/geekterm/internal/testssh"
)

// cable stands between a client and a server. When it is cut nothing passes
// any more, and nobody is told.
type cable struct {
	mu  sync.Mutex
	off bool
}

func (c *cable) cut() { c.mu.Lock(); c.off = true; c.mu.Unlock() }

func (c *cable) pass(to, from net.Conn) {
	b := make([]byte, 32<<10)
	for {
		n, err := from.Read(b)
		c.mu.Lock()
		off := c.off
		c.mu.Unlock()
		if off {
			return // the connections stay open
		}
		if err != nil {
			to.Close()
			return
		}
		if _, err := to.Write(b[:n]); err != nil {
			return
		}
	}
}

func overCable(t *testing.T) (*bench, *cable) {
	t.Helper()
	b := start2(t, testssh.Options{})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	near, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	mid, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	far, err := net.Dial("tcp", b.client.RemoteAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	x := &cable{}
	go x.pass(far, mid)
	go x.pass(mid, far)
	t.Cleanup(func() { near.Close(); mid.Close(); far.Close() })
	conn, chans, reqs, err := ssh.NewClientConn(near, "", &ssh.ClientConfig{User: "u", HostKeyCallback: ssh.FixedHostKey(b.key)})
	if err != nil {
		t.Fatal(err)
	}
	c := ssh.NewClient(conn, chans, reqs)
	b.Client = func(string) (*ssh.Client, error) { return c, nil }
	b.Place = func(string) string { return "here" }
	return b, x
}

// quits closes the manager, and fails when that takes long.
func quits(t *testing.T, m *Manager) {
	t.Helper()
	done, from := make(chan struct{}), time.Now()
	go func() { m.Close(); close(done) }()
	select {
	case <-done:
		t.Log("closed in", time.Since(from))
	case <-time.After(15 * time.Second):
		t.Fatal("it does not end when the network is silent")
	}
}

func TestQuitWithASilentNetwork(t *testing.T) {
	big := make([]byte, 64<<20)
	rand.Read(big)
	moved := func(b *bench) {
		for l := b.Transfers("t"); l[0].Done < 4<<20; l = b.Transfers("t") {
			if ended(l[0].State) {
				t.Fatalf("too fast: %+v", l[0])
			}
		}
	}
	t.Run("after a look", func(t *testing.T) {
		b, x := overCable(t)
		if _, err := b.List(context.Background(), "t", b.dir); err != nil {
			t.Fatal(err)
		}
		x.cut()
		quits(t, b.Manager)
	})
	t.Run("during a download", func(t *testing.T) {
		b, x := overCable(t)
		var mu sync.Mutex
		var saved []ResumeRecord
		b.SaveResumes = func(l []ResumeRecord) error { mu.Lock(); saved = l; mu.Unlock(); return nil }
		write(t, big, b.far, "f")
		if err := b.Download("t", b.dir, []string{"f"}, b.near); err != nil {
			t.Fatal(err)
		}
		moved(b)
		x.cut()
		quits(t, b.Manager)
		mu.Lock()
		defer mu.Unlock()
		if len(saved) != 1 || saved[0].Got < 1<<20 || !fileThere(b.near, saved[0].Half) {
			t.Errorf("not kept: %+v %v", saved, names(b.near))
		}
	})
	for _, replace := range []bool{false, true} {
		t.Run(map[bool]string{false: "during an upload", true: "while replacing"}[replace], func(t *testing.T) {
			b, x := overCable(t)
			if replace {
				write(t, []byte("old"), b.far, "f")
			}
			if err := b.Upload("t", b.dir, b.Pick([]string{write(t, big, b.near, "f")}), replace); err != nil {
				t.Fatal(err)
			}
			moved(b)
			x.cut()
			quits(t, b.Manager)
			// The part on the server goes the next time.
			if l := b.Left; len(l) != 1 || !fileThere(b.far, path.Base(l[0].Path)) || l[0].Own != replace {
				t.Errorf("forgotten: %+v %v", l, names(b.far))
			}
			if replace && read(t, b.far, "f") != "old" {
				t.Error("replaced")
			}
		})
	}
}

// A partial file is not thrown away because the server falls silent while the
// two are compared.
func TestQuitWhileComparing(t *testing.T) {
	m, root, data := resumableFixture(t)
	s := shelf{files: map[string]partly{"f": {data, int64(len(data) * 2), 32 << 10}}, held: map[string]chan struct{}{"f": make(chan struct{})}}
	defer close(s.held["f"])
	p := piped(t, s.handlers())
	var saved []ResumeRecord
	p.SaveResumes = func(l []ResumeRecord) error { saved = l; return nil }
	j := m.jobs[0]
	j.t.Term, j.place, j.run = "t", "here", p.runDownload
	j.rest.list[0].time = partlyInfo(0).ModTime()
	p.jobs = m.jobs
	p.persistResumes() // gives it the proof that it has after a restart
	if err := p.Resume("t", j.t.ID); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond) // until it waits for the server
	quits(t, p)
	if b, _ := os.ReadFile(filepath.Join(root, "f.part")); string(b) != string(data) || len(saved) != 1 || saved[0].Got != int64(len(data)) {
		t.Errorf("%d bytes are left, saved %+v", len(b), saved)
	}
}

// What an upload has left is being removed when the network falls silent. The
// next upload waits for that, and can be cancelled all the same.
func TestQuitWhileAnUploadWaitsForTheSweep(t *testing.T) {
	big := make([]byte, 64<<20)
	rand.Read(big)
	for _, cancel := range []bool{true, false} {
		b, x := overCable(t)
		b.Limit = 500 * time.Millisecond
		// Both are there first: the one must not end while the other is written.
		one, two := write(t, big, b.near, "one"), write(t, big, b.near, "two")
		for _, p := range []string{one, two} {
			if err := b.Upload("t", b.dir, b.Pick([]string{p}), false); err != nil {
				t.Fatal(err)
			}
		}
		for l := b.Transfers("t"); l[0].Done < 4<<20; l = b.Transfers("t") {
			if ended(l[0].State) {
				t.Fatalf("too fast: %+v", l[0])
			}
		}
		x.cut()
		if l := b.Transfers("t"); ended(l[0].State) {
			t.Fatalf("too fast: %+v", l[0])
		}
		b.Cancel(b.Transfers("t")[0].ID)
		for end := time.Now().Add(10 * time.Second); !ended(b.Transfers("t")[0].State); time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("the first one does not end")
			}
		}
		lock := b.sweep("here")
		if lock.TryRLock() {
			b.Manager.mu.Lock()
			left := slices.Clone(b.Left)
			b.Manager.mu.Unlock()
			t.Fatalf("the lock is free, so this tests nothing: cancel %v, %+v, left %+v", cancel, b.Transfers("t"), left)
		}
		if cancel {
			b.Cancel(b.Transfers("t")[1].ID)
			if x := b.last(t); x.State != "cancelled" {
				t.Errorf("%+v", x)
			}
		}
		quits(t, b.Manager)
	}
}
