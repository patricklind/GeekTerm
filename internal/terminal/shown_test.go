package terminal

import (
	"context"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/charset"
	"github.com/geekterm/geekterm/internal/sessions"
)

// Telnet servers that leave it to the terminal to show what is typed.
func TestWhatIsShownOfTyping(t *testing.T) {
	for _, x := range []struct {
		name         string
		talk         func(c net.Conn, line func() string)
		steps        [][2]string // what to wait for, and what is then typed
		paste        bool
		shown, never []string
	}{
		{"pasted login", func(c net.Conn, line func() string) {
			fmt.Fprint(c, "\r\nUsername: ")
			line()
			time.Sleep(200 * time.Millisecond) // a line far away
			fmt.Fprint(c, "\r\nPassword: ")
			line()
			fmt.Fprint(c, "\r\nsw1>")
			line()
			fmt.Fprint(c, "\r\nsw1>")
		}, [][2]string{{"Username:", "admin\rs3cret\rshow clock\r"}}, true, []string{"Username: admin", "sw1>show clock\r\n\r\nsw1>"}, []string{"s3"}},
		{"something is said before the question", func(c net.Conn, line func() string) {
			fmt.Fprint(c, "Username: ")
			line()
			fmt.Fprint(c, "Contacting the server ...")
			time.Sleep(400 * time.Millisecond)
			fmt.Fprint(c, "\r\nPassword: ")
			line()
			fmt.Fprint(c, "\r\n[sw1]")
			line()
			fmt.Fprint(c, "\r\nend")
		}, [][2]string{{"Username:", "admin\rs3cret\rdisplay clock\r"}}, true, []string{"[sw1]display clock\r\n\r\nend"}, []string{"s3"}},
		{"nothing answers a paste", func(c net.Conn, line func() string) {
			fmt.Fprint(c, "ready")
			for line() != "" {
			}
		}, [][2]string{{"ready", "one\r" + strings.Repeat("two\r", 500)}}, true, []string{"readyone\r\n" + strings.Repeat("\r\n", 500)}, []string{"two"}},
		{"a command that looks like a question", func(c net.Conn, line func() string) {
			fmt.Fprint(c, "sw1#")
			line()
			fmt.Fprint(c, "\r\nsw1#")
		}, [][2]string{{"sw1#", "\tcopz\x7f\bpy ftp://token:xy@h/password: running\r"}}, false, []string{"ftp://token:xy@h/password: running\r\n\r\nsw1#"}, nil},
		{"another question comes instead", func(c net.Conn, line func() string) {
			fmt.Fprint(c, "Password: ")
			time.Sleep(2 * time.Second)
			fmt.Fprint(c, "\r\ntimed out\r\nUsername: ")
			line()
			fmt.Fprint(c, "\r\nPassword: ")
		}, [][2]string{{"Password:", "s3"}, {"Username:", "admin\r"}}, false, []string{"Username: admin\r\n\r\nPassword: "}, []string{"s3"}},
		{"a message in the middle", func(c net.Conn, line func() string) {
			fmt.Fprint(c, "Password: ")
			time.Sleep(2 * time.Second)
			fmt.Fprint(c, "\r\n%LINK-3-UPDOWN: Gi0/1, changed state to down\r\n")
			line()
			fmt.Fprint(c, "\r\nsw1>")
		}, [][2]string{{"Password:", "s3"}, {"to down\r\n", "cret\r"}}, false, []string{"to down\r\n\r\n\r\nsw1>"}, []string{"s3", "cret"}},
		{"typed before it was asked", func(c net.Conn, line func() string) {
			fmt.Fprint(c, "wait\r\n")
			time.Sleep(300 * time.Millisecond)
			fmt.Fprint(c, "Password: ")
			line()
			fmt.Fprint(c, "\r\nsw1>")
		}, [][2]string{{"wait\r\n", "s"}, {"Password:", "3cret\r"}}, false, []string{"Password: \r\n\r\nsw1>"}, []string{"3c"}},
	} {
		t.Run(x.name, func(t *testing.T) {
			t.Parallel()
			port, _ := switchd(t, x.talk)
			e, _ := setup(t, 0)
			s := session(t, e, port)
			s.Protocol = sessions.ProtocolTelnet
			if err := e.Sessions.Save(context.Background(), s); err != nil {
				t.Fatal(err)
			}
			c, done := e.start(s.ID)
			c.until(t, "connection", connected)
			for _, y := range x.steps {
				c.until(t, y[0], func(event) bool { return strings.Contains(c.screen.String(), y[0]) })
				if x.paste {
					c.in <- append([]byte{framePaste}, y[1]...)
					continue
				}
				for _, k := range y[1] {
					c.in <- append([]byte{frameData}, string(k)...)
					time.Sleep(5 * time.Millisecond)
				}
			}
			for _, want := range x.shown {
				c.until(t, want, func(event) bool { return strings.Contains(c.screen.String(), want) })
			}
			c.cancel()
			<-done
			for _, no := range x.never {
				if strings.Contains(c.screen.String(), no) {
					t.Errorf("%q is shown: %q", no, c.screen.String())
				}
			}
		})
	}
}

