package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/geekterm/geekterm/internal/nettools"
	"github.com/geekterm/geekterm/internal/noc"
	"github.com/geekterm/geekterm/internal/terminal"
	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/crypto/ssh"
)

const (
	netRuns   = 8              // at the same time
	netTime   = time.Hour      // that a forgotten ping goes on
	watchTime = 24 * time.Hour // the same for what is looked at over a long time
)

// NetService runs the network tools. They work from this computer, unless the
// user has chosen the SSH connection of a terminal. That carries only TCP, so
// ping and traceroute are programs that are run on the server, and watching a
// host or the way to it is only done from here.
type NetService struct {
	c    *Core
	emit func(NetEvent)
	// Live is told when a window has begun (1) or ended (-1) something that can
	// go on for a day, which one is asked about before the window closes.
	Live func(window uint, by int) bool

	asks   *nettools.Registries
	making sync.Mutex // the list of makers is fetched once at a time

	mu      sync.Mutex
	makers  *nettools.Makers
	live    map[string]netRun
	closed  bool
	matcher *noc.Matcher
}

type netRun struct {
	stop   context.CancelFunc
	window uint
}

// NetAsk is what the window asks for.
type NetAsk struct {
	Tool   string `json:"tool"` // ping, trace, ports, plot, mtr or speed
	Host   string `json:"host"`
	Family string `json:"family"` // 4, 6 or ""
	Count  int    `json:"count"`
	Size   int    `json:"size"`
	Whole  bool   `json:"whole"`
	Ports  string `json:"ports"`
	// Through is the terminal whose server does it, or "".
	Through string `json:"through"`

	// For plot, which asks the host, and mtr, which asks every step to it.
	Every int  `json:"every"` // seconds
	Names bool `json:"names"`
	AS    bool `json:"as"`    // whose networks the steps are in, which another service is asked about
	Hops  int  `json:"hops"`  // the most steps; 0: as usual
	Times int  `json:"times"` // 0: until it is stopped

	// For speed, a test against an iperf3 server.
	Port    int    `json:"port"`
	Way     string `json:"way"` // up, down or both
	Seconds int    `json:"seconds"`
	Streams int    `json:"streams"`
	UDP     bool   `json:"udp"`
	Mbits   int    `json:"mbits"`
	Begin   bool   `json:"begin"` // iperf3 is started on the server that it goes through
}

// NetEvent is one thing that a tool has found.
type NetEvent struct {
	ID    string          `json:"id"`
	Line  string          `json:"line"`
	Port  *nettools.Port  `json:"port"`
	Echo  *nettools.Echo  `json:"echo"`
	Name  *nettools.Found `json:"name"`
	Speed *nettools.Speed `json:"speed"`
	End   bool            `json:"end"`
	Error string          `json:"error"`
}

// CLIAnalysisFinding contains only a redacted excerpt and bundled guidance.
type CLIAnalysisFinding struct {
	ID             string `json:"id"`
	Vendor         string `json:"vendor"`
	Platform       string `json:"platform"`
	Subsystem      string `json:"subsystem"`
	MessageID      string `json:"messageId"`
	EventClass     string `json:"eventClass"`
	FaultType      string `json:"faultType"`
	Meaning        string `json:"meaning"`
	Evidence       string `json:"evidence"`
	SafeNextCheck  string `json:"safeNextCheck"`
	PossibleCauses string `json:"possibleCauses"`
	Confidence     string `json:"confidence"`
	SourceTitle    string `json:"sourceTitle"`
	SourceURL      string `json:"sourceUrl"`
	// Line is where in a text that was checked, from 1.
	Line int `json:"line,omitempty"`
}

type CLIAnalysisEvent struct {
	Term    string             `json:"term"`
	Finding CLIAnalysisFinding `json:"finding"`
}

func NewNetService(c *Core) *NetService {
	matcher, _ := noc.New()
	s := &NetService{c: c, matcher: matcher, asks: nettools.NewRegistries(), live: map[string]netRun{}, emit: func(e NetEvent) {
		if a := application.Get(); a != nil {
			a.Event.Emit("net", e)
		}
	}}
	c.part("network", nil, s.stopAll)
	return s
}

