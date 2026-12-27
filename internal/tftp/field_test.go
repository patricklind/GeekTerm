package tftp

import (
	"bytes"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Equipment pauses while it makes what it sends.
func TestPausesInAnUpload(t *testing.T) {
	s, dir, list := open(t, true, "127.0.0.1")
	p := dial(t, s)
	p.say(opWrite, "tech\x00octet\x00")
	p.hear()
	p.say(opData, num(1)+strings.Repeat("a", 512))
	time.Sleep(1500 * time.Millisecond) // 15 s with the real times
	if op, b := p.hear(); op != opAck {
		t.Fatal("gave up", b)
	}
	p.say(opData, num(2)+"b")
	if e := <-list; e.State != "done" {
		t.Fatalf("%+v", e)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "tech")); len(b) != 513 {
		t.Error(len(b))
	}
	// It starts over from the same port, right after.
	at := time.Now()
	p.to = s.Addr()
	p.say(opWrite, "tech2\x00octet\x00")
	if op, _ := p.hear(); op != opAck && op != opData || time.Since(at) > 300*time.Millisecond {
		t.Error(op, time.Since(at))
	}
}

func TestStartsOver(t *testing.T) {
	s, dir, list := open(t, true, "127.0.0.1")
	p := dial(t, s)
	p.say(opWrite, "f\x00octet\x00")
	p.hear()
	p.say(opData, num(1)+strings.Repeat("a", 512))
	p.hear()
	p.to = s.Addr()
	p.say(opWrite, "f\x00octet\x00")
	for _, want := range []string{num(0), num(1)} {
		op, b := p.hear()
		for op == opAck && b != want {
			op, b = p.hear()
		}
		if op != opAck {
			t.Fatal(op, b)
		}
		p.say(opData, num(1)+"new")
	}
	if a, b := <-list, <-list; a.State != "failed" || b.State != "done" {
		t.Errorf("%+v %+v", a, b)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "f")); string(b) != "new" {
		t.Errorf("%q", b)
	}
}

func TestSizeProbeAndSmallThings(t *testing.T) {
	s, dir, list := open(t, false, "127.0.0.1")
	os.WriteFile(filepath.Join(dir, "a"), bytes.Repeat([]byte("x\n"), 9000), 0o600)
	p := dial(t, s)
	p.say(opRead, "a\x00octet\x00tsize\x000\x00")
	p.hear()
	p.say(opError, num(codeOption)+"enough\x00")
	if e := <-list; e.State != "done" || e.Error != errSize.Error() {
		t.Errorf("%+v", e)
	}
	p = dial(t, s)
	p.say(opRead, "a\x00netascii\x00tsize\x000\x00")
	if op, _ := p.hear(); op != opData {
		t.Error("said the file was empty")
	}
	p = dial(t, s)
	p.say(opRead, "a\x00octet\x00blksize\x0065464\x00")
	if _, b := p.hear(); b != "blksize\x008192\x00" {
		t.Errorf("%q", b)
	}
	p.say(opAck, num(0))
	if op, b := p.hear(); op != opData || len(b) != 8194 {
		t.Error(op, len(b))
	}
	// A stranger's error gets no answer.
	other := dial(t, s)
	other.to = p.to
	other.say(opError, num(0)+"x\x00")
	if op, _ := other.hear(); op != 0 {
		t.Error("answered an error")
	}
	for _, name := range []string{"cfg\u202etxt.exe", "a.", "a ", "a\x7f"} {
		if _, err := local(name); err == nil {
			t.Errorf("%q", name)
		}
	}
}

func TestOneCannotTakeAllOrFillTheLog(t *testing.T) {
	s, dir, list := open(t, false, "127.0.0.1")
	os.WriteFile(filepath.Join(dir, "a"), bytes.Repeat([]byte("x"), 9000), 0o600)
	busy := 0
	for range 12 {
		p := dial(t, s)
		p.say(opRead, "a\x00octet\x00")
		if op, _ := p.hear(); op == opError {
			busy++
		}
		if busy > 0 {
			break
		}
	}
	if busy == 0 {
		t.Error("no limit")
	}
	time.Sleep(time.Second)
	for range 200 {
		p := dial(t, s)
		p.say(opRead, "none\x00octet\x00")
		p.hear()
	}
	if n := len(list); n > 40 {
		t.Error(n, "events")
	}
}

// Equipment does not listen to another address than the one it asked.
func TestAnswersFromTheAddressAsked(t *testing.T) {
	addrs, _ := net.InterfaceAddrs()
	var own net.IP
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLoopback() && !n.IP.IsLinkLocalUnicast() {
			own = n.IP.To4()
			break
		}
	}
	if own == nil {
		t.Skip("only one address")
	}
	nets, _ := Networks("127.0.0.0/8 " + own.String())
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a"), []byte("x"), 0o600)
	s, err := Start(Options{Addr: ":0", Dir: dir, Allow: nets, retry: 100 * time.Millisecond, Emit: func(Event) {}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	c, err := net.ListenUDP("udp4", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	port := s.Addr().(*net.UDPAddr).Port
	for _, ip := range []net.IP{own, net.IPv4(127, 0, 0, 1)} {
		c.WriteTo([]byte("\x00\x01a\x00octet\x00"), &net.UDPAddr{IP: ip, Port: port})
		c.SetReadDeadline(time.Now().Add(time.Second))
		b := make([]byte, 600)
		_, from, err := c.ReadFromUDP(b)
		if err != nil {
			t.Fatal(ip, err)
		}
		if haveTarget && !from.IP.Equal(ip) {
			t.Error("asked", ip, "answered by", from.IP)
		}
		c.WriteTo(append([]byte{0, opAck}, b[2:4]...), from)
	}
}
