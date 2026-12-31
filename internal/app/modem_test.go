package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/modem"
	"github.com/geekterm/geekterm/internal/sessions"
)

// socket is the equipment's side of a line.
type socket struct {
	net.Conn
	left []byte
}

func (s *socket) Read(b []byte, wait time.Duration) (int, error) {
	if len(s.left) > 0 {
		n := copy(b, s.left)
		s.left = s.left[n:]
		return n, nil
	}
	s.SetReadDeadline(time.Now().Add(max(wait, time.Millisecond)))
	n, err := s.Conn.Read(b)
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return 0, modem.ErrSilent
	}
	return n, err
}
func (s *socket) Write(b []byte) error { _, err := s.Conn.Write(b); return err }
func (s *socket) Unread(b []byte)      { s.left = append(bytes.Clone(b), s.left...) }

type kept struct{ bytes.Buffer }

func (*kept) Close(bool) error { return nil }

func TestModem(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	c, err := NewCore(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	defer cancel()
	image := make([]byte, 300_000)
	rand.New(rand.NewSource(1)).Read(image)
	dir, got, sent := t.TempDir(), make(chan string, 20), make(chan error, 20)
	nothing := func(string, int64, int64) {}

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		n, err := l.Accept()
		if err != nil {
			return
		}
		s := &socket{Conn: n}
		take := func(p string) error {
			return modem.Receive(s, p, "x", func(o modem.Offer) (modem.Sink, error) {
				k := &kept{}
				t.Cleanup(func() { got <- o.Name + ":" + fmt.Sprint(bytes.Equal(k.Bytes(), image)) })
				return k, nil
			}, nothing)
		}
		var line []byte
		for fmt.Fprint(n, "sw1#"); ; {
			var b [1]byte
			if _, err := s.Read(b[:], time.Minute); err != nil {
				return
			}
			if b[0] != '\r' {
				line = append(line, b[0])
				continue
			}
			cmd := string(line)
			line = nil
			fmt.Fprint(n, cmd+"\r\n")
			how, p, _ := strings.Cut(cmd, " ")
			switch how {
			case "sz":
				err = modem.Send(s, p, []modem.File{{Name: "/flash/ios.bin", Size: int64(len(image)), Time: time.Unix(5000, 0), Body: bytes.NewReader(image)}}, nothing)
				sent <- err
			case "rz":
				err = take(p)
			case "raw":
				b := make([]byte, len(image))
				_, err = io.ReadFull(n, b)
				got <- fmt.Sprint("raw:", bytes.Equal(b, image))
			}
			fmt.Fprintf(n, "ended %v\r\nsw1#", err)
		}
	}()
	port := l.Addr().(*net.TCPAddr).Port
	x := &sessions.Session{Name: "sw1", Protocol: sessions.ProtocolTCP, Host: "127.0.0.1", Settings: sessions.Settings{Port: &port, AllowPlaintext: true}}
	if err := c.Sessions.Save(ctx, x); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var screen bytes.Buffer
	calls := make(chan string, 20)
	w := &tube{ctx: ctx, in: make(chan []byte, 10), term: make(chan string, 1), seen: func(b []byte) {
		mu.Lock()
		defer mu.Unlock()
		if b[0] == 0 {
			screen.Write(b[1:])
		} else if bytes.Contains(b, []byte(`"type":"modem"`)) {
			calls <- string(b[1:])
		}
	}}
	w.in <- fmt.Appendf(nil, "\x01"+`{"type":"open","sessionId":%q,"cols":80,"rows":24}`, x.ID)
	go c.Engine.Serve(w)
	term := <-w.term
	events := make(chan ModemEvent, 1000)
	s := NewModemService(c, NewFileService(c))
	s.emit = func(e ModemEvent) {
		if e.State != "running" {
			events <- e
		}
	}
	until := func(want string) {
		t.Helper()
		for end := time.Now().Add(15 * time.Second); ; time.Sleep(5 * time.Millisecond) {
			mu.Lock()
			ok := strings.Contains(screen.String(), want)
			if ok {
				screen.Reset()
			}
			text := screen.String()
			mu.Unlock()
			if ok {
				return
			}
			if time.Now().After(end) {
				t.Fatalf("no %q in %q", want, text)
			}
		}
	}
	typed := func(b string) { w.in <- append([]byte{0}, b...) }
	// The device can answer before the terminal has noted that all is sent.
	ready := func() {
		t.Helper()
		for end := time.Now().Add(15 * time.Second); s.usable(term) != nil; time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal(s.usable(term))
			}
		}
	}
	until("sw1#")

	// Zmodem is noticed, and the file comes with its name and time.
	typed("sz zmodem\r")
	if call := <-calls; !strings.Contains(call, "receive") {
		t.Fatal(call)
	}
	ready()
	if err := s.receive(term, modem.Z, "", dir); err != nil {
		t.Fatal(err)
	}
	if err := s.receive(term, modem.Z, "", dir); err == nil {
		t.Error("two transfers in one terminal")
	}
	e := <-events
	if e.State != "done" || len(e.Saved) != 1 || e.Saved[0] != "ios.bin" || e.Folder != dir {
		t.Fatalf("%+v", e)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "ios.bin")); !bytes.Equal(b, image) {
		t.Fatal("not the same file")
	}
	if at, err := s.folder(e.ID); err != nil || at != dir {
		t.Error(at, err)
	}
	if at, err := s.folder(dir); err == nil {
		t.Error("a path was taken for a transfer:", at)
	}
	until("ended <nil>\r\nsw1#")

	// The other way, while the user types.
	path := filepath.Join(dir, "ios.bin")
	typed("rz ymodem\r")
	time.Sleep(50 * time.Millisecond)
	ready()
	if err := s.send(term, modem.Y, []string{path}); err != nil {
		t.Fatal(err)
	}
	typed("reload\r")
	if e := <-events; e.State != "done" {
		t.Fatalf("%+v", e)
	}
	until("ended <nil>\r\nsw1#")
	typed("raw\r")
	time.Sleep(50 * time.Millisecond)
	ready()
	if err := s.send(term, raw, []string{path}); err != nil {
		t.Fatal(err)
	}
	if e := <-events; e.State != "done" {
		t.Fatalf("%+v", e)
	}
	until("ended <nil>\r\nsw1#")

	// Stopped: nothing is left behind, and the terminal works again.
	typed("sz zmodem\r")
	<-calls
	ready()
	s.receive(term, modem.Z, "", dir)
	s.mu.Lock()
	var id string
	for id = range s.runs {
	}
	s.mu.Unlock()
	s.Stop(id)
	if e := <-events; e.State != "stopped" || len(e.Saved) != 0 {
		t.Fatalf("%+v", e)
	}
	typed("\r") // what the stop left on the line
	until("sw1#")
	if list, _ := os.ReadDir(dir); len(list) != 1 {
		t.Error(list)
	}
	for len(sent) > 0 {
		<-sent
	}
	typed("sz zmodem\r")
	<-calls
	ready()
	if err := s.Refuse(term); err != nil {
		t.Fatal(err)
	}
	// Not from the screen: what comes at once is thrown away with the call.
	select {
	case err := <-sent:
		if !errors.Is(err, modem.ErrCancelled) {
			t.Error(err)
		}
	case <-time.After(15 * time.Second):
		t.Error("the other end was not told")
	}
}

func TestReadText(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.cfg")
	os.WriteFile(p, []byte("\uFEFFvlan 10\r\n name æ\n"), 0o600)
	if x, err := readText(p); err != nil || x.Text != "vlan 10\r\n name æ\n" || x.Name != "a.cfg" {
		t.Error(x, err)
	}
	for _, bad := range []string{"a\x1b[2J", "\xff\xfe", "a\x00"} {
		os.WriteFile(p, []byte(bad), 0o600)
		if _, err := readText(p); err == nil {
			t.Errorf("%q", bad)
		}
	}
}
