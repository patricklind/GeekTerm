package app

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/sessions"
	"github.com/zalando/go-keyring"
)

func turnOff(t *testing.T, s *SystemService, names ...string) error {
	t.Helper()
	b, _ := json.Marshal(append([]string{}, names...))
	done := make(chan error, 1)
	go func() { done <- s.ChangePreferences(context.Background(), map[string]json.RawMessage{"off": b}) }()
	select {
	case err := <-done:
		return err
	case <-time.After(20 * time.Second):
		t.Fatal("turning functions off hangs")
		return nil
	}
}

func TestWhatIsOffDoesNotStart(t *testing.T) {
	ctx, c := context.Background(), core(t)
	sys, files, scripts, cfg := NewSystemService(c), NewFileService(c), NewScriptService(c), NewConfigService(c)
	modem, tftp, netw, inv := NewModemService(c, files), NewTftpService(c, files), NewNetService(c), NewInventoryService(c)
	x, err := scripts.Save(ctx, Script{Name: "a", Source: "print(1)"}, "")
	if err != nil {
		t.Fatal(err)
	}
	only := func(_ any, err error) error { return err }
	starts := map[string][]func() error{
		"files": {
			func() error { return only(files.List(ctx, "t", "/", "", "")) },
			func() error { return only(files.Download(ctx, "t", "/", []string{"a"})) },
			func() error { return files.Resume("t", "x") },
			func() error { return files.UploadNew(ctx, "t", "/", "x") },
			func() error { return files.Delete(ctx, "t", "/", []string{"a"}) },
		},
		"modem":   {func() error { return only(modem.Text(ctx)) }, func() error { return modem.usable("t") }},
		"tftp":    {func() error { return tftp.Start(ctx, 6969, privateNets, false) }},
		"scripts": {func() error { return only(scripts.Start(ctx, x.ID, []string{"t"})) }, func() error { return scripts.Record("t") }},
		"configs": {func() error {
			if e := cfg.Take([]string{"t"})["t"]; e != "" {
				return errors.New(e)
			}
			return nil
		}, func() error {
			if e := cfg.SendChange(ctx, []ChangeTo{{Term: "t", Kind: "ios", Prompt: "sw1#"}}, "hostname x", false, true)["t"]; e != "" {
				return errors.New(e)
			}
			return nil
		}},
		"network": {
			func() error { return netw.Start(ctx, "a", NetAsk{Tool: "ports", Host: "127.0.0.1", Ports: "1"}) },
			func() error { return only(netw.FetchMakers(ctx)) },
		},
		"diagnose":  {func() error { return netw.CLIAnalysis("t", "enable") }, func() error { return netw.CLIAnalysis("t", "resume") }, func() error { return only(netw.CheckCLI(ctx, "x")) }},
		"inventory": {func() error { return only(inv.Fetch(ctx, "x", "")) }, func() error { return only(inv.Import(ctx, "x", InventoryChoices{})) }},
	}
	for name, all := range starts {
		if err := turnOff(t, sys, name); err != nil {
			t.Fatal(name, err)
		}
		for i, f := range all {
			if err := f(); err == nil || err.Error() != errOff.Error() {
				t.Errorf("%s %d: %v", name, i, err)
			}
		}
		if err := turnOff(t, sys); err != nil {
			t.Fatal(err)
		}
		if name == "network" { // it would go out to the internet
			continue
		}
		for i, f := range all {
			if name == "modem" && i == 0 || name == "files" && i == 1 {
				continue // it opens a dialog
			}
			if err := f(); err != nil && err.Error() == errOff.Error() {
				t.Errorf("%s %d is still off", name, i)
			}
		}
	}
	// What needs another function goes with it.
	if err := turnOff(t, sys, "configs", "network"); err != nil {
		t.Fatal(err)
	}
	if !c.Off("schedules") || !c.Off("diagnose") || c.Off("scripts") || c.Off("") {
		t.Error("the wrong ones are off")
	}
	// Nothing is deleted, and the kinds of equipment are still known.
	if l, err := scripts.List(ctx); err != nil || len(l) != 1 {
		t.Error(l, err)
	}
	if netw.CLIAnalysis("t", "disable") == errOff {
		t.Error("what runs cannot be stopped")
	}
}