// CLIAnalysis explicitly controls passive recognition of incoming terminal
// output. It never writes to the terminal or persists output.
func (s *NetService) CLIAnalysis(term, action string) error {
	if s.c.Locked() {
		return errLocked
	}
	if action != "enable" && action != "pause" && action != "resume" && action != "clear" && action != "disable" {
		return errors.New("unknown CLI analysis action")
	}
	if action == "enable" || action == "resume" {
		if err := s.c.on("diagnose"); err != nil {
			return err
		}
	}
	if action == "enable" && s.matcher == nil {
		return errors.New("the local signature catalogue could not be loaded")
	}
	var recentMu sync.Mutex
	recent := map[string]time.Time{}
	err := s.c.Engine.SetCLIAnalysis(term, action, func(line string) {
		// This map belongs to one enable call and is discarded on disable.
		for _, match := range s.matcher.MatchCLI(line) {
			now := time.Now()
			recentMu.Lock()
			last := recent[match.ID]
			if now.Sub(last) < 15*time.Second {
				recentMu.Unlock()
				continue
			}
			recent[match.ID] = now
			recentMu.Unlock()
			finding := cliAnalysisFinding(match, line)
			if a := application.Get(); a != nil {
				a.Event.Emit("cli-analysis", CLIAnalysisEvent{Term: term, Finding: finding})
			}
		}
	})
	if off := s.c.on("diagnose"); err == nil && off != nil { // turned off meanwhile
		_ = s.c.Engine.SetCLIAnalysis(term, "disable", nil)
		return off
	}
	return err
}

// checkedText is how much text is checked at once, as in the window.
const checkedText = 256 << 10

// CheckCLI looks for the messages of the licensed signatures in text that the
// user chose, once. Each kind of message is told of once, with the newest line
// that has it. The general patterns are left to the window, which has its own.
func (s *NetService) CheckCLI(ctx context.Context, text string) ([]CLIAnalysisFinding, error) {
	if s.c.Locked() {
		return nil, errLocked
	}
	if err := s.c.on("diagnose"); err != nil {
		return nil, err
	}
	if len(text) > 4*checkedText { // the window counts characters, and this bytes
		return nil, errors.New("the text is too long to check")
	}
	if s.matcher == nil {
		return nil, errors.New("the local signature catalogue could not be loaded")
	}
	found, at := []CLIAnalysisFinding{}, map[string]int{}
	n := 0
	for line := range strings.Lines(text) {
		n++
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		// The window has taken these out already, and nothing depends on that.
		if line = strings.TrimSpace(terminal.Printable(line)); line == "" {
			continue
		}
		for _, match := range s.matcher.Match(line) {
			x := cliAnalysisFinding(match, line)
			x.Line = n
			if i, old := at[match.ID]; old {
				found[i] = x
				continue
			}
			at[match.ID] = len(found)
			found = append(found, x)
		}
	}
	return found, nil
}

func cliAnalysisFinding(match noc.Signature, line string) CLIAnalysisFinding {
	return CLIAnalysisFinding{ID: match.ID, Vendor: match.Vendor, Platform: match.Platform, Subsystem: match.Subsystem, MessageID: match.MessageID, EventClass: match.EventClass, FaultType: match.FaultType, Meaning: match.Meaning, Evidence: noc.Sanitize(line), SafeNextCheck: match.SafeNextCheck, PossibleCauses: match.PossibleCauses, Confidence: match.Confidence, SourceTitle: match.SourceTitle, SourceURL: firstSourceURL(match.SourceURL)}
}

