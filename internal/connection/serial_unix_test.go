//go:build !windows

package connection

import (
	"io"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"
)

func TestSerialLine(t *testing.T) {
	far, near, err := pty.Open() // behaves like a cable with a device on it
	if err != nil {
		t.Skip(err)
	}
	defer far.Close()
	defer near.Close()
	d := &Dialer{UI: &ui{}}
	c, err := d.Serial(near.Name(), Serial{Baud: 115200})
	if err != nil {
		t.Fatal(err)
	}
	go far.Write([]byte("switch>"))
	if s := readUntil(t, c, ">"); s != "switch>" {
		t.Fatalf("%q", s)
	}
	if _, err := c.Write([]byte("en\r\x03")); err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 4)
	if _, err := io.ReadFull(far, b); err != nil || string(b) != "en\r\x03" {
		t.Fatalf("%q %v", b, err)
	}
	done := make(chan error, 1)
	go func() { _, err := c.Read(make([]byte, 1)); done <- err }()
	time.Sleep(50 * time.Millisecond)
	c.Close()
	c.Close()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("read succeeded after Close")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Close did not end Read")
	}
	if c.(Breaker).Break() == nil {
		t.Fatal("break on a closed port")
	}
}

func TestClosingSerialStopsAPaste(t *testing.T) {
	if runtime.GOOS == "linux" {
		// Emptying a pseudo-terminal does not wake the one that writes to it
		// there. A real line has not been tried on Linux; see KNOWN-ISSUES.md.
		t.Skip("needs a real serial line on Linux")
	}
	far, near, err := pty.Open()
	if err != nil {
		t.Skip(err)
	}
	defer far.Close()
	defer near.Close()
	c, err := (&Dialer{UI: &ui{}}).Serial(near.Name(), Serial{})
	if err != nil {
		t.Fatal(err)
	}
	wrote, closed := make(chan int, 1), make(chan struct{})
	go func() { n, _ := c.Write(make([]byte, 1<<20)); wrote <- n }()
	time.Sleep(200 * time.Millisecond) // nobody reads, so the line is full by now
	go func() { c.Close(); close(closed) }()
	for range 2 {
		select {
		case n := <-wrote:
			if n >= 1<<20 {
				t.Fatal("all of it was sent")
			}
		case <-closed:
			closed = nil
		case <-time.After(5 * time.Second):
			t.Fatal("still waiting")
		}
	}
	if n, err := c.Write([]byte("x")); n != 0 || err == nil {
		t.Fatal("wrote to a closed port", n, err)
	}
}

func TestProxyCommandExplainsItsFailure(t *testing.T) {
	for range 20 {
		for _, plain := range []bool{true, false} {
			d, u := dialer(t, yes)
			tg := Target{Host: "h.invalid", Port: 23, Username: "a", TimeoutSec: 5, ProxyCommand: `sh -c "printf 'no such tunnel' >&2; exit 1"`}
			if plain {
				c, err := d.Plain(ctxT(t), nil, tg, Raw, "xterm", 80, 24)
				if err != nil {
					t.Fatal(err)
				}
				io.Copy(io.Discard, c)
				c.Close()
			} else if _, err := d.SSH(ctxT(t), []Target{tg}, "xterm", 80, 24); err == nil {
				t.Fatal("connected")
			}
			u.mu.Lock()
			said := strings.Join(u.notices, "\n")
			u.mu.Unlock()
			if !strings.Contains(said, "no such tunnel") {
				t.Fatal(plain, said)
			}
		}
	}
}
