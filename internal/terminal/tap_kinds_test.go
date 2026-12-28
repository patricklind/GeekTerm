package terminal

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/testssh"
)

type heard struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (h *heard) add(b byte) { h.mu.Lock(); h.b.WriteByte(b); h.mu.Unlock() }
func (h *heard) String() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.b.String()
}

// attachTo starts a script's hold on a made-up device.
func attachTo(t *testing.T, talk func(net.Conn)) (*client, *Tap) {
	t.Helper()
	port, _ := switchd(t, func(c net.Conn, _ func() string) { talk(c) })
	e, _ := setup(t, 0)
	list, _ := e.Profiles.List(context.Background())
	s := session(t, e, port)
	s.Settings.CredentialID = &list[0].ID
	if err := e.Sessions.Save(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	c, done := e.start(s.ID)
	t.Cleanup(func() { c.cancel(); <-done })
	id := c.until(t, "connected", func(ev event) bool { return ev.State == "connected" }).Term
	go func() {
		for {
			select {
			case b := <-c.out:
				if b[0] == frameData {
					go c.ctl(map[string]any{"type": "ack", "bytes": len(b) - 1})
				}
			case <-c.ctx.Done():
				return
			}
		}
	}()
	p, err := e.Attach(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	// What the equipment begins with must not be taken for an answer.
	if err := p.until(2*time.Second, func() bool { return p.t.out.lines > 0 }); err != nil {
		t.Fatal(err)
	}
	return c, p
}

// echoes is a device that repeats what is typed, and answers each line after a while.
func echoes(prompt string, lag time.Duration, h *heard, answer func(cmd string) string) func(net.Conn) {
	return func(c net.Conn) {
		fmt.Fprint(c, "\r\n"+prompt)
		line, b, mute := "", make([]byte, 1), false
		for {
			if _, err := c.Read(b); err != nil {
				return
			}
			h.add(b[0])
			if b[0] != '\r' {
				line += string(b)
				if !mute {
					c.Write(b)
				}
				continue
			}
			time.Sleep(lag)
			s := answer(line)
			line, mute = "", strings.HasSuffix(s, "assword: ")
			fmt.Fprint(c, s)
		}
	}
}

func TestRunOnKinds(t *testing.T) {
	tail := "answer\r\n"
	for name, c := range map[string]struct {
		prompt, answer, want string
	}{
		"a title that does not end": {"sw1>", "\x1b]x\r\nimportant\r\nsw1>", "important"},
		"another kind of brackets":  {"<HUAWEI>", "\r\nEnter system view.\r\n[HUAWEI]", "Enter system view."},
		"changes not committed":     {"[~HUAWEI]", "\r\n[*HUAWEI]", ""},
		"a new name":                {"sw1(config)#", "\r\ncore(config)#", ""},
		"a log after the prompt":    {"sw1#", "\r\n" + tail + "sw1#\r\n*Mar  1 %SYS-5-CONFIG_I: Configured\r\n", "answer"},
		"a log after a new prompt":  {"sw1(config)#", "\r\nsw1#\r\n*Mar  1 %SYS-5-CONFIG_I: Configured\r\n", ""},
		"a menu named secret":       {"[a@MikroTik] /ppp secret>", "\r\n" + tail + "[a@MikroTik] /ppp secret>", "answer"},
		"a word in the name":        {"token-sw1>", "\r\n" + tail + "token-sw1>", "answer"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, p := attachTo(t, echoes(c.prompt, 0, &heard{}, func(cmd string) string {
				if cmd == "" {
					return "\r\n" + c.prompt
				}
				return c.answer
			}))
			for range 2 { // the second one finds the prompt again
				if got, err := p.Run("show x", 8*time.Second); err != nil || got != c.want {
					t.Fatalf("%q %v", got, err)
				}
			}
		})
	}
}

// A slow device writes a log and its prompt just after a command is sent. What
// comes back must still belong to that command.
func TestRunKeepsAnswersApart(t *testing.T) {
	t.Parallel()
	_, p := attachTo(t, func(c net.Conn) {
		fmt.Fprint(c, "\r\nsw1#")
		b, first := make([]byte, 100), true
		for {
			n, err := c.Read(b)
			if err != nil {
				return
			}
			cmd := strings.TrimSpace(string(b[:n]))
			if first {
				fmt.Fprint(c, "\r\n%LINK-3-UPDOWN: Interface Gi1, changed state to up\r\nsw1#")
				first = false
			}
			time.Sleep(150 * time.Millisecond)
			fmt.Fprintf(c, "%s\r\nanswer to %s\r\nsw1#", cmd, cmd)
		}
	})
	for _, cmd := range []string{"show one", "show two", "show three"} {
		if got, err := p.Run(cmd, 5*time.Second); err != nil || got != "answer to "+cmd {
			t.Errorf("%s: %q %v", cmd, got, err)
		}
	}
}

func TestRunTooLong(t *testing.T) {
	t.Parallel()
	big := strings.Repeat(strings.Repeat("0123456789abcde ", 4)+"\r\n", 80000)
	_, p := attachTo(t, echoes("sw1>", 0, &heard{}, func(string) string { return "\r\nFIRST\r\n" + big + "sw1>" }))
	if got, err := p.Run("show tech", 30*time.Second); !errors.Is(err, errLost) {
		t.Errorf("%d bytes and %v", len(got), err)
	}
}

func enable(lag time.Duration, h *heard) func(net.Conn) {
	prompt, ask := "sw1>", false
	return echoes(prompt, lag, h, func(cmd string) string {
		switch {
		case ask:
			ask, prompt = false, "sw1#"
			return "\r\n" + prompt
		case cmd == "enable":
			ask = true
			return "\r\nPassword: "
		}
		return "\r\n% Unknown " + cmd + "\r\n" + prompt
	})
}

func TestPasswordOnce(t *testing.T) {
	t.Parallel()
	h := &heard{}
	_, p := attachTo(t, enable(100*time.Millisecond, h))
	if err := errors.Join(p.Send("enable\n"), p.SendPassword(5*time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := p.SendPassword(400 * time.Millisecond); !errors.Is(err, ErrLate) {
		t.Error("the same question was answered twice", err)
	}
	if got, err := p.Run("show x", 5*time.Second); err != nil || got != "% Unknown show x" {
		t.Errorf("%q %v", got, err)
	}
	if n := strings.Count(h.String(), "s3cret-value"); n != 1 {
		t.Errorf("sent %d times", n)
	}
}

func TestPasswordOnlyToAQuestion(t *testing.T) {
	t.Parallel()
	h := &heard{}
	_, p := attachTo(t, echoes("fw> ", 200*time.Millisecond, h, func(string) string { return "\r\nerror: password policy\r\nfw> " }))
	if err := p.Send("set root-authentication plain-text-password\n"); err != nil {
		t.Fatal(err)
	}
	if err := p.SendPassword(time.Second); !errors.Is(err, ErrLate) || strings.Contains(h.String(), "s3cret") {
		t.Errorf("%v; %q", err, h)
	}
	for s, want := range map[string]bool{"Password:": true, "admin@10.0.0.1's password:": true, "[sudo] password for bob:": true, "Enter PASSCODE:": true, "Enter a password:": true, "Passwort:": true, "Contraseña:": true, "Password": true,
		"username x password": false, "service password-encryption": false, "password-sw1:": false} {
		if asksPassword.MatchString(s) != want {
			t.Errorf("%q: %v", s, !want)
		}
	}
}

// Every line of a text is held back from a question for a password.
func TestSendStopsAtPassword(t *testing.T) {
	t.Parallel()
	h := &heard{}
	_, p := attachTo(t, enable(100*time.Millisecond, h))
	if err := p.Send("enable\nhunter2\n"); !errors.Is(err, errSecret) || strings.Contains(h.String(), "hunter") {
		t.Errorf("%v; %q", err, h)
	}
}

func TestAttachHalfLine(t *testing.T) {
	t.Parallel()
	c, p := attachTo(t, echoes("sw1#", 0, &heard{}, func(string) string { return "\r\nsw1#" }))
	p.Close()
	c.typed("no ")
	time.Sleep(200 * time.Millisecond)
	if _, err := p.t.e.Attach(context.Background(), p.t.id); err == nil {
		t.Error("the command of a script would have joined what was typed")
	}
}

func TestPagers(t *testing.T) {
	for _, s := range []string{"--More--", "<--- More --->", "---- More ----", "---(more)---", "---(more 45%)---", "--More--(45%)", "-- [Q quit|D dump|down]", ":", "--More-- or (q)uit", "-- MORE --, next page: Space, next line: Enter, quit: Control-C", "lines 1-23", "Press any key to continue (Q to quit)"} {
		if !pager.MatchString(s) {
			t.Errorf("%q does not turn the page", s)
		}
	}
	for _, s := range []string{"sw1#", "description -- more --", "Destination:"} {
		if pager.MatchString(s) {
			t.Errorf("%q turns a page", s)
		}
	}
}

// What a device writes must not cost more than it is worth, nor stop the
// terminal for everyone else.
func TestScreenCost(t *testing.T) {
	for name, s := range map[string]string{"text": "interface GigabitEthernet1/0/1 description x\r\n", "codes": "\x1b[1mword\x1b[0m\r\n", "far right": "\x1b[1000Cx\n", "open codes": "\x1b", "one line": "x", "titles": "\x1b]"} {
		x := screen{width: 200, limit: maxTap}
		var a, z runtime.MemStats
		runtime.ReadMemStats(&a)
		from, b := time.Now(), []byte(strings.Repeat(s, 32<<10/len(s)))
		for range maxTap / len(b) {
			x.write(b)
		}
		runtime.ReadMemStats(&z)
		if d := time.Since(from); d > 5*time.Second*testssh.Slow || len(x.done)+4*cap(x.line) > 12*maxTap {
			t.Errorf("%s: %v, %d MB kept", name, d, (len(x.done)+4*cap(x.line))>>20)
		}
	}
}

// A code cut in two by the network gives the same as a whole one.
func TestScreenPieces(t *testing.T) {
	in := "æ\x1b[1;32mup\x1b[0m\x1b]0;title\x07 > \x1b[3Cb\rx\x1b]t\x1b\\\r\nnext"
	for cut := range len(in) {
		x := screen{width: 80}
		x.write([]byte(in[:cut]))
		x.write([]byte(in[cut:]))
		if got := x.text(); got != Render([]byte(in)) || got != "xup >    b\nnext" {
			t.Fatalf("cut at %d: %q", cut, got)
		}
	}
}

func TestWaitKeepsTheRest(t *testing.T) {
	t.Parallel()
	_, p := attachTo(t, echoes("sw1#", 0, &heard{}, func(string) string { return "\r\none two\r\nthree sw1#" }))
	if err := p.Send("x\n"); err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"one", "two\n", "thr", "sw1#"} {
		if s, _, err := p.Wait([]*regexp.Regexp{regexp.MustCompile(w)}, 3*time.Second); err != nil || !strings.HasSuffix(s, w) || len(s) > 40 {
			t.Errorf("%q: %q %v", w, s, err)
		}
	}
}
