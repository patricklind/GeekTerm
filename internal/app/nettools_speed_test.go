package app

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/nettools"
	"github.com/zalando/go-keyring"
)

// tool runs one of the network tools to its end.
func (x *lab) tool(ask NetAsk) (all []NetEvent, err string) {
	x.t.Helper()
	s, events := NewNetService(x.c), make(chan NetEvent, 1000)
	defer s.Close()
	s.emit = func(e NetEvent) { events <- e }
	if err := s.Start(x.ctx, "a", ask); err != nil {
		return nil, err.Error()
	}
	for {
		select {
		case e := <-events:
			if e.End {
				return all, e.Error
			}
			all = append(all, e)
		case <-time.After(30 * time.Second):
			x.t.Fatal("no end")
		}
	}
}

func results(all []NetEvent) (done []nettools.Speed) {
	for _, e := range all {
		if e.Speed != nil && e.Speed.Done {
			done = append(done, *e.Speed)
		}
	}
	return
}

func TestWatchingAHost(t *testing.T) {
	keyring.MockInit()
	x := newQuiet(t)
	s, events := NewNetService(x.c), make(chan NetEvent, 1000)
	defer s.Close()
	s.emit = func(e NetEvent) { events <- e }
	var live, most atomic.Int32 // what one is asked about before a window closes
	s.Live = func(_ uint, by int) bool { most.Store(max(most.Load(), live.Add(int32(by)))); return true }
	defer func() {
		if s.Close(); most.Load() != 1 || live.Load() != 0 {
			t.Error("live", most.Load(), live.Load())
		}
	}()
	for _, ask := range []NetAsk{{Tool: "plot", Host: "127.0.0.1", Every: 1}, {Tool: "mtr", Host: "127.0.0.1", Every: 1}} {
		if err := s.Start(x.ctx, ask.Tool, ask); err != nil {
			t.Fatal(err)
		}
		n := 0
		for end := false; !end; {
			select {
			case e := <-events:
				if end = e.End; e.Error != "" {
					t.Error(e.Error)
				}
				if e.Echo != nil {
					if n++; e.Echo.State != "answer" || e.Echo.From != "127.0.0.1" || (e.Echo.Hop == 1) != (ask.Tool == "mtr") {
						t.Errorf("%+v", *e.Echo)
					}
					s.Stop(ask.Tool)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("no end")
			}
		}
		if n == 0 {
			t.Error("no answer", ask.Tool)
		}
	}
	// Never from here when a server was chosen, and only with a pace that is fair.
	for _, ask := range []NetAsk{{Tool: "mtr", Host: "127.0.0.1", Every: 1, Through: "gone"}, {Tool: "plot", Host: "127.0.0.1", Every: 1, Through: "gone"}} {
		if s.Start(x.ctx, "x", ask) == nil {
			t.Error("started", ask)
		}
	}
	if _, err := x.tool(NetAsk{Tool: "plot", Host: "127.0.0.1"}); !strings.Contains(err, "1 to 60 seconds") {
		t.Error(err)
	}
}

func TestSpeedIsAskedForRightly(t *testing.T) {
	keyring.MockInit()
	x := newQuiet(t)
	for _, c := range []struct {
		ask  NetAsk
		want string
	}{
		{NetAsk{Tool: "speed", Host: "127.0.0.1", Begin: true}, "unknown request"},
		{NetAsk{Tool: "speed", Host: "", Port: 5201, Seconds: 1, Streams: 1}, "write a host name"},
		{NetAsk{Tool: "speed", Host: "127.0.0.1", Port: 0, Seconds: 1, Streams: 1}, "port must be"},
		{NetAsk{Tool: "speed", Host: "127.0.0.1", Port: 5201, Seconds: 1, Streams: 1, Through: "gone"}, "not connected"},
	} {
		if _, err := x.tool(c.ask); !strings.Contains(err, c.want) {
			t.Errorf("%+v: %s", c.ask, err)
		}
	}
}

func TestLabSpeed(t *testing.T) {
	x := newLab(t)
	at := x.open(x.jump)
	// Straight to a server that runs already, one way and both, TCP and UDP.
	for _, c := range []struct {
		name string
		ask  NetAsk
		n    int
	}{
		{"direct, both ways", NetAsk{Host: "127.0.0.1", Port: 22027, Way: "both"}, 2},
		{"direct, UDP", NetAsk{Host: "127.0.0.1", Port: 22027, Way: "both", UDP: true, Mbits: 10}, 2},
		{"through SSH, to one behind it", NetAsk{Host: "inner", Port: 5201, Way: "both", Through: at.term}, 2},
		{"through SSH, and started there", NetAsk{Begin: true, Way: "both", Through: at.term}, 2},
		{"through SSH, four at a time", NetAsk{Begin: true, Way: "down", Streams: 4, Through: at.term}, 1},
	} {
		c.ask.Tool, c.ask.Seconds, c.ask.Streams = "speed", 2, max(1, c.ask.Streams)
		all, err := x.tool(c.ask)
		got := results(all)
		t.Logf("%s: %+v", c.name, got)
		if err != "" || len(got) != c.n {
			t.Fatal(c.name, err, got)
		}
		for _, s := range got {
			if s.Bytes == 0 || s.Bits == 0 {
				t.Error(c.name, s)
			}
		}
	}
	if got := at.run("sleep 1; pgrep -fc 'iperf3 -s -B' || true"); strings.TrimSpace(got) != "0" {
		t.Errorf("iperf3 still runs on the server: %q", got)
	}
	for _, c := range []struct {
		ask  NetAsk
		want string
	}{
		{NetAsk{Host: "inner", Port: 5201, Through: at.term, UDP: true, Mbits: 1}, "only carries TCP"},
		{NetAsk{Host: "inner", Port: 23, Through: at.term}, "cannot be reached"},
		{NetAsk{Host: "inner", Port: 22, Through: at.term}, "not as iperf3 does"},
	} {
		c.ask.Tool, c.ask.Seconds, c.ask.Streams, c.ask.Way = "speed", 1, 1, "up"
		if all, err := x.tool(c.ask); !strings.Contains(err, c.want) || len(results(all)) > 0 {
			t.Errorf("%+v: %s", c.ask, err)
		}
	}
	// The name is not known here. What that is called depends on the DNS server.
	if all, err := x.tool(NetAsk{Tool: "speed", Host: "inner", Port: 5201, Way: "up", Seconds: 1, Streams: 1}); len(results(all)) > 0 || !strings.Contains(err, "nothing was found for inner") && !strings.Contains(err, "the DNS server could not answer") {
		t.Error(err)
	}
	// A server without iperf3, and stopping in the middle.
	small := x.open(x.session("small", "ssh", "127.0.0.1", 22024, nil))
	if _, err := x.tool(NetAsk{Tool: "speed", Begin: true, Way: "up", Seconds: 1, Streams: 1, Through: small.term}); !strings.Contains(err, "not installed") {
		t.Error(err)
	}
	s, events := NewNetService(x.c), make(chan NetEvent, 1000)
	defer s.Close()
	s.emit = func(e NetEvent) { events <- e }
	if err := s.Start(context.Background(), "s", NetAsk{Tool: "speed", Begin: true, Way: "both", Seconds: 60, Streams: 1, Through: at.term}); err != nil {
		t.Fatal(err)
	}
	for end := false; !end; {
		select {
		case e := <-events:
			if e.Speed != nil {
				s.Stop("s")
			}
			if end = e.End; e.Error != "" {
				t.Error(e.Error)
			}
		case <-time.After(20 * time.Second):
			t.Fatal("it did not stop")
		}
	}
	if got := at.run("sleep 1; pgrep -fc 'iperf3 -s -B' || true"); strings.TrimSpace(got) != "0" {
		t.Errorf("iperf3 still runs on the server after it was stopped: %q", got)
	}
}
