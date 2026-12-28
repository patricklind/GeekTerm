package app

import (
	"context"
	"errors"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/zalando/go-keyring"
)

func TestPlanSubnetsService(t *testing.T) {
	keyring.MockInit()
	c, err := NewCore(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	plan, err := NewNetService(c).PlanSubnets("192.0.2.0/28", "6,2,1")
	if err != nil || len(plan) != 3 || plan[0].Prefix != "192.0.2.0/29" || plan[2].Prefix != "192.0.2.10/31" {
		t.Fatalf("PlanSubnets: %+v, %v", plan, err)
	}
}

func TestNetService(t *testing.T) {
	keyring.MockInit()
	ctx := context.Background()
	c, err := NewCore(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	s, events := NewNetService(c), make(chan NetEvent, 1000)
	s.emit = func(e NetEvent) { events <- e }
	end := func() (all []NetEvent) {
		t.Helper()
		for {
			select {
			case e := <-events:
				if all = append(all, e); e.End {
					return all
				}
			case <-time.After(10 * time.Second):
				t.Fatal("no end", all)
			}
		}
	}

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if err := s.Start(ctx, "a", NetAsk{Tool: "ports", Host: "127.0.0.1", Ports: strconv.Itoa(l.Addr().(*net.TCPAddr).Port)}); err != nil {
		t.Fatal(err)
	}
	if e := end(); len(e) != 3 || e[0].Line != "127.0.0.1" || e[1].Port == nil || e[1].Port.State != "open" || e[2].Error != "" {
		t.Errorf("%+v", e)
	}
	if err := s.Start(ctx, "b", NetAsk{Tool: "ping", Host: "no-such-name.invalid"}); err != nil {
		t.Fatal(err)
	}
	if e := end(); len(e) != 1 || e[0].Error == "" {
		t.Errorf("%+v", e)
	}
	for _, x := range []NetAsk{{Tool: "rm", Host: "h"}, {Tool: "ports", Host: "h", Ports: "x"}} {
		if s.Start(ctx, "c", x) == nil {
			t.Error(x)
		}
	}

	// It also stops when its window closes, and not when another does.
	if err := s.Start(ctx, "w", NetAsk{Tool: "ping", Host: "127.0.0.1"}); err != nil {
		t.Fatal(err)
	}
	s.WindowClosed(7)
	time.Sleep(200 * time.Millisecond)
	s.mu.Lock()
	if len(s.live) != 1 {
		t.Error("another window stopped it")
	}
	s.mu.Unlock()
	s.WindowClosed(0)
	end()

	// A ping without an end stops when GeekTerm closes.
	if err := s.Start(ctx, "d", NetAsk{Tool: "ping", Host: "127.0.0.1"}); err != nil {
		t.Fatal(err)
	}
	if s.Start(ctx, "d", NetAsk{Tool: "ping", Host: "127.0.0.1"}) == nil {
		t.Error("the same id twice")
	}
	time.Sleep(300 * time.Millisecond)
	s.Close()
	end()
	s.mu.Lock()
	if len(s.live) != 0 {
		t.Error("it still runs")
	}
	s.mu.Unlock()
	if s.Start(ctx, "late", NetAsk{Tool: "ping", Host: "127.0.0.1"}) == nil {
		t.Error("started after the end")
	}

	c.guard.saved = &savedLock{}
	if err := c.LockApp(); err != nil {
		t.Fatal(err)
	}
	if err := s.Start(ctx, "e", NetAsk{Tool: "ping", Host: "127.0.0.1"}); !errors.Is(err, errLocked) {
		t.Error(err)
	}
}
