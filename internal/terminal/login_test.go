package terminal

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/credentials"
	"github.com/geekterm/geekterm/internal/sessions"
)

// switchd is a device with a console login. It tells what it was sent.
func switchd(t *testing.T, talk func(c net.Conn, line func() string)) (port int, got chan string) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	got = make(chan string, 20)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				r := bufio.NewReader(c)
				talk(c, func() string {
					s, err := r.ReadString('\r')
					if err != nil {
						return ""
					}
					got <- s
					return s
				})
			}()
		}
	}()
	return l.Addr().(*net.TCPAddr).Port, got
}

func session(t *testing.T, e *Engine, port int, steps ...sessions.LoginStep) *sessions.Session {
	t.Helper()
	s := &sessions.Session{Name: "sw", Protocol: sessions.ProtocolTCP, Host: "127.0.0.1", Settings: sessions.Settings{Port: &port, AllowPlaintext: true, LoginSteps: steps}}
	if err := e.Sessions.Save(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	return s
}

func sent(t *testing.T, got chan string, want ...string) {
	t.Helper()
	for _, w := range want {
		select {
		case g := <-got:
			if g != w {
				t.Fatalf("got %q, want %q", g, w)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("no %q", w)
		}
	}
}

func TestLoginSteps(t *testing.T) {
	port, got := switchd(t, func(c net.Conn, line func() string) {
		line() // the console is woken up
		// The banner must not get the password.
		fmt.Fprint(c, "Password: is asked for below\r\nPress RETURN to get started!\r\n\r\n")
		line()
		fmt.Fprint(c, "\r\nUsername: ")
		fmt.Fprint(c, line(), "\n\x1b[1mPass")
		time.Sleep(20 * time.Millisecond)
		fmt.Fprint(c, "word:\x1b[0m ")
		line()
		fmt.Fprint(c, "\r\nsw1>")
		fmt.Fprint(c, line(), "\nEnable password: ")
		line()
		fmt.Fprint(c, "\r\nsw1#")
		line()
	})
	e, _ := setup(t, 0)
	var audit []string
	e.Audit = func(kind, detail string) { audit = append(audit, kind+" "+detail) }
	list, _ := e.Profiles.List(context.Background())
	id := list[0].ID
	s := session(t, e, port,
		sessions.LoginStep{Send: "text", Text: `\r`},
		sessions.LoginStep{Wait: "press return", Send: "text", Text: `\r`},
		sessions.LoginStep{Wait: "username:", Send: "username", CredentialID: id},
		sessions.LoginStep{Wait: "password", Send: "password", CredentialID: id},
		sessions.LoginStep{Wait: ">", Send: "text", Text: `enable\r`},
		sessions.LoginStep{Wait: "password", Send: "password", CredentialID: id},
		sessions.LoginStep{Wait: "#", Send: "text", Text: `terminal length 0\r`})
	c, done := e.start(s.ID)
	sent(t, got, "\r", "\r", "admin\r", "s3cret-value\r", "enable\r", "s3cret-value\r", "terminal length 0\r")
	c.until(t, "end", func(ev event) bool { return ev.State == "closed" })
	c.cancel()
	<-done
	if strings.Contains(c.raw.String()+c.screen.String()+strings.Join(audit, ""), "s3cret") {
		t.Error("the password was shown")
	}
	if len(audit) != 4 || audit[2] != "login.password 127.0.0.1" {
		t.Error(audit)
	}
	if err := e.Profiles.Delete(context.Background(), id); err == nil {
		t.Error("a profile that a login step uses was deleted")
	}
}

func TestLoginStepsAsk(t *testing.T) {
	port, got := switchd(t, func(c net.Conn, line func() string) {
		fmt.Fprint(c, "login: ")
		line()
		fmt.Fprint(c, "\r\nPassword: ")
		line()
	})
	e, _ := setup(t, 0)
	s := session(t, e, port, sessions.LoginStep{Wait: "login:", Send: "username"}, sessions.LoginStep{Wait: "password", Send: "password"})
	c, done := e.start(s.ID)
	q := c.until(t, "name", func(ev event) bool { return ev.Question != nil })
	if q.Question.Host != "127.0.0.1" || !q.Question.Fields[0].Echo {
		t.Errorf("%+v", q.Question)
	}
	c.ctl(map[string]any{"type": "reply", "id": q.ID, "ok": true, "values": []string{"bo"}})
	sent(t, got, "bo\r")
	q = c.until(t, "password", func(ev event) bool { return ev.Question != nil })
	if q.Question.Fields[0].Echo {
		t.Error("the password would be shown")
	}
	// More than one line would run as a command.
	c.ctl(map[string]any{"type": "reply", "id": q.ID, "ok": true, "values": []string{"x\rreload"}})
	c.until(t, "refusal", func(ev event) bool { return strings.Contains(ev.Text, "more than one line") })
	c.cancel()
	<-done
	if len(got) > 0 {
		t.Errorf("sent %q", <-got)
	}
}

func TestLoginStopsWhenTheUserTypes(t *testing.T) {
	ask := make(chan bool)
	port, got := switchd(t, func(c net.Conn, line func() string) {
		fmt.Fprint(c, "hello> ")
		line()
		<-ask
		fmt.Fprint(c, "\r\nPassword: ")
		line()
	})
	e, _ := setup(t, 0)
	list, _ := e.Profiles.List(context.Background())
	s := session(t, e, port, sessions.LoginStep{Wait: "password", Send: "password", CredentialID: list[0].ID})
	c, done := e.start(s.ID)
	c.until(t, "prompt", func(event) bool { return strings.Contains(c.screen.String(), "hello>") })
	c.typed("\x1b[?1;2c") // the terminal's own answer changes nothing
	c.typed("x\r")
	c.until(t, "notice", func(ev event) bool { return strings.Contains(ev.Text, "because you typed") })
	ask <- true
	c.until(t, "prompt", func(event) bool { return strings.Contains(c.screen.String(), "Password:") })
	sent(t, got, "\x1b[?1;2cx\r")
	time.Sleep(200 * time.Millisecond)
	if len(got) > 0 {
		t.Errorf("sent %q", <-got)
	}
	c.cancel()
	<-done
}

type slow struct{ go_ chan bool }

func (s slow) Resolve(context.Context, string) (*credentials.Secret, error) {
	<-s.go_
	return credentials.NewSecret([]byte("s3cret-value")), nil
}

func TestLatePasswordIsNotSent(t *testing.T) {
	next, approve := make(chan bool), slow{make(chan bool)}
	port, got := switchd(t, func(c net.Conn, line func() string) {
		fmt.Fprint(c, "Password: ")
		<-next
		fmt.Fprint(c, "\r\ntimed out\r\nsw1>")
		line()
	})
	e, _ := setup(t, 0)
	e.Secrets = approve
	list, _ := e.Profiles.List(context.Background())
	s := session(t, e, port, sessions.LoginStep{Wait: "password", Send: "password", CredentialID: list[0].ID})
	c, done := e.start(s.ID)
	c.until(t, "prompt", func(event) bool { return strings.Contains(c.screen.String(), "Password:") })
	time.Sleep(200 * time.Millisecond) // it is being looked up
	next <- true
	c.until(t, "prompt", func(event) bool { return strings.Contains(c.screen.String(), "sw1>") })
	approve.go_ <- true
	c.until(t, "notice", func(ev event) bool { return strings.Contains(ev.Text, "question changed") })
	c.cancel()
	<-done
	if len(got) > 0 && strings.Contains(<-got, "s3cret") {
		t.Error("the password was typed at the prompt")
	}
}

func TestRefusedLoginIsNotRepeated(t *testing.T) {
	port, _ := switchd(t, func(c net.Conn, line func() string) {
		fmt.Fprint(c, "Password: ")
		line()
		c.(*net.TCPConn).SetLinger(0)
	})
	e, _ := setup(t, 0)
	list, _ := e.Profiles.List(context.Background())
	s := session(t, e, port, sessions.LoginStep{Wait: "password", Send: "password", CredentialID: list[0].ID})
	c, done := e.start(s.ID)
	if ev := c.until(t, "end", func(ev event) bool { return ev.State == "closed" }); ev.Retry {
		t.Errorf("%+v", ev)
	}
	c.cancel()
	<-done
}

func TestLoginStepTimeout(t *testing.T) {
	d := &device{}
	x := run(t, d, sessions.Effective{})
	c, stop := context.WithCancel(x.ctx)
	x.mu.Lock()
	x.promptWait, x.auto = 100*time.Millisecond, &auto{ctx: c, cancel: stop, on: true}
	x.mu.Unlock()
	x.login([]sessions.LoginStep{{Wait: "never", Send: "text", Text: "x"}}, false)
	if x.loginDoubt() || d.text() != "" {
		t.Error("it went on")
	}
}

func pagerSession(t *testing.T, e *Engine, port int, steps ...sessions.LoginStep) *sessions.Session {
	s := session(t, e, port, steps...)
	yes, kind := true, "ios"
	s.Settings.NoPager, s.Settings.DeviceKind = &yes, &kind
	s.Settings.Maps = []sessions.Key{{Key: "F1", Text: "x"}}
	if err := e.Sessions.Save(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestNoPager(t *testing.T) {
	port, got := switchd(t, func(c net.Conn, line func() string) {
		fmt.Fprint(c, "Welcome #\r\n\r\nUsername: ")
		line()
		fmt.Fprint(c, "\r\nsw1>")
		line()
		fmt.Fprint(c, "\r\nsw1>")
		line()
	})
	e, _ := setup(t, 0)
	c, done := e.start(pagerSession(t, e, port, sessions.LoginStep{Wait: "username:", Send: "text", Text: `bo\r`}).ID)
	look := c.until(t, "look", func(ev event) bool { return ev.Type == "look" })
	if look.Kind != "ios" || len(look.Keys) != 1 || look.Keys[0].Key != "F1" {
		t.Errorf("%+v", look)
	}
	sent(t, got, "bo\r", "terminal length 0\r")
	select {
	case g := <-got:
		t.Errorf("%q was sent too", g)
	case <-time.After(settled + 300*time.Millisecond):
	}
	c.cancel()
	<-done
}

// Nothing is sent to a question, or when the user has begun.
func TestNoPagerWaits(t *testing.T) {
	port, got := switchd(t, func(c net.Conn, line func() string) {
		fmt.Fprint(c, "Password: ")
		line()
		fmt.Fprint(c, "\r\nsw1>")
		line()
	})
	e, _ := setup(t, 0)
	c, done := e.start(pagerSession(t, e, port).ID)
	c.until(t, "connection", func(ev event) bool { return ev.State == "connected" })
	time.Sleep(settled + 300*time.Millisecond)
	select {
	case g := <-got:
		t.Fatalf("%q was sent to the question", g)
	default:
	}
	c.in <- append([]byte{frameData}, "pw\r"...)
	sent(t, got, "pw\r", "terminal length 0\r")
	c.cancel()
	<-done

	port, got = switchd(t, func(c net.Conn, line func() string) {
		fmt.Fprint(c, "sw1>")
		line()
		fmt.Fprint(c, "\r\nsw1>")
		line()
	})
	c, done = e.start(pagerSession(t, e, port).ID)
	c.until(t, "connection", func(ev event) bool { return ev.State == "connected" })
	time.Sleep(200 * time.Millisecond)
	c.in <- append([]byte{frameData}, "en\r"...)
	sent(t, got, "en\r")
	select {
	case g := <-got:
		t.Errorf("%q was sent after the user began", g)
	case <-time.After(settled + 300*time.Millisecond):
	}
	c.cancel()
	<-done
	if strings.Contains(c.raw.String()+c.screen.String(), "stopped") {
		t.Error("the user was told of nothing")
	}
}

func TestReady(t *testing.T) {
	for line, want := range map[string]bool{
		"sw1>": true, "sw1#": true, "RP/0/RP0/CPU0:r1#": true, "(ctl) #": true, "sw1(config)#": true,
		"Username>": false, "login>": false, "Response>": false, "Enter your choice>": false, "<--- More --->": false, "[Type ^D to end input]": false, "me@host$": false, "": false,
	} {
		if ready("ios", line) != want {
			t.Error(line)
		}
	}
}

func TestByHand(t *testing.T) {
	for _, x := range []struct {
		line, typed string
		want        bool
	}{
		{"Username: ", "b", true}, {"Username: b", "o\r", true}, {"Password: ", "\r", true}, {"", "\r", true}, {"sw1>", "\r", true},
		{"", "conf t\r", false}, {"sw1>", "s", false}, {"sw1>sh", "ow\r", false}, {"Password: ", "x\rconf t\r", false}, {"%LINK-3-UPDOWN: x", "s", false},
	} {
		if a := (&auto{seen: []byte("banner\r\n" + x.line)}); a.byHand("ios", []byte(x.typed)) != x.want {
			t.Errorf("%+v", x)
		}
	}
	a := &auto{seen: []byte("Password: ")}
	if !a.byHand("ios", []byte("pw\r")) || a.byHand("ios", []byte("conf t\r")) {
		t.Error("what comes after the answer was taken for a part of it")
	}
	a = &auto{seen: []byte("fw1> ")}
	if !a.byHand("asa", []byte("enable\r")) || a.byHand("asa", []byte("conf t\r")) {
		t.Error("enable on ASA")
	}
	if ready("asa", "fw1>") || !ready("asa", "fw1#") || ready("junos", "root@r1%") || !ready("junos", "root@r1>") {
		t.Error("where the command is taken")
	}
}

// A shell on this computer is no equipment, whatever its folder says.
func TestNoPagerLocal(t *testing.T) {
	e, _ := setup(t, 0)
	s := &sessions.Session{Name: "shell", Protocol: sessions.ProtocolLocal}
	yes, kind := true, "ios"
	s.Settings.NoPager, s.Settings.DeviceKind = &yes, &kind
	if err := e.Sessions.Save(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	c, done := e.start(s.ID)
	c.until(t, "connection", func(ev event) bool { return ev.State == "connected" })
	e.mu.Lock()
	for x := range e.live {
		x.mu.Lock()
		if x.auto != nil {
			t.Error("something would be typed")
		}
		x.mu.Unlock()
	}
	e.mu.Unlock()
	c.cancel()
	<-done
}