func TestOffIsKept(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	c, err := NewCore(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	s := NewSystemService(c)
	if p, err := s.Preferences(ctx); err != nil || p.Off == nil || len(p.Off) != 0 {
		t.Fatal("all are on from the start", p.Off, err)
	}
	// One that this version does not know is kept: it would be on again otherwise.
	if err := turnOff(t, s, "tftp", "from-later"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{`["A b"]`, `[""]`, `"tftp"`} {
		if s.ChangePreferences(ctx, map[string]json.RawMessage{"off": json.RawMessage(bad)}) == nil {
			t.Error("took", bad)
		}
	}
	if err := s.ChangePreferences(ctx, map[string]json.RawMessage{"fontSize": json.RawMessage("15")}); err != nil {
		t.Fatal(err)
	}
	c.Close()
	c, err = NewCore(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if p := c.prefs.Load(); !slices.Equal(p.Off, []string{"tftp", "from-later"}) || p.FontSize != 15 || !c.Off("tftp") {
		t.Error(p.Off)
	}
	if !slices.Contains(ownPreferences, "off") {
		t.Error("another computer would be changed too")
	}
}

func TestTurningOffWhatRuns(t *testing.T) {
	ctx, c := context.Background(), core(t)
	s, f := NewSystemService(c), NewTftpService(c, NewFileService(c))
	f.emit = func(string, any) {}
	if err := f.choose(ctx, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	var err error
	for range 10 { // another program can take the port in between
		var p net.PacketConn
		if p, err = net.ListenPacket("udp", ":0"); err != nil {
			t.Fatal(err)
		}
		port := p.LocalAddr().(*net.UDPAddr).Port
		p.Close()
		if err = f.Start(ctx, port, privateNets, false); err == nil {
			break
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := turnOff(t, s, "tftp"); err != nil {
		t.Fatal(err)
	}
	if f.State(ctx).On {
		t.Error("the server still runs")
	}

	// What would leave something half done is not broken off, and nothing is
	// changed then, not even the other choices.
	kind := "ios"
	sw := newSwitch(t, "sw1", false, 0)
	x := &sessions.Session{Name: "sw1", Protocol: sessions.ProtocolTCP, Host: "127.0.0.1", Settings: sessions.Settings{Port: &sw.port, AllowPlaintext: true, DeviceKind: &kind}}
	if err := c.Sessions.Save(ctx, x); err != nil {
		t.Fatal(err)
	}
	live, end := context.WithCancel(ctx)
	defer end()
	w := &tube{ctx: live, in: make(chan []byte, 10), term: make(chan string, 1)}
	open, _ := json.Marshal(map[string]any{"type": "open", "sessionId": x.ID, "cols": 80, "rows": 24})
	w.in <- append([]byte{1}, open...)
	go c.Engine.Serve(w)
	term := <-w.term
	held := func() {
		t.Helper()
		if err := turnOff(t, s, "scripts", "scratchpad"); err != inUse["scripts"] {
			t.Error(err)
		}
		if c.Off("scripts") || c.Off("scratchpad") {
			t.Error("it is off all the same")
		}
		if err := turnOff(t, s, "configs", "network"); err != nil {
			t.Error("a script is in the way of something else:", err)
		}
		if err := turnOff(t, s); err != nil {
			t.Error(err)
		}
	}
	run, err := c.Scripts.Start(term, "slow", "sleep(60)")
	if err != nil {
		t.Fatal(err)
	}
	held()
	c.Scripts.Stop(run)
	for end := time.Now().Add(10 * time.Second); c.busy("scripts"); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("it does not stop")
		}
	}
	if err := c.Engine.Record(term); err != nil {
		t.Fatal(err)
	}
	held()
	if _, err := c.Engine.StopRecording(term); err != nil {
		t.Fatal(err)
	}
	if err := turnOff(t, s, "scripts"); err != nil {
		t.Error(err)
	}
}

func TestSchedulesThatAreOff(t *testing.T) {
	keyring.MockInit()
	ctx, c := context.Background(), core(t)
	s, sys := NewConfigService(c), NewSystemService(c)
	kind := "ios"
	sw := newSwitch(t, "sw1", false, 0)
	x := &sessions.Session{Name: "sw1", Protocol: sessions.ProtocolTCP, Host: "127.0.0.1", Settings: sessions.Settings{Port: &sw.port, AllowPlaintext: true, DeviceKind: &kind}}
	if err := c.Sessions.Save(ctx, x); err != nil {
		t.Fatal(err)
	}
	// It was due a minute ago, and is made up for if it can be.
	due := Schedule{ID: "s", Name: "Night", On: true, Late: true, At: wall().Add(-time.Minute).Format("15:04"), Days: []int{0, 1, 2, 3, 4, 5, 6}, Sessions: []string{x.ID}, Since: wall().Add(-48 * time.Hour).Unix()}
	put := func() {
		t.Helper()
		if err := sys.put(ctx, schedulesKey, []Schedule{due}); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"schedules", "configs"} {
		if err := turnOff(t, sys, name); err != nil {
			t.Fatal(err)
		}
		put()
		c.lookAtSchedules(wall())
		if err := s.RunSchedule(ctx, "s"); err != errOff {
			t.Error(err)
		}
		if err := turnOff(t, sys); err != nil {
			t.Fatal(err)
		}
		c.lookAtSchedules(wall())
		time.Sleep(200 * time.Millisecond)
		if got := sw.all(); got != "" {
			t.Fatal("equipment was contacted because a function was turned on: ", got)
		}
	}
	// It is a good test only if it would have run.
	put()
	c.lookAtSchedules(wall())
	for end := time.Now().Add(20 * time.Second); !strings.Contains(sw.all(), "show running-config"); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("it never runs")
		}
	}
}

func TestTurningOffDuringASchedule(t *testing.T) {
	keyring.MockInit()
	ctx, c := context.Background(), core(t)
	s, sys := NewConfigService(c), NewSystemService(c)
	kind := "ios"
	sw := newSwitch(t, "sw1", false, 100*time.Millisecond)
	x := &sessions.Session{Name: "sw1", Protocol: sessions.ProtocolTCP, Host: "127.0.0.1", Settings: sessions.Settings{Port: &sw.port, AllowPlaintext: true, DeviceKind: &kind}}
	if err := c.Sessions.Save(ctx, x); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveSchedule(ctx, Schedule{Name: "Night", At: "02:00", Days: []int{1}, Sessions: []string{x.ID}}, Schedule{}); err != nil {
		t.Fatal(err)
	}
	l, err := s.Schedules(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// The lists and the runs have a lock each, taken in both orders if this is wrong.
	for i := range 8 {
		if err := s.RunSchedule(ctx, l[0].ID); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Duration(i) * 30 * time.Millisecond)
		if err := turnOff(t, sys, "schedules"); err != nil {
			t.Fatal(err)
		}
		for end := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			if l, _ := s.Schedules(ctx); !l[0].Running {
				break
			}
			if time.Now().After(end) {
				t.Fatal("the run goes on")
			}
		}
		if err := turnOff(t, sys); err != nil {
			t.Fatal(err)
		}
	}
}
