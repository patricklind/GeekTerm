package terminal

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// ios is a switch that echoes, turns pages and has modes.
func ios(c net.Conn, _ func() string) {
	prompt, page := "sw1>", ""
	fmt.Fprint(c, "\r\n"+prompt)
	line, b, text := "", make([]byte, 1), false
	for {
		if _, err := c.Read(b); err != nil {
			return
		}
		if page != "" {
			if b[0] == ' ' {
				fmt.Fprint(c, "\b\b\b\b\b\b\b\b\b        \b\b\b\b\b\b\b\b\b"+page+"\r\n"+prompt)
				page = ""
			}
			continue
		}
		if b[0] != '\r' {
			line += string(b)
			c.Write(b)
			continue
		}
		cmd := line
		line = ""
		fmt.Fprint(c, "\r\n")
		switch cmd {
		case "show run":
			fmt.Fprint(c, "hostname sw1\r\nservice pass\r\n --More-- ")
			page = "end of it"
			continue
		case "show secret":
			fmt.Fprint(c, "the secret is a word\r\n")
		case "enable":
			fmt.Fprint(c, "Password: ")
			pw := ""
			for {
				if _, err := c.Read(b); err != nil {
					return
				}
				if b[0] == '\r' {
					break
				}
				pw += string(b)
			}
			fmt.Fprint(c, "\r\n")
			if pw == "s3cret-value" {
				prompt = "sw1#"
			}
		case "conf t":
			prompt = "sw1(config)#"
		case "hang":
			continue
		case "banner login ^C":
			fmt.Fprint(c, "% Authorization failed.\r\n")
		case "banner motd ^C":
			fmt.Fprint(c, "Enter TEXT message.  End with the character '^'.\r\n")
			text = true
		case "crypto pki import trustpoint certificate":
			fmt.Fprint(c, "Enter the base 64 encoded certificate.\r\nEnd with a blank line or the word \"quit\" on a line by itself\r\n")
			text = true
		case "quit":
			text = false
			fmt.Fprint(c, "% Router Certificate successfully imported\r\n")
		case "^C":
			text = false
			fmt.Fprint(c, "% Note: it is set\r\n")
		}
		if text {
			continue
		}
		fmt.Fprint(c, prompt)
	}
}

