package terminal

import (
	"context"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/sessions"
)

// device records what it gets and when, and may answer.
type device struct {
	mu   sync.Mutex
	got  strings.Builder
	at   []time.Time
	out  chan string
	echo func(string) string
}

func (d *device) Write(b []byte) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.got.Write(b)
	d.at = append(d.at, time.Now())
	if d.echo != nil {
		if s := d.echo(string(b)); s != "" {
			d.out <- s
		}
	}
	return len(b), nil
}
func (d *device) Read(b []byte) (int, error) {
	s, ok := <-d.out
	if !ok {
		return 0, io.EOF
	}
	return copy(b, s), nil
}
func (d *device) Close() error          { return nil }
func (d *device) Resize(int, int) error { return nil }
func (d *device) Wait() string          { return "" }
func (d *device) text() string          { d.mu.Lock(); defer d.mu.Unlock(); return d.got.String() }

func run(t *testing.T, d *device, eff sessions.Effective) *term {
	limit := promptWait
	if eff.PastePrompt == "#" {
		limit = 200 * time.Millisecond
	}
	d.out = make(chan string, 100)
	ctx, cancel := context.WithCancel(context.Background())
	x := &term{s: newStream(), ctx: ctx, cancel: cancel, conn: d, eff: eff, lastInput: time.Now(), promptWait: limit}
	x.log = newLogger("", &sessions.Session{}, eff)
	x.cond = sync.NewCond(&x.mu)
	go x.write(d)
	go x.pump(d)
	t.Cleanup(func() { cancel(); close(d.out); x.mu.Lock(); x.cond.Broadcast(); x.mu.Unlock() })
	return x
}

func wait(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("timeout: " + what)
		}
	}
}

func TestPasteWaitsForThePrompt(t *testing.T) {
	d := &device{}
	d.echo = func(s string) string {
		if s == "slow\r" {
			time.AfterFunc(300*time.Millisecond, func() { d.out <- "done\r\n\x1b[32msw1(config)#\x1b[0m " })
			return "slow\r\nworking 5#\r\n"
		}
		return s + "\nsw1#"
	}
	x := run(t, d, sessions.Effective{PastePrompt: "#>"})
	x.queue(chunk{b: []byte("a\rslow\rb\r"), paste: true})
	wait(t, "the paste", func() bool { return d.text() == "a\rslow\rb\r" })
	if gap := d.at[2].Sub(d.at[1]); gap < 300*time.Millisecond {
		t.Errorf("the line after the slow one came after %v", gap)
	}
}

func TestPasteStopsWithoutPrompt(t *testing.T) {
	d := &device{echo: func(s string) string { return s + "\nPassword: " }}
	x := run(t, d, sessions.Effective{PastePrompt: "#"})
	x.queue(chunk{b: []byte("enable\rshow run\r"), paste: true})
	time.Sleep(500 * time.Millisecond)
	if d.text() != "enable\r" {
		t.Errorf("%q", d.text())
	}
}

func TestSlowPasteCanBeStopped(t *testing.T) {
	d := &device{}
	x := run(t, d, sessions.Effective{CharDelayMs: 10, LineDelayMs: 200})
	x.queue(chunk{b: []byte("æb\rsecond\rthird\r"), paste: true})
	x.queue(chunk{b: []byte("another\r"), paste: true})
	wait(t, "the first line", func() bool { return d.text() == "æb\r" })
	if gap := d.at[1].Sub(d.at[0]); len(d.at) != 3 || gap < 10*time.Millisecond {
		t.Errorf("%d writes, %v", len(d.at), gap)
	}
	x.queue(chunk{b: []byte{3}})
	wait(t, "Ctrl+C", func() bool { return strings.HasSuffix(d.text(), "\x03") })
	time.Sleep(300 * time.Millisecond)
	if d.text() != "æb\r\x03" {
		t.Errorf("%q", d.text())
	}
	// In brackets the end must come even when stopped.
	x.queue(chunk{b: []byte("\x1b[200~one\rtwo\x1b[201~"), paste: true})
	wait(t, "one", func() bool { return strings.HasSuffix(d.text(), "one\r") })
	x.queue(chunk{b: []byte{27}})
	wait(t, "the end", func() bool { return strings.HasSuffix(d.text(), "one\r\x1b[201~\x1b") })
}