func TestQuestionsForSecrets(t *testing.T) {
	for _, s := range []string{
		"Password:", "Password for admin@sw1", "Please enter your password.", "Enter-Password:", "LoginPassword:", "Password: *", "Password: \a",
		"OTP", "Enter PIN:", "Enter PIN>", "Enter OTP>", "Token code >", "Verification code>", "Pwd:", "PW:", "One-time code:", "Challenge response:", "Lösenord:", "Wachtwoord:", "Senha:", "Пароль:", "密码：", "Adgangskode:",
	} {
		if !hidden(s) {
			t.Errorf("%q would be shown", s)
		}
	}
	for _, s := range []string{"", "Username:", "login:", "sw1>", "sw1#", "pin-01>", "token>", "MariaDB [token]>", "switch (token-mode) >", "sw1(config-pin)>", "[admin@password-sw1] >", `C:\secrets>`, `PS C:\token>`, "MariaDB [passwords]>", "switch (secret-mode) >", "Destination filename [running]?", "PWR status:"} {
		if hidden(s) {
			t.Errorf("%q would be hidden", s)
		}
	}
}

// Ctrl+C stops a paste before the next line is sent, also while an answer is
// waited for.
func TestPasteStopsWhileItWaits(t *testing.T) {
	port, got := switchd(t, func(c net.Conn, line func() string) {
		fmt.Fprint(c, "sw1#")
		for line() != "" {
		}
	})
	e, _ := setup(t, 0)
	s := session(t, e, port)
	s.Protocol = sessions.ProtocolTelnet
	if err := e.Sessions.Save(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	c, done := e.start(s.ID)
	c.until(t, "prompt", func(event) bool { return strings.Contains(c.screen.String(), "sw1#") })
	c.in <- append([]byte{framePaste}, "one\rreload\rthree\r"...)
	first := <-got
	time.Sleep(200 * time.Millisecond)
	c.in <- []byte{frameData, 3}
	c.in <- append([]byte{frameData}, "next\r"...)
	second := <-got
	if !strings.Contains(first, "one") || strings.Contains(second, "reload") || !strings.HasSuffix(second, "\x03next\r") {
		t.Errorf("%q %q", first, second)
	}
	c.cancel()
	<-done
}

func TestTypedInAnotherCharacterSet(t *testing.T) {
	x := &term{eff: sessions.Effective{Charset: "iso-8859-1"}}
	x.out.see([]byte("sw1#"))
	for _, k := range "copy ftp://token:æ" {
		b := charset.New(x.eff.Charset).Encode([]byte(string(k)))
		if x.hides(b, false) {
			t.Fatalf("%q is hidden", k)
		}
		x.out.see([]byte(string(k)))
	}
	if x.hides([]byte("x"), false) {
		t.Error("the rest is hidden")
	}
}

// CR LF is one line end. In parts it would be sent as CR NUL and LF.
func TestLineEndIsNotSplit(t *testing.T) {
	port, got := switchd(t, func(c net.Conn, line func() string) {
		fmt.Fprint(c, "sw1#")
		for line() != "" {
		}
	})
	e, _ := setup(t, 0)
	s := session(t, e, port)
	s.Protocol = sessions.ProtocolTelnet
	if err := e.Sessions.Save(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	c, done := e.start(s.ID)
	c.until(t, "prompt", func(event) bool { return strings.Contains(c.screen.String(), "sw1#") })
	c.typed("one\r\ntwo\r")
	if all := <-got + <-got; all != "one\r\ntwo\r" {
		t.Errorf("%q", all)
	}
	c.cancel()
	<-done
}
