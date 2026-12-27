package app

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/geekterm/geekterm/internal/nettools"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	netRuns = 8         // at the same time
	netTime = time.Hour // that a forgotten ping goes on
)

// NetService runs the network tools. They work from this computer, and not
// through the jump hosts or proxies of a session.
type NetService struct {
	c    *Core
	emit func(NetEvent)

	mu     sync.Mutex
	live   map[string]netRun
	closed bool
}

type netRun struct {
	stop   context.CancelFunc
	window uint
}

// NetAsk is what the window asks for.
type NetAsk struct {
	Tool   string `json:"tool"` // ping, trace or ports
	Host   string `json:"host"`
	Family string `json:"family"` // 4, 6 or ""
	Count  int    `json:"count"`
	Size   int    `json:"size"`
	Whole  bool   `json:"whole"`
	Ports  string `json:"ports"`
}

// NetEvent is one thing that a tool has found.
type NetEvent struct {
	ID    string         `json:"id"`
	Line  string         `json:"line"`
	Port  *nettools.Port `json:"port"`
	End   bool           `json:"end"`
	Error string         `json:"error"`
}

func NewNetService(c *Core) *NetService {
	return &NetService{c: c, live: map[string]netRun{}, emit: func(e NetEvent) {
		if a := application.Get(); a != nil {
			a.Event.Emit("net", e)
		}
	}}
}

// Start begins a tool and returns when it runs. The window chooses the id, so
// that it knows it before the first event.
func (s *NetService) Start(ctx context.Context, id string, ask NetAsk) error {
	if s.c.Locked() {
		return errLocked
	}
	if id == "" || len(id) > 64 {
		return errors.New("unknown request")
	}
	var ports []int
	var err error
	switch ask.Tool {
	case "ping", "trace":
	case "ports":
		if ports, err = nettools.ParsePorts(ask.Ports); err != nil {
			return err
		}
	default:
		return errors.New("unknown request")
	}
	window := uint(0)
	if w, ok := ctx.Value(application.WindowKey).(application.Window); ok {
		window = w.ID()
	}
	run, cancel := context.WithTimeout(context.Background(), netTime)
	s.mu.Lock()
	if s.closed || s.live[id].stop != nil || len(s.live) >= netRuns {
		s.mu.Unlock()
		cancel()
		return errors.New("too many are running; stop one first")
	}
	s.live[id] = netRun{cancel, window}
	s.mu.Unlock()
	go func() {
		err := s.run(run, id, ask, ports)
		cancel()
		s.mu.Lock()
		delete(s.live, id)
		s.mu.Unlock()
		e := NetEvent{ID: id, End: true}
		if err != nil && !errors.Is(err, context.Canceled) {
			e.Error = err.Error()
		}
		s.emit(e)
	}()
	return nil
}

func (s *NetService) run(ctx context.Context, id string, ask NetAsk, ports []int) error {
	a, err := nettools.Resolve(ctx, ask.Host, ask.Family)
	if ctx.Err() != nil {
		return nil
	}
	if err != nil {
		return err
	}
	if s.c.Locked() { // while the name was looked up
		return errLocked
	}
	line := func(l string) { s.emit(NetEvent{ID: id, Line: l}) }
	switch ask.Tool {
	case "ping":
		return nettools.Ping(ctx, a, nettools.Probe{Count: ask.Count, Size: ask.Size, Whole: ask.Whole}, line)
	case "trace":
		return nettools.Trace(ctx, a, line)
	}
	s.emit(NetEvent{ID: id, Line: a.String()})
	return nettools.CheckPorts(ctx, a, ports, func(p nettools.Port) { s.emit(NetEvent{ID: id, Port: &p}) })
}

// Stop ends one. That it has ended comes as an event.
func (s *NetService) Stop(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r := s.live[id]; r.stop != nil {
		r.stop()
	}
}

// WindowClosed ends what a window has started. Its page gets no time to do so.
func (s *NetService) WindowClosed(window uint) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.live {
		if r.window == window {
			r.stop()
		}
	}
}

// Close ends all, and waits a moment for the programs to go.
func (s *NetService) Close() {
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		s.mu.Lock()
		s.closed = true
		n := len(s.live)
		for _, r := range s.live {
			r.stop()
		}
		s.mu.Unlock()
		if n == 0 {
			return
		}
	}
}

func (s *NetService) Lookup(ctx context.Context, name, kind, server string) ([]nettools.Record, error) {
	if s.c.Locked() {
		return nil, errLocked
	}
	return nettools.Lookup(ctx, name, kind, server)
}

func (s *NetService) Subnet(text string, split int) (*nettools.Subnet, error) {
	return nettools.Calculate(text, split)
}
