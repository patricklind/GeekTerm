package modem

import (
	"bytes"
	"errors"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// If the receiver is gone, a shell gets the rest of the file. It must not see
// a line end, or it would run each line.
func TestNothingToRunInAFile(t *testing.T) {
	script := bytes.Repeat([]byte("rm -rf x\n\x03\x04\x1a\x8a"), 500)
	_, sent, received := move(t, Z, []File{file("a.sh", script)}, func(b []byte) []byte {
		if !bytes.HasPrefix(b, []byte("**\x18B")) && bytes.ContainsAny(b, "\n\r\x03\x04\x1a") {
			t.Error("a line end")
		}
		return b
	}, nil)
	if sent != nil || received != nil {
		t.Fatal(sent, received)
	}
}

// slow is a line that takes everything at once, and delivers perSec bytes.
func slow(t *testing.T, body []byte, perSec int) (got *taken, sent, received error, shown []int64) {
	synctest.Test(t, func(t *testing.T) {
		near, a := pair()
		b, far := pair()
		var mu sync.Mutex
		var queue []byte
		over := make(chan struct{})
		go func() {
			for {
				select {
				case x := <-a.in:
					mu.Lock()
					queue = append(queue, x...)
					mu.Unlock()
				case <-over:
					return
				}
			}
		}()
		go func() {
			for {
				select {
				case <-time.After(100 * time.Millisecond):
					mu.Lock()
					n := min(len(queue), perSec/10)
					x := bytes.Clone(queue[:n])
					queue = queue[n:]
					mu.Unlock()
					if n > 0 {
						b.Write(x)
					}
				case x := <-b.in:
					a.Write(x)
				case <-over:
					return
				}
			}
		}()
		var wg sync.WaitGroup
		wg.Go(func() {
			sent = Send(near, Z, []File{file("ios.bin", body)}, func(_ string, done, _ int64) { shown = append(shown, done) })
		})
		wg.Go(func() {
			received = Receive(far, Z, "", func(o Offer) (Sink, error) { got = &taken{Offer: o}; return got, nil }, quiet)
		})
		wg.Wait()
		close(over)
	})
	return
}

func TestSlowLineBehindABigBuffer(t *testing.T) {
	body := noise(3, 400_000)
	got, sent, received, shown := slow(t, body, 960)
	if sent != nil || received != nil || !bytes.Equal(got.Bytes(), body) {
		t.Fatal(sent, received, got.Len())
	}
	if len(shown) < 20 || shown[2] > 40_000 {
		t.Error("the progress is not what has arrived", len(shown), shown[:min(5, len(shown))])
	}
}

func TestSkippedFileIsNotTheEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, b := pair()
		var sent error
		var wg sync.WaitGroup
		wg.Go(func() {
			sent = Send(a, Z, []File{file("old", noise(1, 90_000)), file("new", []byte("new"))}, quiet)
		})
		l := &link{line: b, tell: quiet}
		hear := func() header {
			for {
				if h, err := l.next(20 * time.Second); err == nil {
					return h
				}
			}
		}
		b.Write(hexHeader(header{typ: zRInit, b: [4]byte{3: canFull | canOvIO | canCRC32}}))
		for hear().typ != zFile {
		}
		l.packetZ()
		b.Write(hexHeader(at(zRPos, 0)))
		for hear().typ != zData {
		}
		b.Write(hexHeader(at(zSkip, 0))) // in the middle of it
		for hear().typ != zFile {
		}
		if d, _, _ := l.packetZ(); parseAbout(d).Name != "new" {
			t.Errorf("%q", d)
		}
		b.Write(hexHeader(at(zSkip, 0)))
		for hear().typ != zFin {
		}
		b.Write(hexHeader(at(zFin, 0)))
		wg.Wait()
		if !errors.Is(sent, ErrSkipped) || !strings.HasSuffix(sent.Error(), "old, new") {
			t.Error(sent)
		}
	})
}

// A boot loader starts what it got at once, and asks again with C.
func TestBootLoader(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, b := pair()
		body := noise(2, 3000)
		var sent error
		var rest []byte
		over := make(chan struct{})
		go func() {
			sent = Send(a, Y, []File{file("u-boot.bin", body)}, quiet)
			rest = a.left
			close(over)
		}()
		l := &link{line: b, tell: quiet}
		from := time.Now()
		b.Write([]byte("Ready for binary (ymodem) download\r\nCC"))
		l.packet(true, 5*time.Second)
		b.Write([]byte{ack, 'C'})
		var got []byte
		for bad := false; ; {
			_, data, end, err := l.packet(true, 5*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			if end {
				break
			}
			if len(got) == 1024 && !bad {
				bad = true
				b.Write([]byte("C"))
				continue
			}
			got = append(got, data...)
			b.Write([]byte{ack})
		}
		b.Write([]byte("\x06## Total Size\r\nCompiling\r\n"))
		<-over
		if sent != nil || !bytes.HasPrefix(got, body) || time.Since(from) > 7*time.Second {
			t.Error(sent, len(got), time.Since(from))
		}
		if !strings.Contains(string(rest), "Total Size") {
			t.Errorf("%q", rest)
		}
	})
}

func TestPromptAfterTheEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, b := pair()
		b.Write(append(hexHeader(at(zFin, 0)), "$ "...))
		if err := Receive(a, Z, "", nil, quiet); err != nil || string(a.left) != "$ " {
			t.Errorf("%v %q", err, a.left)
		}
	})
}

func TestReasonForStoppingIsKept(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, b := pair()
		b.Write([]byte("C"))
		time.AfterFunc(time.Second, func() { b.Write([]byte("\x18\x18\x18\b\bNot enough space\r\n")) })
		err := Send(a, X, []File{file("x", noise(1, 500))}, quiet)
		if !errors.Is(err, ErrCancelled) || string(a.left) != "Not enough space\r\n" || !Told(err, X, true) || Told(err, Z, true) {
			t.Errorf("%v %q", err, a.left)
		}
	})
}
