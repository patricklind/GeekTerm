package app

import (
	"context"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/sessions"
	"github.com/geekterm/geekterm/internal/testssh"
	"github.com/zalando/go-keyring"
)

// ports runs a check of ports and returns what came.
func (x *lab) ports(host, ports, through string) string {
	x.t.Helper()
	s, events := NewNetService(x.c), make(chan NetEvent, 1000)
	defer s.Close()
	s.emit = func(e NetEvent) { events <- e }
	if err := s.Start(x.ctx, "a", NetAsk{Tool: "ports", Host: host, Ports: ports, Through: through}); err != nil {
		return err.Error()
	}
	got := map[int]string{}
	for {
		select {
		case e := <-events:
			if e.Port != nil {
				got[e.Port.Port] = e.Port.State
			}
			if e.End {
				return strings.TrimSpace(fmt.Sprint(got) + " " + e.Error)
			}
		case <-time.After(20 * time.Second):
			x.t.Fatal("no end")
		}
	}
}

func TestPortsThroughATerminal(t *testing.T) {
	keyring.MockInit()
	ctx, cancel := context.WithCancel(context.Background())
	c, err := NewCore(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); c.Close() })
	c.Engine.NoDefaultKeys = true
	t.Setenv("SSH_AUTH_SOCK", "")
	srv := testssh.Start(t, testssh.Options{Password: "test"})
	x := &lab{t: t, c: c, ctx: ctx, pw: "test"}
	at := x.open(x.session("s", sessions.ProtocolSSH, srv.Host, srv.Port, nil))
	if at.failed != "" {
		t.Fatal(at.failed)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	shut := l.Addr().(*net.TCPAddr).Port
	l.Close()
	if got, want := x.ports(" localhost ", fmt.Sprint(srv.Port), at.term), fmt.Sprintf("map[%d:open]", srv.Port); got != want {
		t.Error(got)
	}
	if got := x.ports("127.0.0.1", fmt.Sprint(shut), at.term); !strings.Contains(got, ":closed]") {
		t.Error(got)
	}
	if got := x.ports("", "22", at.term); !strings.Contains(got, "write a host name") {
		t.Error(got)
	}
	if got := x.ports("h", "22", "gone"); got != "the terminal is not connected" {
		t.Error(got)
	}
	s := NewNetService(c)
	if s.Start(ctx, "p", NetAsk{Tool: "ping", Host: "127.0.0.1", Through: "gone"}) == nil {
		t.Error("a ping through no terminal, and maybe from here instead")
	}
	if _, err := s.Lookup(ctx, "h", "A", "127.0.0.1", "gone"); err == nil {
		t.Error("a lookup through no terminal")
	}
}

func TestLabThrough(t *testing.T) {
	x := newLab(t)
	at := x.open(x.jump)
	far := func(ask NetAsk) string {
		t.Helper()
		s, events := NewNetService(x.c), make(chan NetEvent, 1000)
		defer s.Close()
		s.emit = func(e NetEvent) { events <- e }
		ask.Through = at.term
		if err := s.Start(x.ctx, "a", ask); err != nil {
			t.Fatal(err)
		}
		var got []string
		for {
			select {
			case e := <-events:
				if e.End {
					return strings.Join(append(got, e.Error), "\n")
				}
				got = append(got, e.Line)
			case <-time.After(30 * time.Second):
				t.Fatal("no end", got)
			}
		}
	}
	if got := far(NetAsk{Tool: "ping", Host: "inner", Count: 2, Size: 100}); !strings.HasPrefix(got, "$ ping -c 2 -s 100 inner\nPING inner") || !strings.Contains(got, "2 received") {
		t.Error(got)
	}
	if got := far(NetAsk{Tool: "trace", Host: "inner"}); !strings.Contains(got, "\n 1  ") {
		t.Error(got)
	}
	if got := far(NetAsk{Tool: "ping", Host: "no-such-host", Count: 1}); !strings.Contains(got, "no-such-host: ") {
		t.Error(got)
	}
	if got := x.ports("inner", "22, 23", at.term); got != "map[22:open 23:closed]" {
		t.Error(got)
	}
	if got := x.ports("no-such-host", "22", at.term); !strings.Contains(got, "cannot find the name no-such-host") {
		t.Error(got)
	}
	if got := x.ports("inner", "22", ""); strings.Contains(got, "open") {
		t.Error("reached without the server", got)
	}
	s := NewNetService(x.c)
	r, err := s.Lookup(x.ctx, "inner", "A", "127.0.0.11", at.term)
	if err != nil || len(r) != 1 || net.ParseIP(r[0].Value) == nil {
		t.Error(r, err)
	}
	from := time.Now()
	r, err = s.Lookup(x.ctx, "inner", "", "127.0.0.11", at.term)
	t.Log(time.Since(from), r, err)
	if err != nil || len(r) == 0 || r[0].Type != "A" {
		t.Error(r, err)
	}
	if _, err := s.Lookup(x.ctx, "inner", "A", "127.0.0.1", at.term); err == nil || !strings.Contains(err.Error(), "cannot reach the DNS server") {
		t.Error(err)
	}
}

func TestLabCharset(t *testing.T) {
	x := newLab(t)
	set := "cp865"
	s := x.open(x.session("old", sessions.ProtocolSSH, "127.0.0.1", 22022, func(s *sessions.Settings) { s.Charset = &set }))
	if got := s.run(`printf 'r\233dgr\233d\n'`); strings.TrimSpace(got) != "rødgrød" {
		t.Errorf("%q", got)
	}
	if got := s.run(`printf 'ø' | od -An -tx1`); strings.TrimSpace(got) != "9b" {
		t.Errorf("%q", got)
	}
}
