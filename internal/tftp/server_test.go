package tftp

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math/rand"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func open(t *testing.T, write bool, allow string) (*Server, string, chan Event) {
	t.Helper()
	dir, list := t.TempDir(), make(chan Event, 1000)
	nets, err := Networks(allow)
	if err != nil {
		t.Fatal(err)
	}
	s, err := Start(Options{Addr: "127.0.0.1:0", Dir: dir, Write: write, Allow: nets, retry: 100 * time.Millisecond, Emit: func(e Event) {
		if e.State != "running" {
			list <- e
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s, dir, list
}

type peer struct {
	net.PacketConn
	t  *testing.T
	to net.Addr
}

func dial(t *testing.T, s *Server) *peer {
	c, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return &peer{c, t, s.Addr()}
}

func (p *peer) say(op uint16, rest string) {
	p.WriteTo(append(binary.BigEndian.AppendUint16(nil, op), rest...), p.to)
}

// hear returns the next packet; op 0 when none came.
func (p *peer) hear() (uint16, string) {
	b := make([]byte, 70000)
	p.SetReadDeadline(time.Now().Add(400 * time.Millisecond))
	n, from, err := p.ReadFrom(b)
	if err != nil {
		return 0, ""
	}
	p.to = from
	return binary.BigEndian.Uint16(b), string(b[2:n])
}

func num(n int) string { return string([]byte{byte(n >> 8), byte(n)}) }

func TestGive(t *testing.T) {
	s, dir, list := open(t, false, "127.0.0.0/8")
	image := make([]byte, 40_000_000/1000*1)
	rand.New(rand.NewSource(1)).Read(image)
	os.WriteFile(filepath.Join(dir, "ios.bin"), image, 0o600)
	os.WriteFile(filepath.Join(dir, "even.bin"), image[:1024], 0o600)
	os.WriteFile(filepath.Join(dir, ".secret"), image[:10], 0o600)
	os.Mkdir(filepath.Join(dir, "sub"), 0o755)
	os.Symlink("/etc/hosts", filepath.Join(dir, "out"))

	p := dial(t, s)
	p.say(opRead, "/ios.bin\x00OCTET\x00blksize\x001468\x00tsize\x000\x00odd\x001\x00")
	if op, b := p.hear(); op != opOptions || b != "blksize\x001468\x00tsize\x0040000\x00" {
		t.Fatalf("%d %q", op, b)
	}
	p.say(opAck, num(0))
	var got []byte
	for n := 1; ; n++ {
		op, b := p.hear()
		if op != opData || b[:2] != num(n) {
			t.Fatalf("%d %q", op, b[:2])
		}
		if n == 3 { // the answer is lost, and it comes again
			if _, again := p.hear(); again != b {
				t.Fatal("not sent again")
			}
		}
		got = append(got, b[2:]...)
		p.say(opAck, num(n-1)) // a late one changes nothing
		p.say(opAck, num(n))
		if len(b)-2 < 1468 {
			break
		}
	}
	if !bytes.Equal(got, image) {
		t.Fatal("not the same")
	}
	if e := <-list; e.State != "done" || e.Done != 40000 || e.Peer != "127.0.0.1" {
		t.Fatalf("%+v", e)
	}
	// A file that fills its last packet ends with an empty one.
	p = dial(t, s)
	p.say(opRead, "even.bin\x00octet\x00")
	for n, size := range []int{512, 512, 0} {
		if op, b := p.hear(); op != opData || len(b)-2 != size {
			t.Fatal(op, len(b))
		}
		p.say(opAck, num(n+1))
	}
	<-list
	for name, code := range map[string]int{"none": codeMissing, "../x": codeDenied, `..\..\x`: codeDenied, "a/../../x": codeDenied, ".secret": codeDenied, "sub/.x": codeDenied, "sub": codeDenied, "C:/x": codeDenied, "out": codeOther, "": codeDenied} {
		p := dial(t, s)
		p.say(opRead, name+"\x00octet\x00")
		op, b := p.hear()
		if op != opError || int(b[1]) != code || strings.Contains(b, dir) {
			t.Errorf("%q: %d %q", name, op, b)
		}
		if e := <-list; e.State != "failed" || strings.Contains(e.Error, dir) {
			t.Errorf("%+v", e)
		}
	}
	p = dial(t, s)
	p.say(opWrite, "new\x00octet\x00")
	if op, b := p.hear(); op != opError || b[1] != codeDenied {
		t.Error("took a file", op, b)
	}
}

func TestTake(t *testing.T) {
	s, dir, list := open(t, true, "127.0.0.1")
	p := dial(t, s)
	p.say(opWrite, "sw1-confg\x00netascii\x00tsize\x00514\x00")
	if op, b := p.hear(); op != opOptions || b != "tsize\x00514\x00" {
		t.Fatalf("%d %q", op, b)
	}
	first := strings.Repeat("a", 511) + "\r"
	p.say(opData, num(1)+first)
	p.hear()
	p.say(opData, num(1)+first) // twice
	p.say(opData, num(2)+"\nend\r\x00")
	for {
		if op, b := p.hear(); op != opAck {
			t.Fatal(op)
		} else if b == num(2) {
			break
		}
	}
	p.say(opData, num(2)+"\nend\r\x00") // the last answer was lost
	if op, b := p.hear(); op != opAck || b != num(2) {
		t.Error("no answer after the end", op)
	}
	if e := <-list; e.State != "done" || !e.Up {
		t.Fatalf("%+v", e)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "sw1-confg")); string(b) != first[:511]+"\nend\r" {
		t.Fatalf("%q", b)
	}
	if i, err := os.Stat(filepath.Join(dir, "sw1-confg")); err != nil || runtime.GOOS != "windows" && i.Mode().Perm() != 0o600 {
		t.Error("others can read it", i, err)
	}
	// It is never replaced, and one that is not whole goes away.
	p = dial(t, s)
	p.say(opWrite, "sw1-confg\x00octet\x00")
	if op, b := p.hear(); op != opError || b[1] != codeExists {
		t.Fatal(op, b)
	}
	<-list
	p = dial(t, s)
	p.say(opWrite, "half\x00octet\x00")
	p.hear()
	p.say(opData, num(1)+first)
	if e := <-list; e.State != "failed" || e.Error != errSilent.Error() {
		t.Fatalf("%+v", e)
	}
	if l, _ := os.ReadDir(dir); len(l) != 1 {
		t.Error(l)
	}
}

func TestStrangers(t *testing.T) {
	s, dir, list := open(t, true, "10.0.0.0/8, 192.168.1.7")
	os.WriteFile(filepath.Join(dir, "a"), []byte("x"), 0o600)
	p := dial(t, s)
	for range 5 {
		p.say(opRead, "a\x00octet\x00")
	}
	if op, _ := p.hear(); op != 0 {
		t.Error("answered")
	}
	if e := <-list; e.State != "refused" || len(list) > 0 {
		t.Error(e, len(list))
	}
	for _, bad := range []string{"", "10.0.0.0/99", "host"} {
		if _, err := Networks(bad); err == nil {
			t.Errorf("%q", bad)
		}
	}
	if n, _ := Networks("::1 10.1.2.3/8"); len(n) != 2 || !n[1].Contains(netip.MustParseAddr("10.9.9.9")) {
		t.Error(n)
	}
}

// Another port must not be able to take over a transfer.
func TestOtherPortIsIgnored(t *testing.T) {
	s, dir, list := open(t, false, "127.0.0.1")
	os.WriteFile(filepath.Join(dir, "a"), bytes.Repeat([]byte("x"), 600), 0o600)
	p, other := dial(t, s), dial(t, s)
	p.say(opRead, "a\x00octet\x00")
	p.hear()
	other.to = p.to
	other.say(opAck, num(1))
	if op, b := other.hear(); op != opError || b[1] != codeUnknown {
		t.Error(op, b)
	}
	p.say(opAck, num(1))
	if op, _ := p.hear(); op != opData {
		p.hear()
	}
	p.say(opAck, num(2))
	if e := <-list; e.State != "done" {
		t.Errorf("%+v", e)
	}
}

func TestCloseStopsTransfers(t *testing.T) {
	s, dir, _ := open(t, true, "127.0.0.1")
	p := dial(t, s)
	p.say(opWrite, "half\x00octet\x00")
	p.hear()
	from := time.Now()
	s.Close()
	if l, _ := os.ReadDir(dir); len(l) != 0 || time.Since(from) > time.Second {
		t.Error(l, time.Since(from))
	}
}

// The system's own client, where there is one.
func TestSystemClient(t *testing.T) {
	bin, err := exec.LookPath("tftp")
	if err != nil {
		t.Skip("no tftp here")
	}
	s, dir, _ := open(t, true, "127.0.0.1")
	image := make([]byte, 300_000)
	rand.New(rand.NewSource(2)).Read(image)
	os.WriteFile(filepath.Join(dir, "a.bin"), image, 0o600)
	os.WriteFile(filepath.Join(dir, "t.cfg"), []byte("one\ntwo\r\n"), 0o600)
	work := t.TempDir()
	_, port, _ := net.SplitHostPort(s.Addr().String())
	run := func(lines string) {
		c := exec.Command(bin, "127.0.0.1", port)
		c.Dir, c.Stdin = work, strings.NewReader(lines)
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
	}
	run("mode netascii\nget t.cfg\nquit\n")
	run(fmt.Sprintln("mode binary\nget a.bin\nput a.bin back.bin\nblocksize 1400\nget a.bin b.bin\nquit"))
	for _, p := range []string{filepath.Join(work, "a.bin"), filepath.Join(work, "b.bin"), filepath.Join(dir, "back.bin")} {
		if b, err := os.ReadFile(p); err != nil || !bytes.Equal(b, image) {
			t.Error(p, len(b), err)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(work, "t.cfg")); string(b) != "one\ntwo\r\n" {
		t.Errorf("%q", b)
	}
}

func FuzzAsked(f *testing.F) {
	f.Add([]byte("\x00\x01a\x00octet\x00blksize\x008\x00"))
	s := &Server{o: Options{Emit: func(Event) {}}, busy: map[string]*asking{}}
	f.Fuzz(func(t *testing.T, b []byte) {
		s.asked(b, &net.UDPAddr{IP: net.IPv4(1, 2, 3, 4), Port: 5}, netip.Addr{}) // nobody is allowed
		if n, err := local(string(b)); err == nil && (!filepath.IsLocal(n) || strings.HasPrefix(n, ".")) {
			t.Fatalf("%q", n)
		}
	})
}
