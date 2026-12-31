package app

import (
	"bufio"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/sessions"
)

// The steps of scripts, as the window writes them, in a terminal with
// equipment that asks for a password and asks questions.
func TestStepsInATerminal(t *testing.T) {
	x := newQuiet(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	got := make(chan string, 100)
	go func() {
		n, err := l.Accept()
		if err != nil {
			return
		}
		defer n.Close()
		r, prompt := bufio.NewReader(n), "sw1>"
		// line reads what is typed, and repeats it unless it is secret.
		line := func(secret bool) string {
			s := ""
			for {
				b, err := r.ReadByte()
				if err != nil {
					return ""
				}
				if b == '\r' {
					fmt.Fprint(n, "\r\n")
					got <- s
					return s
				}
				if s += string(b); !secret {
					n.Write([]byte{b})
				}
			}
		}
		for {
			fmt.Fprint(n, "\r\n"+prompt)
			switch cmd := line(false); cmd {
			case "":
				return
			case "enable":
				fmt.Fprint(n, "Password: ")
				if line(true) == x.pw {
					prompt = "sw1#"
				}
			case "copy run tftp:":
				fmt.Fprint(n, "Address or name of remote host []? ")
				line(false)
				fmt.Fprint(n, "Destination filename [sw1-confg]? ")
				if _, err := r.ReadByte(); err != nil {
					return
				}
				got <- ""
				fmt.Fprint(n, "\r\n!!")
				time.Sleep(6 * time.Second) // longer than a command waits for a prompt
				fmt.Fprint(n, "\r\n1432 bytes copied")
			case "reload":
				time.Sleep(300 * time.Millisecond)
				fmt.Fprint(n, "Proceed with reload? [confirm]")
				b, err := r.ReadByte()
				if err != nil {
					return
				}
				got <- string(b)
			case "bad":
				fmt.Fprint(n, "% Invalid input detected at '^' marker.")
			default:
				fmt.Fprint(n, "answer to "+cmd)
			}
		}
	}()
	s := x.open(x.session("sw1", sessions.ProtocolTCP, "127.0.0.1", l.Addr().(*net.TCPAddr).Port, func(s *sessions.Settings) { s.AllowPlaintext = true }))
	s.until("sw1>")
	src, err := os.ReadFile("../script/testdata/steps.star")
	if err != nil {
		t.Fatal(err)
	}
	prelude := string(src[:strings.Index(string(src), "\nask(")+1])
	const save = `save(session.name + "_" + now() + ".txt", "\n".join(answers))` + "\n"
	e, text := s.play(prelude + `ask("enable")
send_password()
ready()
show("show version")
ask("copy run tftp:")
question()
send("10.0.0.9\n")
question()
send("\n")
ready()
ask("reload")
question()
send("n")
ready()
show("show clock")
` + save)
	if e.State != "done" {
		t.Fatalf("%+v %q", e, text)
	}
	want := []string{"enable", x.pw, "show version", "copy run tftp:", "10.0.0.9", "", "reload", "n", "show clock"}
	for _, w := range want {
		if g := <-got; g != w {
			t.Errorf("got %q and not %q", g, w)
		}
	}
	m := regexp.MustCompile(`sw1_\S+\.txt`).FindString(text)
	b, err := os.ReadFile(filepath.Join(x.c.Scripts.Dir(), m))
	if err != nil {
		t.Fatal(err, text)
	}
	for _, w := range []string{"answer to show version", "1432 bytes copied", "Proceed with reload? [confirm]", "answer to show clock"} {
		if !strings.Contains(string(b), w) {
			t.Errorf("%q was not saved: %q", w, b)
		}
	}
	if strings.Contains(string(b)+text, x.pw) {
		t.Error("the password was shown")
	}

	// Nothing is typed when no question comes, and nothing after a refusal.
	if e, _ := s.play(strings.Replace(prelude, "timeout=30", "timeout=1", 1) + "ask(\"show ip\")\nquestion()\nsend(\"y\\n\")\n"); e.State != "failed" || !strings.HasSuffix(e.Error, "the equipment asked no question") {
		t.Errorf("%+v", e)
	}
	if e, _ := s.play(prelude + "do(\"bad\")\ndo(\"worse\")\n"); e.State != "failed" || !strings.HasSuffix(e.Error, "refused: bad") {
		t.Errorf("%+v", e)
	}
	for _, w := range []string{"show ip", "bad"} {
		if g := <-got; g != w {
			t.Errorf("got %q and not %q", g, w)
		}
	}
	if len(got) != 0 {
		t.Errorf("more was typed: %q", <-got)
	}
}
