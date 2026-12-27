package app

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/sessions"
	"github.com/zalando/go-keyring"
)

// tube is a terminal without a window.
type tube struct {
	ctx  context.Context
	in   chan []byte
	term chan string
	seen func(frame []byte) // may be nil
}

func (s *tube) Send(b []byte) error {
	if s.seen != nil {
		s.seen(b)
	}
	if b[0] == 1 {
		var e struct{ State, Term string }
		if json.Unmarshal(b[1:], &e) == nil && e.State == "connected" {
			s.term <- e.Term
		}
		return nil
	}
	ack, _ := json.Marshal(map[string]any{"type": "ack", "bytes": len(b) - 1})
	go func() {
		select {
		case s.in <- append([]byte{1}, ack...):
		case <-s.ctx.Done():
		}
	}()
	return nil
}

func (s *tube) Receive() ([]byte, error) {
	select {
	case b := <-s.in:
		return b, nil
	case <-s.ctx.Done():
		return nil, s.ctx.Err()
	}
}
func (s *tube) Context() context.Context { return s.ctx }

func TestConfigs(t *testing.T) {
	keyring.MockInit()
	ctx, cancel := context.WithCancel(context.Background())
	c, err := NewCore(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	defer cancel()
	s := NewConfigService(c)
	if d, err := s.Devices(ctx); err != nil || d == nil || len(d) != 0 {
		t.Error(d, err)
	}
	if f := s.Take([]string{"nobody"}); f["nobody"] == "" {
		t.Error(f)
	}
	if _, err := s.Text(ctx, "gone"); err == nil {
		t.Error("a text that is not there")
	}

	// A switch that is asked for its version first, and then only for its configuration.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	asked := make(chan string, 20)
	go func() {
		n, err := l.Accept()
		if err != nil {
			return
		}
		fmt.Fprint(n, "\r\nsw1#")
		vlan := 10
		for r := bufio.NewReader(n); ; {
			cmd, err := r.ReadString('\r')
			if err != nil {
				return
			}
			cmd = strings.TrimSpace(cmd)
			asked <- cmd
			fmt.Fprint(n, cmd+"\r\n")
			if cmd == "show version" {
				fmt.Fprint(n, "Cisco IOS Software, Version 15.2\r\n")
			} else {
				fmt.Fprintf(n, "Building configuration...\r\n\r\n! Last configuration change at %d\r\nhostname sw1\r\n --More-- ", time.Now().UnixNano())
				r.ReadByte()
				fmt.Fprintf(n, "\r          \rinterface Gi1\r\n switchport access vlan %d\r\nend\r\n\r\n", vlan)
				if len(asked) > 3 {
					vlan = 20
				}
			}
			fmt.Fprint(n, "sw1#")
		}
	}()
	port := l.Addr().(*net.TCPAddr).Port
	x := &sessions.Session{Name: "sw1", Protocol: sessions.ProtocolTCP, Host: "127.0.0.1", Settings: sessions.Settings{Port: &port, AllowPlaintext: true}}
	if err := c.Sessions.Save(ctx, x); err != nil {
		t.Fatal(err)
	}
	w := &tube{ctx: ctx, in: make(chan []byte, 10), term: make(chan string, 1)}
	open, _ := json.Marshal(map[string]any{"type": "open", "sessionId": x.ID, "cols": 80, "rows": 24})
	w.in <- append([]byte{1}, open...)
	go c.Engine.Serve(w)
	term := <-w.term
	time.Sleep(200 * time.Millisecond)

	run := func() int {
		t.Helper()
		if f := s.Take([]string{term}); len(f) > 0 {
			t.Fatal(f)
		}
		for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			// It is done when the terminal can be had again.
			if tap, err := c.Engine.Attach(ctx, term); err == nil {
				tap.Close()
				v, _ := s.Versions(ctx, x.ID)
				return len(v)
			}
		}
		t.Fatal("it did not end")
		return 0
	}
	for i, want := range []int{1, 1, 1, 2} {
		if n := run(); n != want {
			t.Fatalf("reading %d: %d versions, want %d", i, n, want)
		}
	}
	v, _ := s.Versions(ctx, x.ID)
	if text, err := s.Text(ctx, v[0].ID); err != nil || !strings.Contains(text, "vlan 20") || strings.Contains(text, "More") || strings.Contains(text, "sw1#") {
		t.Errorf("%q %v", text, err)
	}
	if d, err := s.Compare(ctx, v[1].ID, v[0].ID); err != nil || d.Added != 1 || d.Removed != 1 {
		t.Error(d, err)
	}
	close(asked)
	n := 0
	for a := range asked {
		if a == "show version" {
			n++
		} else if a != "show running-config" {
			t.Errorf("sent %q", a)
		}
	}
	if n != 1 {
		t.Errorf("asked for the version %d times", n)
	}
}