func attach(t *testing.T) (*client, *Tap, *Engine, string) {
	t.Helper()
	port, _ := switchd(t, ios)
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
	if _, err := e.SSH(id); err == nil {
		t.Error("a terminal without SSH can move files")
	}
	go func() { // the interface goes on reading
		for {
			select {
			case <-c.out:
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
	return c, p, e, id
}

func TestTap(t *testing.T) {
	_, p, e, id := attach(t)
	if _, err := e.Attach(context.Background(), id); err == nil {
		t.Error("two scripts got the same terminal")
	}
	run := func(cmd, want string) {
		t.Helper()
		if got, err := p.Run(cmd, 5*time.Second); err != nil || got != want {
			t.Errorf("%s: %q, %v", cmd, got, err)
		}
	}
	run("show run", "hostname sw1\nservice pass\nend of it")
	run("show secret", "the secret is a word")
	if _, err := p.Run("enable", 5*time.Second); !errors.Is(err, errSecret) {
		t.Error(err)
	}
	if err := p.Send("hunter2\n"); !errors.Is(err, errSecret) {
		t.Error("a text was sent as the password", err)
	}
	if err := p.SendPassword(5 * time.Second); err != nil {
		t.Error(err)
	}
	if s, _, err := p.Wait([]*regexp.Regexp{regexp.MustCompile("nothing"), regexp.MustCompile("sw1#")}, 5*time.Second); err != nil || strings.Contains(s, "s3cret") {
		t.Errorf("%q %v", s, err)
	}
	run("conf t", "") // the prompt changes
	run("vlan 10", "")
	// Also when lines wait for a prompt, which there is none of here.
	p.t.mu.Lock()
	p.t.eff.PastePrompt = "#"
	p.t.mu.Unlock()
	if got, opened, err := p.Text([]string{"banner motd ^C", "% Invalid input", "", " sw1#", "^C"}, 5*time.Second); err != nil || !opened || got != "% Note: it is set" {
		t.Errorf("%q %v", got, err)
	}
	if got, opened, err := p.Text([]string{"crypto pki import trustpoint certificate", "-----BEGIN CERTIFICATE-----", "YWJjZA==", "-----END CERTIFICATE-----", "quit"}, 5*time.Second); err != nil || !opened || !strings.Contains(got, "successfully imported") {
		t.Errorf("certificate import: %q, %v, opened=%v", got, err, opened)
	}
	run("vlan 20", "")
	// Nothing of a text is sent when the command for it was refused, or when
	// the equipment does not say anything.
	if got, opened, err := p.Text([]string{"banner login ^C", "enable", "^C"}, 5*time.Second); err != nil || opened || got != "% Authorization failed." {
		t.Errorf("%q %v %v", got, opened, err)
	}
	run("vlan 30", "")
	if _, _, err := p.Wait([]*regexp.Regexp{regexp.MustCompile("never")}, 50*time.Millisecond); !errors.Is(err, ErrLate) {
		t.Error(err)
	}
	if _, err := p.Run("a\nb", time.Second); err == nil {
		t.Error("two lines at once")
	}
	if _, err := p.Run("hang", 300*time.Millisecond); err == nil || !strings.Contains(err.Error(), "did not come back") {
		t.Error(err)
	}
}

func TestTextWithoutAnAnswer(t *testing.T) {
	_, p, _, _ := attach(t)
	if _, opened, err := p.Text([]string{"hang", "show secret", "^C"}, time.Second); opened || err == nil || !strings.Contains(err.Error(), "the text was not sent") {
		t.Error(opened, err)
	}
	if s, _, err := p.Wait([]*regexp.Regexp{regexp.MustCompile("secret")}, 300*time.Millisecond); !errors.Is(err, ErrLate) {
		t.Errorf("%q %v", s, err)
	}
}

func TestTapEnds(t *testing.T) {
	c, p, e, id := attach(t)
	time.AfterFunc(100*time.Millisecond, func() { c.typed("x") })
	if _, _, err := p.Wait([]*regexp.Regexp{regexp.MustCompile("never")}, 10*time.Second); !errors.Is(err, ErrTaken) {
		t.Error(err)
	}
	if err := p.Send("reload\n"); !errors.Is(err, ErrTaken) {
		t.Error("sent after the user took over", err)
	}
	p.Close()
	c.typed("\r")
	time.Sleep(100 * time.Millisecond) // the key is sent first
	// A long text that is sent slowly ends with the script.
	e.mu.Lock()
	for x := range e.live {
		x.eff.LineDelayMs = 300
	}
	e.mu.Unlock()
	ctx, stop := context.WithCancelCause(context.Background())
	p, err := e.Attach(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(50*time.Millisecond, func() { stop(errors.New("stopped")) })
	if err := p.Send(strings.Repeat("conf t\n", 50)); err == nil || err.Error() != "stopped" {
		t.Fatal(err)
	}
	for from := time.Now(); ; time.Sleep(20 * time.Millisecond) {
		p.t.mu.Lock()
		left := p.t.inputSize
		p.t.mu.Unlock()
		if left == 0 {
			break
		}
		if time.Since(from) > 2*time.Second {
			t.Fatal("the script went on sending after it was stopped")
		}
	}
	p.Close()
	p, err = e.Attach(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(100*time.Millisecond, c.cancel)
	if _, _, err := p.Wait([]*regexp.Regexp{regexp.MustCompile("never")}, 10*time.Second); err == nil || errors.Is(err, ErrLate) {
		t.Error("the closed connection was not noticed", err)
	}
}

func TestRender(t *testing.T) {
	for in, want := range map[string]string{
		"a\r\nb":                              "a\nb",
		"--More--\r        \rnext\r\n":        "next\n",
		"--More--\x1b[42D          \x1b[42Dx": "x         ",
		"old line\r\x1b[Knew":                 "new",
		"abc\x1b[2K\rd":                       "d",
		"\x1b[1;32mup\x1b[0m > ":              "up > ",
		"ab\bc":                               "ac",
		"\x1b]0;title\x07x\x00y":              "xy",
		"a\x1b[3Cb":                           "a   b",
	} {
		if got := Render([]byte(in)); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func FuzzRender(f *testing.F) {
	f.Add([]byte("a\x1b[99999999999999999999Cb\r\x1b[K"))
	f.Fuzz(func(t *testing.T, b []byte) { Render(b) })
}

func TestSaveOutput(t *testing.T) {
	dir := t.TempDir()
	for i, want := range []string{"etc/sw1.txt", "etc/sw1_2.txt"} {
		p, err := SaveOutput(dir, "../../etc/sw1.txt", fmt.Sprint(i))
		if rel, _ := filepath.Rel(dir, p); err != nil || filepath.ToSlash(rel) != want {
			t.Error(p, err)
		}
		if b, _ := os.ReadFile(p); string(b) != fmt.Sprint(i) {
			t.Error(string(b))
		}
	}
}
