package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/script"
	"github.com/geekterm/geekterm/internal/sessions"
	"github.com/geekterm/geekterm/internal/testssh"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// TestMain lets the test program run a script, as the application does.
func TestMain(m *testing.M) {
	if script.Helper(os.Args[1:]) {
		return
	}
	os.Exit(m.Run())
}

// play runs a script in a terminal, and returns how it ended and what it
// printed.
func (s *screen) play(src string) (script.Event, string) {
	s.x.t.Helper()
	events := make(chan script.Event, 1000)
	s.x.c.Scripts.Emit = func(e script.Event) { events <- e }
	svc := NewScriptService(s.x.c)
	kept, err := svc.Save(s.x.ctx, Script{Name: s.x.t.Name() + time.Now().String()[11:29], Source: src}, "")
	if err != nil {
		s.x.t.Fatal(err)
	}
	if failed, err := svc.Start(s.x.ctx, kept.ID, []string{s.term}); err != nil || len(failed) != 0 {
		s.x.t.Fatal(failed, err)
	}
	text := ""
	for end := time.After(time.Minute); ; {
		select {
		case e := <-events:
			text += e.Line
			if e.State != "running" {
				return e, text
			}
		case <-end:
			s.x.t.Fatalf("the script does not end: %q", text)
		}
	}
}

const greedy = `
x = "x" * 1000000
while True:
    x += x
`

// The simulated server does not echo, so run() is of no use here.
const sizeScript = "send('size\\n')\nprint(session.name, wait('120x40', timeout=10) != None)\n"

func TestScriptInATerminal(t *testing.T) {
	x := newQuiet(t)
	srv := testssh.Start(t, testssh.Options{Password: x.pw})
	s := x.open(x.session("sw1", sessions.ProtocolSSH, srv.Host, srv.Port, nil))
	s.until("sim# ")
	e, text := s.play(sizeScript + "save('size.txt', 'kept')")
	if e.State != "done" || !strings.HasPrefix(text, "sw1 True\nSaved ") {
		t.Fatalf("%+v %q", e, text)
	}
	if b, err := os.ReadFile(filepath.Join(x.c.Scripts.Dir(), "size.txt")); err != nil || string(b) != "kept" {
		t.Errorf("%q %v", b, err)
	}
	if e, _ := s.play(greedy); e.State != "failed" || e.Error != "the script used too much memory" {
		t.Errorf("%+v", e)
	}
	// The terminal is as it was.
	if e, text := s.play(sizeScript); e.State != "done" || text != "sw1 True\n" {
		t.Errorf("%+v %q", e, text)
	}
}

// The same with a real shell.
func TestLabScript(t *testing.T) {
	x := newLab(t)
	s := x.open(x.jump)
	if got := s.run("echo ready"); got != "ready\r\n" {
		t.Fatalf("%q", got)
	}
	e, text := s.play("for i in range(20):\n    print(i, run('echo $((%d * 7))' % i).strip())")
	want := ""
	for i := range 20 {
		want += fmt.Sprintln(i, i*7)
	}
	if e.State != "done" || text != want {
		t.Errorf("%+v %q", e, text)
	}
	if e, _ := s.play(greedy); e.State != "failed" || e.Error != "the script used too much memory" {
		t.Errorf("%+v", e)
	}
	if got := s.run("echo still here"); got != "still here\r\n" {
		t.Errorf("%q", got)
	}
}

// A file with scrambled names: only those of saved sessions are recognised.
func TestScrambledHostKeysOfSavedSessions(t *testing.T) {
	x := newQuiet(t)
	x.session("a", sessions.ProtocolSSH, "sw1.example", 2222, nil)
	x.session("b", sessions.ProtocolTelnet, "sw2.example", 22, nil)
	key := string(ssh.MarshalAuthorizedKey(testssh.NewKey(t).PublicKey()))
	file := ""
	for _, h := range []string{"[sw1.example]:2222", "sw2.example", "stranger.example"} {
		file += knownhosts.HashHostname(h) + " " + key
	}
	p := filepath.Join(t.TempDir(), "known_hosts")
	if err := os.WriteFile(p, []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	v, err := NewSystemService(x.c).readHostKeys(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.New) != 1 || v.New[0].Host != "[sw1.example]:2222" || v.Hidden != 2 {
		t.Errorf("%+v", v.Import)
	}
}
