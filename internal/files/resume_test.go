package files

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/testssh"
	"golang.org/x/crypto/ssh"
)

// places lets each terminal have a connection of its own to the same server.
func places(t *testing.T) (*bench, map[string]*ssh.Client) {
	key := testssh.NewKey(t)
	b := start2(t, testssh.Options{Key: key})
	all := map[string]*ssh.Client{"t": b.client}
	addr := b.client.RemoteAddr().String()
	for _, n := range []string{"t2", "t3"} {
		c, err := ssh.Dial("tcp", addr, &ssh.ClientConfig{User: "u", HostKeyCallback: ssh.FixedHostKey(key.PublicKey())})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		all[n] = c
	}
	b.Client = func(id string) (*ssh.Client, error) {
		if all[id] == nil {
			return nil, errors.New("no such terminal")
		}
		return all[id], nil
	}
	b.Place = func(id string) string {
		if id == "elsewhere" {
			return "another"
		}
		return "here"
	}
	return b, all
}

func (b *bench) ends(t *testing.T, term string) Transfer {
	t.Helper()
	for end := time.Now().Add(time.Minute); time.Now().Before(end); time.Sleep(2 * time.Millisecond) { // a busy computer is slow
		if l := b.Transfers(term); len(l) > 0 && ended(l[len(l)-1].State) {
			return l[len(l)-1]
		}
	}
	t.Fatalf("not finished: %+v", b.Transfers(term))
	return Transfer{}
}

// cut closes the connection when a part has been moved.
func (b *bench) cut(t *testing.T, c *ssh.Client, term string, more int64) {
	t.Helper()
	l := b.Transfers(term)
	from := l[len(l)-1].Done
	for {
		l := b.Transfers(term)
		if x := l[len(l)-1]; x.State == "running" && x.Done > from+more {
			break
		} else if ended(x.State) {
			t.Fatalf("too fast: %+v", x)
		}
	}
	c.Close()
	b.End(term)
}

func TestGoOnAfterALostConnection(t *testing.T) {
	big := make([]byte, 96<<20)
	rand.Read(big)
	for _, up := range []bool{false, true} {
		b, all := places(t)
		from, to := b.far, b.near
		if up {
			from, to = to, from
		}
		write(t, []byte("first"), from, "tree", "a")
		write(t, big, from, "tree", "b", "big.bin")
		write(t, []byte("last"), from, "tree", "z")
		var err error
		if up {
			err = b.Upload("t", b.dir, b.Pick([]string{filepath.Join(from, "tree")}), false)
		} else {
			err = b.Download("t", b.dir, []string{"tree"}, to)
		}
		if err != nil {
			t.Fatal(err)
		}
		b.cut(t, all["t"], "t", 4<<20)
		if l := b.Transfers("elsewhere"); len(l) != 0 {
			t.Error("shown for another server", l)
		}
		x := b.ends(t, "t2")
		if x.State != "failed" || !x.Resume || x.Error != errLost.Error() && !strings.HasSuffix(x.Error, errLost.Error()) || x.Term != "t2" || x.Files == 3 || x.Done < 1<<20 || x.Done >= x.Total {
			t.Fatalf("up %v: %+v", up, x)
		}
		if b.Resume("t3", x.ID) == nil {
			t.Error("another terminal went on with it")
		}
		half := x.Done
		if part := filepath.Join(to, "tree", "b", "big.bin.part"); !up {
			if err := os.Chmod(part, 0o644); err != nil { // as an older version leaves it
				t.Fatal(err)
			}
		}
		// Once more, so that a part is added to a part.
		if err := b.Resume("t2", x.ID); err != nil {
			t.Fatal(err)
		}
		b.cut(t, all["t2"], "t2", 4<<20)
		x = b.ends(t, "t3")
		if !x.Resume || x.Done <= half || len(b.Transfers("t3")) != 1 {
			t.Fatalf("up %v: %+v, was %d", up, x, half)
		}
		b.mu.Lock()
		b.seen = nil
		b.mu.Unlock()
		if err := b.Resume("t3", x.ID); err != nil {
			t.Fatal(err)
		}
		if b.Resume("t3", x.ID) == nil {
			t.Error("started twice")
		}
		y := b.ends(t, "t3")
		if y.State != "done" || y.Files != 3 || y.Done != y.Total || y.Resume || y.Error != "" {
			t.Errorf("up %v: %+v", up, y)
		}
		b.mu.Lock()
		for _, s := range b.seen {
			if s.Done < x.Done {
				t.Errorf("up %v: it started over at %d, not %d", up, s.Done, x.Done)
				break
			}
		}
		b.mu.Unlock()
		if !bytes.Equal([]byte(read(t, to, "tree", "b", "big.bin")), big) || read(t, to, "tree", "a") != "first" || read(t, to, "tree", "z") != "last" {
			t.Error("content differs, up:", up)
		}
		if !up {
			private(t, to, "tree", "b", "big.bin")
		}
		if n := names(filepath.Join(to, "tree", "b")); !slices.Equal(n, []string{"big.bin"}) {
			t.Error("left behind", n)
		}
	}
}