func TestAntiIdle(t *testing.T) {
	d := &device{}
	x := run(t, d, sessions.Effective{})
	set := func(half bool, line string) {
		x.mu.Lock()
		x.half, x.lastInput = half, time.Now().Add(-time.Hour)
		x.out.see([]byte("\r\n" + line))
		x.mu.Unlock()
	}
	set(false, "Password: ")
	go x.antiIdle(1, `\r`)
	time.Sleep(1200 * time.Millisecond)
	set(true, "sw1#rel")
	time.Sleep(1100 * time.Millisecond)
	if d.text() != "" {
		t.Fatalf("sent %q to a password prompt or a half written line", d.text())
	}
	set(false, "sw1#")
	wait(t, "the text", func() bool { return d.text() == "\r" })

	x.mu.Lock()
	defer x.mu.Unlock()
	for in, half := range map[string]bool{"a": true, "\x1b[A": true, "show\r": false, "\x03": false} {
		if x.half = !half; true {
			x.typed([]byte(in))
		}
		if x.half != half {
			t.Errorf("%q: half %v", in, x.half)
		}
	}
	for _, in := range []string{"\x1b[?1;2c", "\x1b[I", "\x1b[24;80R"} {
		if x.half = false; true {
			x.typed([]byte(in))
		}
		if x.half {
			t.Errorf("%q counts as typing", in)
		}
	}
}

func TestLogControlAndRemoteCommand(t *testing.T) {
	e, list := setup(t, 1)
	off := false
	list[0].Settings.LogEnabled = &off
	if err := e.Sessions.Save(context.Background(), list...); err != nil {
		t.Fatal(err)
	}
	c := &client{fakeStream: newStream(), ack: true}
	go e.Serve(c)
	defer c.cancel()
	c.ctl(map[string]any{"type": "open", "sessionId": list[0].ID, "cols": 80, "rows": 24})
	c.until(t, "connected", func(ev event) bool { return ev.State == "connected" })
	c.until(t, "the first prompt", func(event) bool { return strings.Contains(c.screen.String(), "sim# ") })
	c.ctl(map[string]any{"type": "log", "action": "on"})
	path := c.until(t, "the log", func(ev event) bool { return ev.Type == "log" && ev.State == "on" }).Text
	say := func(s string) {
		n := strings.Count(c.screen.String(), "sim# ")
		c.typed(s + "\r")
		c.until(t, s, func(event) bool { return strings.Count(c.screen.String(), "sim# ") > n })
	}
	say("seen")
	for _, a := range []string{"pause", "resume", "off"} {
		c.ctl(map[string]any{"type": "log", "action": a})
		c.until(t, a, func(ev event) bool {
			return ev.Type == "log" && ev.State == map[string]string{"pause": "paused", "resume": "on", "off": "off"}[a]
		})
		say("after-" + a)
	}
	b, _ := os.ReadFile(path)
	if s := string(b); !strings.Contains(s, "seen") || !strings.Contains(s, "after-resume") || strings.Contains(s, "after-pause") || strings.Contains(s, "after-off") {
		t.Errorf("%q", s)
	}

	list[0].Settings.RemoteCommand = "show version"
	if err := e.Sessions.Save(context.Background(), list...); err != nil {
		t.Fatal(err)
	}
	r := &client{fakeStream: newStream(), ack: true}
	go e.Serve(r)
	defer r.cancel()
	r.ctl(map[string]any{"type": "open", "sessionId": list[0].ID, "cols": 80, "rows": 24})
	r.until(t, "the end", func(ev event) bool { return ev.State == "closed" })
	if !strings.Contains(r.screen.String(), "ran show version") {
		t.Errorf("%q", r.screen.String())
	}
}

func TestCloseFinishesTheLogs(t *testing.T) {
	e, list := setup(t, 1)
	on, end := true, "the end"
	list[0].Settings.LogEnabled, list[0].Settings.LogFooter = &on, &end
	if err := e.Sessions.Save(context.Background(), list...); err != nil {
		t.Fatal(err)
	}
	c := &client{fakeStream: newStream(), ack: true}
	defer c.cancel()
	go e.Serve(c)
	c.ctl(map[string]any{"type": "open", "sessionId": list[0].ID, "cols": 80, "rows": 24})
	path := c.until(t, "the log", func(ev event) bool { return ev.Type == "log" }).Text
	e.Close(5 * time.Second)
	if b, _ := os.ReadFile(path); !strings.HasSuffix(string(b), "the end\r\n") {
		t.Errorf("%q", b)
	}
	late := newStream()
	defer late.cancel()
	e.Serve(late) // returns at once
}

func TestFilesOverTheTerminalsConnection(t *testing.T) {
	e, list := setup(t, 1)
	ended := make(chan string, 1)
	e.Ended = func(id string) { ended <- id }
	c := &client{fakeStream: newStream(), ack: true}
	go e.Serve(c)
	c.ctl(map[string]any{"type": "open", "sessionId": list[0].ID, "cols": 80, "rows": 24})
	id := c.until(t, "connected", func(ev event) bool { return ev.State == "connected" }).Term
	if cl, err := e.SSH(id); id == "" || err != nil || cl == nil {
		t.Fatalf("%q %v", id, err)
	}
	if p := e.Place(id); !strings.Contains(p, "SHA256:") || e.Place("") != "" {
		t.Errorf("the place does not name the server's key: %q", p)
	}
	if _, err := e.SSH(""); err == nil {
		t.Error("an empty name found a terminal")
	}
	c.cancel()
	if got := <-ended; got != id {
		t.Errorf("%q", got)
	}
}
