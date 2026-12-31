package connection

import (
	"bytes"
	"context"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/security"
	"github.com/geekterm/geekterm/internal/testssh"
)

func listen(t *testing.T, serve func(net.Conn)) Target {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); c.SetDeadline(time.Now().Add(10 * time.Second)); serve(c) }()
		}
	}()
	return Target{Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port, TimeoutSec: 5}
}

func expectBytes(t *testing.T, c net.Conn, want ...byte) {
	b := make([]byte, len(want))
	if _, err := io.ReadFull(c, b); err != nil || !bytes.Equal(b, want) {
		t.Errorf("got %v (%v), want %v", b, err, want)
	}
}

func readUntil(t *testing.T, r io.Reader, want string) string {
	t.Helper()
	var got []byte
	b := make([]byte, 256)
	for !strings.Contains(string(got), want) {
		n, err := r.Read(b)
		got = append(got, b[:n]...)
		if err != nil {
			t.Fatalf("%q before %v, want %q", got, err, want)
		}
	}
	return string(got)
}

func TestTelnetNegotiation(t *testing.T) {
	ready := make(chan struct{})
	tg := listen(t, func(c net.Conn) {
		c.Write([]byte{iac, do, optTType, iac, do, optNAWS, iac, do, 39})
		expectBytes(t, c, iac, will, optTType, iac, will, optNAWS, iac, sb, optNAWS, 0, 80, 0, 24, iac, se, iac, wont, 39)
		c.Write([]byte{iac, sb, optTType, 1, iac, se})
		expectBytes(t, c, append(append([]byte{iac, sb, optTType, 0}, "XTERM"...), iac, se)...)
		expectBytes(t, c, iac, sb, optNAWS, 1, 44, 0, iac, iac, iac, se) // 300 x 255
		c.Write([]byte{iac, will, optEcho, iac, will, optEcho})          // answered once
		expectBytes(t, c, iac, do, optEcho)
		c.Write([]byte("a\r\x00\xff\xffready"))
		<-ready
		expectBytes(t, c, 'x', '\r', 0, iac, iac, '\r', '\n', iac, brk)
		c.Write([]byte("bye"))
	})
	u := &ui{}
	c, err := (&Dialer{UI: u}).Plain(context.Background(), nil, tg, Telnet, "xterm", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	time.Sleep(100 * time.Millisecond)
	c.Resize(300, 255)
	if s := readUntil(t, c, "ready"); s != "a\r\xffready" {
		t.Fatalf("%q", s)
	}
	c.Write([]byte("x\r\xff\r\n"))
	c.(Breaker).Break()
	close(ready)
	if s := readUntil(t, c, "bye"); s != "bye" {
		t.Fatalf("echoed although the server does: %q", s)
	}
	if _, err := c.Read(make([]byte, 1)); err != io.EOF || c.Wait() != "closed by the remote host" {
		t.Fatal(err, c.Wait())
	}
	if !strings.Contains(strings.Join(u.notices, "\n"), "not encrypted") {
		t.Fatal("no warning")
	}
}

func TestTelnetLocalEcho(t *testing.T) {
	tg := listen(t, func(c net.Conn) { io.Copy(io.Discard, c) })
	c, err := (&Dialer{UI: &ui{}}).Plain(context.Background(), nil, tg, Telnet, "xterm", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	go c.Write([]byte("ab\x7f\r"))
	if s := readUntil(t, c, "\n"); s != "ab\b \b\r\n" {
		t.Fatalf("%q", s)
	}
}

func TestRawTCPIsUntouched(t *testing.T) {
	tg := listen(t, func(c net.Conn) { io.Copy(c, c) })
	c, err := (&Dialer{UI: &ui{}}).Plain(context.Background(), nil, tg, Raw, "", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	in := "\xff\xfd\x18\r\x00z"
	c.Write([]byte(in))
	if s := readUntil(t, c, "z"); s != in {
		t.Fatalf("%q", s)
	}
}

func TestTelnetThroughJumpHost(t *testing.T) {
	tg := listen(t, func(c net.Conn) { c.Write([]byte("login: ")); io.Copy(io.Discard, c) })
	srv := testssh.Start(t, testssh.Options{Password: "pw"})
	u := &ui{reply: func(q Question) Answer {
		if q.Kind == "auth" {
			return Answer{OK: true, Values: []string{"pw"}}
		}
		return Answer{OK: true}
	}}
	d := &Dialer{UI: u, NoDefaultKeys: true, HostKeys: &security.HostKeys{Path: t.TempDir() + "/kh"}}
	jump := Target{Host: srv.Host, Port: srv.Port, Username: "admin", TimeoutSec: 5}
	c, err := d.Plain(context.Background(), []Target{jump}, tg, Telnet, "xterm", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	readUntil(t, c, "login: ")
	c.Close()
	if _, err := c.Read(make([]byte, 1)); err == nil {
		t.Fatal("still open after Close")
	}
}

// Commands may be cut anywhere without changing the result.
func FuzzTelnet(f *testing.F) {
	f.Add([]byte("a\r\x00b\xff\xff\xff\xfd\x18\xff\xfa\x18\x01\xff\xf0c"), 3)
	f.Fuzz(func(t *testing.T, in []byte, cut int) {
		run := func(parts ...[]byte) (string, string) {
			var d decoder
			var text, cmds []byte
			for _, p := range parts {
				text = append(text, d.feed(p, func(v, o byte, data []byte) { cmds = append(append(cmds, v, o), data...) })...)
			}
			if len(d.sub) > maxSub {
				t.Fatal("unbounded subnegotiation")
			}
			return string(text), string(cmds)
		}
		cut = min(max(cut, 0), len(in))
		a, b := run(in)
		if x, y := run(in[:cut], in[cut:]); x != a || y != b {
			t.Fatalf("%q %q / %q %q", a, b, x, y)
		}
	})
}

func TestTelnetBinary(t *testing.T) {
	tg := listen(t, func(c net.Conn) {
		expectBytes(t, c, iac, will, optBinary, iac, do, optBinary)
		c.Write([]byte{iac, do, optBinary, iac, will, optBinary, '\r', 0, 'x'})
		// The connection may say again what it has agreed to.
		expectBytes(t, c, iac, will, optBinary, iac, do, optBinary, 'a', '\r', 'b', '\r', '\n', iac, iac)
		expectBytes(t, c, iac, wont, optBinary, iac, dont, optBinary, '\r', 0)
		c.Write([]byte{iac, dont, optBinary, iac, wont, optBinary, '\r', 0, 'y'})
		io.Copy(io.Discard, c)
	})
	x, err := (&Dialer{UI: &ui{}}).Plain(context.Background(), nil, tg, Telnet, "xterm", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	defer x.Close()
	x.(Binary).Binary(true)
	if s := readUntil(t, x, "x"); s != "\r\x00x" {
		t.Fatalf("%q", s)
	}
	x.Write([]byte("a\rb\r\n\xff"))
	time.Sleep(50 * time.Millisecond)
	x.(Binary).Binary(false)
	time.Sleep(50 * time.Millisecond)
	go x.Write([]byte("\r"))
	if s := readUntil(t, x, "y"); !strings.HasSuffix(s, "\ry") {
		t.Fatalf("%q", s)
	}
}

// A server that never says that it echoes must not make the terminal show a
// password, only that Enter was pressed.
func TestTelnetSecretIsNotEchoed(t *testing.T) {
	got := make(chan string, 1)
	tg := listen(t, func(c net.Conn) {
		b := make([]byte, 9)
		io.ReadFull(c, b)
		got <- string(b)
		io.Copy(io.Discard, c)
	})
	c, err := (&Dialer{UI: &ui{}}).Plain(context.Background(), nil, tg, Telnet, "xterm", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	go func() {
		c.(Secret).WriteSecret([]byte("s3cret\r"))
		c.Write([]byte("x\r"))
	}()
	if s := readUntil(t, c, "x\r\n"); s != "\r\nx\r\n" {
		t.Fatalf("%q", s)
	}
	if s := <-got; s != "s3cret\r\x00x" {
		t.Fatalf("%q", s)
	}
}
