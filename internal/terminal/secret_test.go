package terminal

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/connection"
	"github.com/geekterm/geekterm/internal/sessions"
)

// A Telnet server that never says that it echoes leaves that to the terminal.
// A password must then not be shown, logged, or given to a script.
func TestTelnetPasswordIsNotShown(t *testing.T) {
	port, got := switchd(t, func(c net.Conn, line func() string) {
		fmt.Fprint(c, "\r\nUsername: ")
		line()
		fmt.Fprint(c, "\r\nPassword: ")
		line()
		fmt.Fprint(c, "\r\nsw1>")
		line()
		fmt.Fprint(c, "\r\nPassword: ")
		line()
		fmt.Fprint(c, "\r\nsw1#")
		line()
	})
	e, _ := setup(t, 0)
	list, _ := e.Profiles.List(context.Background())
	s := session(t, e, port, sessions.LoginStep{Wait: "Username:", Send: "username"}, sessions.LoginStep{Wait: "Password:", Send: "password"})
	on := true
	s.Protocol, s.Settings.CredentialID, s.Settings.LogEnabled = sessions.ProtocolTelnet, &list[0].ID, &on
	if err := e.Sessions.Save(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	c, done := e.start(s.ID)
	id := c.until(t, "connection", connected).Term
	c.until(t, "prompt", func(event) bool { return strings.Contains(c.screen.String(), "sw1>") })
	time.Sleep(4 * quiet)
	p, err := e.Attach(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Send("enable\n"); err != nil {
		t.Fatal(err)
	}
	if err := p.SendPassword(5 * time.Second); err != nil {
		t.Fatal(err)
	}
	text, _, err := p.Wait([]*regexp.Regexp{regexp.MustCompile("sw1#")}, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	p.Close()
	screen := c.screen.String()
	c.cancel()
	<-done
	for range 4 {
		<-got
	}
	logs := ""
	filepath.Walk(e.LogDir(), func(at string, i os.FileInfo, err error) error {
		if err == nil && !i.IsDir() {
			b, _ := os.ReadFile(at)
			logs += string(b)
		}
		return nil
	})
	if !strings.Contains(screen, "admin") || !strings.Contains(logs, "sw1#") {
		t.Errorf("the name or the log is missing: %q %q", screen, logs)
	}
	for what, s := range map[string]string{"screen": screen, "log": logs, "script": text} {
		if strings.Contains(s, "s3cret") {
			t.Errorf("the password is in the %s: %q", what, s)
		}
	}
}

// An answer to a question of an earlier connection finds no other question.
func TestQuestionsHaveTheirOwnNumbers(t *testing.T) {
	ask := func() *term {
		s := newStream()
		x := &term{s: s, replies: map[int]chan connection.Answer{}}
		ctx, stop := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { x.Ask(ctx, connection.Question{Text: "q"}); close(done) }()
		t.Cleanup(func() { stop(); <-done })
		return x
	}
	seen := map[int]bool{}
	for range 3 {
		x := ask()
		for end := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
			x.mu.Lock()
			n := len(x.replies)
			for id := range x.replies {
				if seen[id] {
					t.Errorf("%d was used before", id)
				}
				seen[id] = true
			}
			x.mu.Unlock()
			if n == 1 {
				break
			}
			if time.Now().After(end) {
				t.Fatal("no question")
			}
		}
	}
}