// What has changed in between must not be put together from two files, and
// nobody's file is written over without a yes.
func TestGoOnWithAnotherFile(t *testing.T) {
	big, other := make([]byte, 64<<20), make([]byte, 64<<20)
	copy(big, "ours")
	copy(other, "theirs") // as disk images: all the rest is the same
	for _, how := range []string{"download", "ours", "ours, replace", "theirs", "theirs, replace"} {
		b, all := places(t)
		from, to, replace := b.near, b.far, strings.HasSuffix(how, "replace")
		if how == "download" {
			from, to = to, from
			write(t, big, from, "f")
			b.Download("t", b.dir, []string{"f"}, to)
		} else {
			if replace {
				write(t, []byte("old"), to, "f")
			}
			b.Upload("t", b.dir, b.Pick([]string{write(t, big, from, "f")}), replace)
		}
		b.cut(t, all["t"], "t", 1<<20)
		x := b.ends(t, "t2")
		if replace && read(t, to, "f") != "old" {
			t.Error("the old one was touched")
		}
		want, state := string(big), "done"
		if strings.HasPrefix(how, "theirs") {
			write(t, other, to, "f")
			if !replace {
				want, state = string(other), "failed"
			}
		} else {
			write(t, other, from, "f")
			later := time.Now().Add(time.Hour)
			os.Chtimes(filepath.Join(from, "f"), later, later)
			want = string(other)
			if how == "ours" {
				want, state = read(t, to, "f"), "failed"
			}
		}
		if err := b.Resume("t2", x.ID); err != nil {
			t.Fatal(how, err)
		}
		if x := b.ends(t, "t2"); x.State != state || state == "done" && x.Done != x.Total || x.Resume {
			t.Errorf("%s: %+v", how, x)
		}
		if read(t, to, "f") != want {
			t.Error(how, "is a mix, or replaced")
		}
		if n := names(to); len(n) != 1 {
			t.Error(how, "left behind", n)
		}
	}
}

// The names that wait are not taken from files made in between.
func TestGoOnBesideNewFiles(t *testing.T) {
	b, all := places(t)
	write(t, make([]byte, 64<<20), b.far, "a")
	write(t, []byte("remote"), b.far, "b")
	write(t, []byte("remote"), b.far, "c")
	write(t, []byte("remote"), b.far, "d", "x")
	b.Download("t", b.dir, []string{"a", "b", "c", "d"}, b.near)
	b.cut(t, all["t"], "t", 1<<20)
	x := b.ends(t, "t2")
	if n := names(b.near); !slices.Equal(n, []string{"a.part", "b", "c", "d"}) {
		t.Fatalf("the names are not held: %q %+v", n, x)
	}
	write(t, []byte("mine"), b.near, "b")
	os.Remove(filepath.Join(b.near, "c"))
	write(t, []byte("mine"), b.near, "d", "x")
	b.Resume("t2", x.ID)
	if x := b.ends(t, "t2"); x.State != "done" || x.Files != 4 {
		t.Errorf("%+v", x)
	}
	for f, want := range map[string]string{"b": "mine", "b (2)": "remote", "c": "remote", "d/x": "mine", "d/x (2)": "remote"} {
		if got := read(t, b.near, f); got != want {
			t.Errorf("%s has %q", f, got)
		}
	}
	// What only held a name goes away with the transfer, and nothing else.
	b, all = places(t)
	write(t, make([]byte, 64<<20), b.far, "a")
	write(t, nil, b.far, "b")
	write(t, nil, b.far, "c")
	b.Download("t", b.dir, []string{"a", "b", "c"}, b.near)
	b.cut(t, all["t"], "t", 1<<20)
	b.ends(t, "t2")
	write(t, []byte("mine"), b.near, "c")
	b.Clear("t2")
	if n := names(b.near); !slices.Equal(n, []string{"c"}) {
		t.Error(n)
	}
}