func firstSourceURL(s string) string {
	if i := strings.Index(s, ";"); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

// Start begins a tool and returns when it runs. The window chooses the id, so
// that it knows it before the first event.
func (s *NetService) Start(ctx context.Context, id string, ask NetAsk) error {
	if s.c.Locked() {
		return errLocked
	}
	if err := s.c.on("network"); err != nil {
		return err
	}
	if id == "" || len(id) > 64 {
		return errors.New("unknown request")
	}
	var ports []int
	var err error
	switch ask.Tool {
	case "ping", "trace", "speed":
	case "plot", "mtr":
		if ask.Through != "" {
			return errors.New("this can only be done from this computer")
		}
	case "ports":
		if ports, err = nettools.ParsePorts(ask.Ports); err != nil {
			return err
		}
	default:
		return errors.New("unknown request")
	}
	far, err := s.through(ask.Through)
	if err != nil {
		return err
	}
	window := uint(0)
	if w, ok := ctx.Value(application.WindowKey).(application.Window); ok {
		window = w.ID()
	}
	most := netTime
	if ask.Tool == "plot" || ask.Tool == "mtr" {
		most = watchTime
	}
	run, cancel := context.WithTimeout(context.Background(), most)
	s.mu.Lock()
	if s.closed || s.live[id].stop != nil || len(s.live) >= netRuns {
		s.mu.Unlock()
		cancel()
		return errors.New("too many are running; stop one first")
	}
	if err := s.c.on("network"); err != nil { // stopAll waits for the same lock
		s.mu.Unlock()
		cancel()
		return err
	}
	s.live[id] = netRun{cancel, window}
	s.mu.Unlock()
	told := most == watchTime && s.Live != nil && s.Live(window, 1)
	go func() {
		err := s.run(run, id, ask, ports, far)
		cancel()
		s.mu.Lock()
		delete(s.live, id)
		s.mu.Unlock()
		if told { // before the end is told, as the next one may start at once
			s.Live(window, -1)
		}
		e := NetEvent{ID: id, End: true}
		if err != nil && !errors.Is(err, context.Canceled) {
			e.Error = err.Error()
		}
		s.emit(e)
	}()
	return nil
}

// through is nil for this computer.
func (s *NetService) through(term string) (*ssh.Client, error) {
	if term == "" {
		return nil, nil
	}
	return s.c.Engine.SSH(term)
}

// answers asks the server for a sign of life. Any reply is one.
func answers(cl *ssh.Client) func(context.Context) bool {
	return func(ctx context.Context) bool {
		got := make(chan error, 1)
		go func() {
			_, _, err := cl.SendRequest("keepalive@openssh.com", true, nil)
			got <- err
		}()
		ctx, stop := context.WithTimeout(ctx, 5*time.Second)
		defer stop()
		select {
		case err := <-got:
			return err == nil
		case <-ctx.Done():
			return false
		}
	}
}

func (s *NetService) run(ctx context.Context, id string, ask NetAsk, ports []int, far *ssh.Client) error {
	port := func(p nettools.Port) { s.emit(NetEvent{ID: id, Port: &p}) }
	line := func(l string) { s.emit(NetEvent{ID: id, Line: l}) }
	if ask.Tool == "speed" {
		return s.speed(ctx, ask, far, line, func(x nettools.Speed) { s.emit(NetEvent{ID: id, Speed: &x}) })
	}
	if far != nil && ask.Tool != "ports" {
		return nettools.Far(ctx, far, ask.Tool, ask.Host, nettools.Probe{Count: ask.Count, Size: ask.Size, Whole: ask.Whole}, line)
	}
	if far != nil {
		host := strings.Trim(strings.TrimSpace(ask.Host), "[]")
		if host == "" {
			return errors.New("write a host name or an address")
		}
		s.emit(NetEvent{ID: id, Line: host})
		return nettools.CheckPortsThrough(ctx, far.DialContext, answers(far), host, ports, port)
	}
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
	switch ask.Tool {
	case "ping":
		return nettools.Ping(ctx, a, nettools.Probe{Count: ask.Count, Size: ask.Size, Whole: ask.Whole}, line)
	case "trace":
		return nettools.Trace(ctx, a, line)
	case "plot", "mtr":
		line(a.String())
		w := nettools.Watching{Every: time.Duration(ask.Every) * time.Second, Route: ask.Tool == "mtr", Names: ask.Names, AS: ask.AS, Size: ask.Size, Hops: ask.Hops, Times: ask.Times}
		return nettools.Watch(ctx, a, w, func(e nettools.Echo) { s.emit(NetEvent{ID: id, Echo: &e}) },
			func(x nettools.Found) { s.emit(NetEvent{ID: id, Name: &x}) })
	}
	s.emit(NetEvent{ID: id, Line: a.String()})
	return nettools.CheckPorts(ctx, a, ports, port)
}

// speed tests one way or both, one after the other.
func (s *NetService) speed(ctx context.Context, ask NetAsk, far *ssh.Client, line func(string), tell func(nettools.Speed)) error {
	x := nettools.SpeedTest{Host: ask.Host, Port: ask.Port, Seconds: ask.Seconds, Streams: ask.Streams, UDP: ask.UDP, Mbits: ask.Mbits}
	var dial nettools.Dial
	if far != nil {
		if ask.UDP {
			return nettools.ErrNoUDP
		}
		dial = far.DialContext
	} else {
		if ask.Begin {
			return errors.New("unknown request")
		}
		a, err := nettools.Resolve(ctx, ask.Host, ask.Family)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			return err
		}
		x.Host = a.String()
	}
	if ask.Begin {
		port, stop, err := nettools.FarIperf(ctx, far, line)
		if err != nil {
			return err
		}
		defer stop()
		x.Host, x.Port = "127.0.0.1", port
	}
	for _, back := range []bool{false, true} {
		if ask.Way == "up" && back || ask.Way == "down" && !back {
			continue
		}
		if ctx.Err() != nil {
			return nil
		}
		if s.c.Locked() { // while the name was looked up, or the first was measured
			return errLocked
		}
		x.Back = back
		if err := nettools.MeasureSpeed(ctx, dial, x, tell); err != nil {
			return err
		}
	}
	return nil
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

func (s *NetService) stopAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.live {
		r.stop()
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

func (s *NetService) Lookup(ctx context.Context, name, kind, server, through string) ([]nettools.Record, error) {
	if s.c.Locked() {
		return nil, errLocked
	}
	if err := s.c.on("network"); err != nil {
		return nil, err
	}
	far, err := s.through(through)
	if err != nil {
		return nil, err
	}
	var dial nettools.Dial
	if far != nil {
		dial = far.DialContext
	}
	return nettools.Lookup(ctx, dial, name, kind, server)
}

func (s *NetService) Subnet(text string, split int) (*nettools.Subnet, error) {
	return nettools.Calculate(text, split)
}

// PlanSubnets allocates requested host counts from one IPv4 or IPv6 pool.
func (s *NetService) PlanSubnets(network, counts string) ([]nettools.Allocation, error) {
	return nettools.Plan(network, counts)
}

// list is made late, as the folder is not known from the start.
func (s *NetService) list() *nettools.Makers {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.makers == nil {
		s.makers = nettools.NewMakers(s.c.Dir)
	}
	return s.makers
}

// Owner tells who an address, an AS number or a MAC address belongs to. A public
// address or number is sent to the internet registry that has it.
func (s *NetService) Owner(ctx context.Context, text string) (*nettools.Owner, error) {
	if s.c.Locked() {
		return nil, errLocked
	}
	if err := s.c.on("network"); err != nil {
		return nil, err
	}
	return s.asks.Owner(ctx, text, s.list())
}

// Makers is the day the list of makers was fetched, or "".
func (s *NetService) Makers() string { return s.list().Fetched() }

// FetchMakers gets the list of makers from IEEE. Nothing is sent but the request.
func (s *NetService) FetchMakers(ctx context.Context) (string, error) {
	if s.c.Locked() {
		return "", errLocked
	}
	if err := s.c.on("network"); err != nil {
		return "", err
	}
	if !s.making.TryLock() {
		return "", errors.New("the list is being fetched already")
	}
	defer s.making.Unlock()
	if err := s.list().Fetch(ctx); err != nil {
		return "", err
	}
	return s.list().Fetched(), nil
}
