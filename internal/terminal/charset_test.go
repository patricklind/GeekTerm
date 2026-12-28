package terminal

import (
	"net"
	"strings"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/sessions"
)

func TestCharset(t *testing.T) {
	e, _ := setup(t, 0)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	got := make(chan string, 1)
	go func() {
		n, err := l.Accept()
		if err != nil {
			return
		}
		defer n.Close()
		n.Write([]byte("bl\xe5b\xe6r>"))
		b, s := make([]byte, 100), ""
		for !strings.HasSuffix(s, "\r") {
			k, err := n.Read(b)
			if err != nil {
				return
			}
			s += string(b[:k])
		}
		got <- s
		time.Sleep(time.Second)
	}()
	port, set, slow := l.Addr().(*net.TCPAddr).Port, "iso-8859-1", 1
	s := &sessions.Session{Name: "x", Protocol: "tcp", Host: "127.0.0.1", Settings: sessions.Settings{Port: &port, AllowPlaintext: true, Charset: &set, CharDelayMs: &slow}}
	if err := e.Sessions.Save(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	c, _ := e.start(s.ID)
	defer c.cancel()
	c.until(t, "connected", connected)
	c.typed("å")
	c.in <- append([]byte{frameRaw}, "\x1b[M \xc3\xa9"...) // a click whose place looks like an é
	c.in <- append([]byte{framePaste}, "ø日\r"...)
	c.until(t, "text", func(event) bool { return strings.Contains(c.screen.String(), "blåbær>") })
	select {
	case s := <-got:
		if s != "\xe5\x1b[M \xc3\xa9\xf8?\r" {
			t.Errorf("%q", s)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("nothing was sent")
	}
}