func TestCancelAfterGoingOn(t *testing.T) {
	b, all := places(t)
	b.Upload("t", b.dir, b.Pick([]string{write(t, make([]byte, 128<<20), b.near, "f")}), false)
	b.cut(t, all["t"], "t", 1<<20)
	x := b.ends(t, "t2")
	b.Resume("t2", x.ID)
	for {
		if y := b.Transfers("t2")[0]; y.Done > x.Done {
			break
		} else if ended(y.State) {
			t.Fatalf("%+v", y)
		}
	}
	b.Cancel(x.ID)
	if x := b.ends(t, "t2"); x.State != "cancelled" {
		t.Errorf("%+v", x)
	}
	for range 100 {
		if len(names(b.far)) == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Error("half a file is left", names(b.far))
}

// The interface may ask to go on as soon as it hears that it can, whether the
// transfer or the terminal is first to notice that the connection is lost.
func TestGoOnAtOnce(t *testing.T) {
	t.Run("terminal first", func(t *testing.T) { goOnAtOnce(t, false) })
	t.Run("transfer first", func(t *testing.T) { goOnAtOnce(t, true) })
}

func goOnAtOnce(t *testing.T, transferFirst bool) {
	b, all := places(t)
	write(t, make([]byte, 64<<20), b.far, "f")
	var asked atomic.Bool
	emit := b.Emit
	b.Emit = func(x Transfer) {
		if emit != nil {
			emit(x)
		}
		if x.Resume && x.Term == "t2" && !asked.Swap(true) {
			if err := b.Resume("t2", x.ID); err != nil {
				t.Error(err)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	b.Transfers("t2") // is there already, so it takes over at once
	b.Download("t", b.dir, []string{"f"}, b.near)
	for b.Transfers("t")[0].Done < 1<<20 {
	}
	b.Transfers("t2") // is shown now
	if transferFirst {
		all["t"].Close()
		for end := time.Now().Add(time.Minute); time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
			b.Manager.mu.Lock()
			over := ended(b.jobs[0].t.State)
			b.Manager.mu.Unlock()
			if over {
				break
			}
		}
		b.End("t")
	} else {
		b.End("t")
		all["t"].Close()
	}
	b.Transfers("t2")
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if l := b.Transfers("t2"); len(l) == 1 && l[0].State == "done" {
			break
		}
	}
	if l := b.Transfers("t2"); len(l) != 1 || l[0].State != "done" || len(names(b.near)) != 1 || names(b.near)[0] != "f" {
		t.Errorf("%+v %v", l, names(b.near))
	}
	if !asked.Load() {
		t.Error("never offered")
	}
}

func TestCloseWhileJobsEnd(t *testing.T) {
	m := &Manager{}
	for i, s := range []string{"done", "done", "running"} {
		ctx, cancel := context.WithCancelCause(context.Background())
		term := "a"
		if i == 2 {
			term = "b"
		}
		m.jobs = append(m.jobs, &job{ctx: ctx, cancel: cancel, t: Transfer{Term: term, State: s}})
	}
	last := m.jobs[2]
	go func() {
		time.Sleep(20 * time.Millisecond)
		m.End("a")
		time.Sleep(20 * time.Millisecond)
		m.update(last, true, func(t *Transfer) { t.State = "cancelled" })
	}()
	m.Close()
}

func TestHalfFilesAreRemoved(t *testing.T) {
	stopped := func() (*bench, Transfer) {
		b, all := places(t)
		write(t, make([]byte, 64<<20), b.far, "f")
		b.Download("t", b.dir, []string{"f"}, b.near)
		b.cut(t, all["t"], "t", 1<<20)
		x := b.ends(t, "t2")
		if n := names(b.near); !slices.Equal(n, []string{"f.part"}) {
			t.Fatal(n)
		}
		return b, x
	}
	b, _ := stopped()
	b.Clear("t2")
	if n := names(b.near); len(n) != 0 || len(b.Transfers("t2")) != 0 {
		t.Error("after clear", n)
	}
	b, _ = stopped()
	b.Close()
	if n := names(b.near); len(n) != 0 {
		t.Error("after the program ended", n)
	}
	b, x := stopped()
	b.Resume("t2", x.ID)
	b.Cancel(x.ID)
	if x := b.ends(t, "t2"); x.State != "cancelled" || x.Resume {
		t.Errorf("%+v", x)
	}
	time.Sleep(50 * time.Millisecond)
	if n := names(b.near); len(n) != 0 {
		t.Error("after cancel", n)
	}
	// A name taken in between is not written over.
	b, x = stopped()
	write(t, []byte("mine"), b.near, "f")
	b.Resume("t2", x.ID)
	if x := b.ends(t, "t2"); x.State != "done" || read(t, b.near, "f") != "mine" || len(names(b.near)) != 2 {
		t.Errorf("%+v %v", x, names(b.near))
	}
}

// A lost connection is known for what it is, also when it is seen while sending.
func TestLostWhileSending(t *testing.T) {
	a, b := net.Pipe()
	b.Close()
	a.Close()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	c, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	_, closed := c.Write([]byte("x"))
	_, pipe := a.Write([]byte("x"))
	reset := &net.OpError{Op: "write", Net: "tcp", Err: syscall.ECONNRESET}
	for _, err := range []error{closed, pipe, reset, fmt.Errorf("sending: %w", reset)} {
		if !errors.Is(plain(err), errLost) {
			t.Error(err)
		}
	}
	if errors.Is(plain(here(reset)), errLost) {
		t.Error("a fault on this computer is not a lost connection")
	}
}
