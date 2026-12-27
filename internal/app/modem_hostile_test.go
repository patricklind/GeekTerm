package app

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/modem"
	"github.com/geekterm/geekterm/internal/sessions"
)

// odd connects to equipment that does what far says.
func odd(t *testing.T, far func(*net.TCPConn)) (*ModemService, string, chan ModemEvent) {
	ctx, cancel := context.WithCancel(context.Background())
	c, err := NewCore(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	t.Cleanup(cancel)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		if n, err := l.Accept(); err == nil {
			t.Cleanup(func() { n.Close() })
			far(n.(*net.TCPConn))
		}
	}()
	port := l.Addr().(*net.TCPAddr).Port
	x := &sessions.Session{Name: "odd", Protocol: sessions.ProtocolTCP, Host: "127.0.0.1", Settings: sessions.Settings{Port: &port, AllowPlaintext: true}}
	if err := c.Sessions.Save(ctx, x); err != nil {
		t.Fatal(err)
	}
	w := &tube{ctx: ctx, in: make(chan []byte, 10), term: make(chan string, 1), seen: func([]byte) {}}
	w.in <- fmt.Appendf(nil, "\x01"+`{"type":"open","sessionId":%q,"cols":80,"rows":24}`, x.ID)
	go c.Engine.Serve(w)
	events := make(chan ModemEvent, 100_000)
	s := NewModemService(c, NewFileService(c))
	s.emit = func(e ModemEvent) { events <- e }
	return s, <-w.term, events
}

func TestStopWhenNothingIsTaken(t *testing.T) {
	s, term, events := odd(t, func(n *net.TCPConn) { n.SetReadBuffer(4096) })
	p := filepath.Join(t.TempDir(), "big")
	os.WriteFile(p, make([]byte, 30_000_000), 0o600)
	if err := s.send(term, raw, []string{p}); err != nil {
		t.Fatal(err)
	}
	id := (<-events).ID
	time.Sleep(500 * time.Millisecond)
	s.Stop(id)
	for late := time.After(8 * time.Second); ; {
		select {
		case e := <-events:
			if e.State == "stopped" {
				return
			}
		case <-late:
			t.Fatal("still running")
		}
	}
}

func TestHostileSenderCannotFloodTheInterface(t *testing.T) {
	s, term, events := odd(t, func(n *net.TCPConn) {
		time.Sleep(200 * time.Millisecond)
		modem.Send(&socket{Conn: n}, modem.Z, []modem.File{{Name: strings.Repeat("\u202ex", 90), Size: 20_000_000, Body: strings.NewReader(strings.Repeat("a", 20_000_000))}}, func(string, int64, int64) {})
	})
	from := time.Now()
	if err := s.receive(term, modem.Z, "", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	n := 0
	for e := range events {
		n++
		if len([]rune(e.Name)) > 400 {
			t.Fatal("long name")
		}
		if e.State != "running" {
			if e.State != "done" {
				t.Error(e.State, e.Error)
			}
			break
		}
	}
	if most := int(time.Since(from)/(50*time.Millisecond)) + 5; n > most {
		t.Error(n, "events, at most", most)
	}
}
