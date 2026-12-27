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
	x.login([]sessions.LoginStep{{Wait: "never", Send: "text", Text: "x"}})
	if x.loginDoubt() || d.text() != "" {
		t.Error("it went on")
	}
}
