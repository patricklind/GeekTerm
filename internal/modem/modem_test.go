package modem

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// wire is one end of a line. spoil may change what is sent.
type wire struct {
	in, out chan []byte
	left    []byte
	spoil   func([]byte) []byte
	stop    chan struct{}
}

func pair() (*wire, *wire) {
	a, b, stop := make(chan []byte, 1000), make(chan []byte, 1000), make(chan struct{})
	return &wire{in: a, out: b, stop: stop}, &wire{in: b, out: a, stop: stop}
}

func (w *wire) Read(b []byte, wait time.Duration) (int, error) {
	if len(w.left) == 0 {
		select {
		case w.left = <-w.in:
		default:
			if wait <= 0 {
				return 0, ErrSilent
			}
			select {
			case w.left = <-w.in:
			case <-w.stop:
				return 0, io.ErrClosedPipe
			case <-time.After(wait):
				return 0, ErrSilent
			}
		}
	}
	n := copy(b, w.left)
	w.left = w.left[n:]
	return n, nil
}

func (w *wire) Write(b []byte) error {
	b = bytes.Clone(b)
	if w.spoil != nil {
		b = w.spoil(b)
	}
	if len(b) == 0 {
		return nil
	}
	select {
	case w.out <- b:
		return nil
	case <-w.stop:
		return io.ErrClosedPipe
	}
}

func (w *wire) Unread(b []byte) { w.left = append(bytes.Clone(b), w.left...) }

type taken struct {
	Offer
	bytes.Buffer
	done, closed bool
}

func (t *taken) Close(done bool) error { t.done, t.closed = done, true; return nil }

func quiet(string, int64, int64) {}

func file(name string, b []byte) File {
	return File{Name: name, Size: int64(len(b)), Time: time.Unix(1_700_000_000, 0), Body: bytes.NewReader(b)}
}

func noise(seed uint64, n int) []byte {
	r, b := rand.New(rand.NewPCG(seed, 1)), make([]byte, n)
	for i := range b {
		b[i] = byte(r.Uint32())
	}
	return b
}

// move sends files from one end to the other in time that is not real.
func move(t *testing.T, protocol string, files []File, toReceiver, toSender func([]byte) []byte) (got []*taken, sent, received error) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		a, b := pair()
		a.spoil, b.spoil = toReceiver, toSender
		var wg sync.WaitGroup
		wg.Go(func() { sent = Send(a, protocol, files, quiet) })
		wg.Go(func() {
			received = Receive(b, protocol, "given", func(o Offer) (Sink, error) {
				x := &taken{Offer: o}
				got = append(got, x)
				return x, nil
			}, quiet)
			if received != nil {
				Abort(b)
			}
		})
		wg.Wait()
	})
	return
}

func TestTransfers(t *testing.T) {
	all := make([]byte, 256*20)
	for i := range all {
		all[i] = byte(i)
	}
	for _, protocol := range []string{X, XK, Y, Z, K, K7} {
		for _, body := range [][]byte{nil, []byte("x"), all[:128], all[:1024], all, noise(1, 100_001)} {
			t.Run(fmt.Sprint(protocol, len(body)), func(t *testing.T) {
				got, sent, received := move(t, protocol, []File{file("run æ.cfg", body)}, nil, nil)
				if sent != nil || received != nil || len(got) != 1 || !got[0].done {
					t.Fatal(sent, received, len(got))
				}
				b := got[0].Bytes()
				if protocol == X || protocol == XK {
					// It has no length, so the last packet is filled up.
					if len(b) < len(body) || len(b)-len(body) >= 128 || strings.Trim(string(b[len(body):]), "\x1a") != "" {
						t.Fatal("length", len(b))
					}
					b = b[:len(body)]
				} else if got[0].Name != "run æ.cfg" || got[0].Size != int64(len(body)) || got[0].Time.Unix() != 1_700_000_000 {
					t.Fatalf("%+v", got[0].Offer)
				}
				if !bytes.Equal(b, body) {
					t.Fatal("not the same")
				}
			})
		}
	}
}

func TestSeveralFiles(t *testing.T) {
	for _, protocol := range []string{Y, Z, K, K7} {
		got, sent, received := move(t, protocol, []File{file("a", []byte("one")), file(strings.Repeat("long", 60), nil), file("c", noise(3, 5000))}, nil, nil)
		if sent != nil || received != nil || len(got) != 3 || got[0].String() != "one" || got[2].Len() != 5000 || !got[2].done {
			t.Fatal(protocol, sent, received, len(got))
		}
	}
	if Send(nil, X, []File{{}, {}}, quiet) == nil {
		t.Fatal("two files with XMODEM")
	}
}

// Damage must never go unnoticed, and is repaired when there is not too much.
func TestNoisyLine(t *testing.T) {
	body := noise(7, 60_000)
	for _, protocol := range []string{X, XK, Y, Z, K, K7} {
		for seed := range uint64(25) {
			noisy := func(r *rand.Rand, b []byte) []byte {
				switch r.IntN(25) {
				case 0:
					b[r.IntN(len(b))] ^= 1 << r.IntN(8)
				case 1:
					return b[:r.IntN(len(b))]
				case 2:
					// ZMODEM does not number its packets, so a gap that begins
					// and ends exactly between two of them cannot be seen. A
					// line does not lose bytes like that.
					if protocol == Z && len(b) > 100 {
						return b[:len(b)-1-r.IntN(4)]
					}
					return nil
				}
				return b
			}
			ra, rb := rand.New(rand.NewPCG(seed, 2)), rand.New(rand.NewPCG(seed, 3))
			hurt := func(b []byte) []byte { return noisy(ra, b) }
			back := func(b []byte) []byte { return noisy(rb, b) }
			if protocol == X || protocol == XK {
				back = nil
			}
			got, sent, received := move(t, protocol, []File{file("f", body)}, hurt, back)
			for _, x := range got {
				if x.done && !bytes.Equal(x.Bytes()[:min(x.Len(), len(body))], body) {
					t.Fatal(protocol, seed, "damaged file taken as whole")
				}
				if !x.closed {
					t.Fatal("left open")
				}
			}
			if protocol != X && protocol != XK && protocol != Y && (sent != nil || received != nil) {
				t.Error(protocol, seed, sent, received)
			}
		}
	}
}

// Headers as other programs write them.
func TestKnownHeaders(t *testing.T) {
	if crc16([]byte("123456789")) != 0x31c3 {
		t.Fatal("crc16")
	}
	for h, want := range map[header]string{
		at(zRQInit, 0):                     "**\x18B00000000000000\r\n\x11",
		{typ: zRInit, b: [4]byte{3: 0x23}}: "**\x18B0100000023be50\r\n\x11",
		at(zFin, 0):                        "**\x18B0800000000022d\r\n",
	} {
		if got := string(hexHeader(h)); got != want {
			t.Errorf("%q", got)
		}
	}
}

func talk(t *testing.T, say string, do func(l Line) error) (out string, err error) {
	synctest.Test(t, func(t *testing.T) {
		a, b := pair()
		a.out <- []byte(say)
		err = do(b)
		close(b.out)
		for x := range b.out {
			out += string(x)
		}
	})
	return
}

func TestRemoteCommandIsRefused(t *testing.T) {
	made := false
	out, err := talk(t, string(hexHeader(header{typ: zCommand}))+"rm -rf ~", func(l Line) error {
		return Receive(l, Z, "", func(Offer) (Sink, error) { made = true; return nil, errors.New("no") }, quiet)
	})
	if err == nil || made || strings.Contains(out, "rm") {
		t.Fatal(err, made, out)
	}
}

func TestCancelledAndSilent(t *testing.T) {
	for _, p := range []string{X, Y, Z, K, K7} {
		for _, up := range []bool{false, true} {
			do := func(l Line) error {
				if up {
					return Send(l, p, []File{file("a", []byte("x"))}, quiet)
				}
				return Receive(l, p, "a", func(Offer) (Sink, error) { return &taken{}, nil }, quiet)
			}
			cancel := strings.Repeat("\x18", 10)
			if p == K || p == K7 {
				cancel = string(kpack('E', 0, nil, 1)) + "\r"
			}
			if _, err := talk(t, cancel, do); !errors.Is(err, ErrCancelled) {
				t.Error(p, up, err)
			}
			if _, err := talk(t, "Copy starts. Send now\r\n", do); !errors.Is(err, ErrSilent) {
				t.Error(p, up, "silent", err)
			}
		}
	}
}

// What follows a transfer belongs to the terminal.
func TestTheRestIsGivenBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, b := pair()
		go func() {
			if err := Send(a, Z, []File{file("a", []byte("x"))}, quiet); err != nil {
				t.Error(err)
			}
			a.Write([]byte("$ "))
		}()
		if err := Receive(b, Z, "", func(Offer) (Sink, error) { return &taken{}, nil }, quiet); err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, 10)
		if n, _ := b.Read(buf, time.Second); string(buf[:n]) != "$ " {
			t.Fatalf("%q", buf[:n])
		}
	})
}

// A receiver with little room, 16 bit checks and escaped control characters.
func TestSmallReceiver(t *testing.T) {
	body := noise(9, 5000)
	var got []byte
	synctest.Test(t, func(t *testing.T) {
		a, b := pair()
		go func() {
			l := &link{line: b, tell: quiet}
			say := func(h header) { l.sayHex(h) }
			ready := header{typ: zRInit, b: [4]byte{0x00, 0x08, 0, escCtl | canFull}}
			say(ready)
			for {
				h, err := l.next(time.Minute)
				if err != nil {
					return
				}
				switch h.typ {
				case zFile:
					l.packetZ()
					say(at(zRPos, 0))
				case zData:
					for n := 0; ; {
						p, end, err := l.packetZ()
						if err != nil {
							t.Error(err)
							return
						}
						got = append(got, p...)
						if n += len(p); n > 2048 {
							t.Error("more than there is room for")
						}
						if end == crcW {
							say(at(zAck, int64(len(got))))
						}
						if end == crcW || end == crcE {
							break
						}
					}
				case zEOF:
					say(ready)
				case zFin:
					say(h)
					return
				}
			}
		}()
		if err := Send(a, Z, []File{file("a", body)}, quiet); err != nil {
			t.Fatal(err)
		}
	})
	if !bytes.Equal(got, body) {
		t.Fatal(len(got))
	}
}

func TestWatch(t *testing.T) {
	for in, want := range map[string]string{
		"rz\r**\x18B00000000000000\r\x8a\x11": "receive", "**\x18B0100000023be50": "send",
		"** B00": "", "ls **\r\n": "", "**\x18B05": "",
	} {
		for cut := range len(in) {
			var w Watch
			got := w.See([]byte(in[:cut]))
			if x := w.See([]byte(in[cut:])); got == "" {
				got = x
			}
			if got != want {
				t.Errorf("%q at %d: %q", in, cut, got)
			}
		}
	}
}

func FuzzReceive(f *testing.F) {
	f.Add([]byte("**\x18B00000000000000\r\n"), byte(3))
	f.Add([]byte("\x01\x00\xff"), byte(2))
	f.Fuzz(func(t *testing.T, b []byte, p byte) {
		protocol := []string{X, XK, Y, Z, K, K7}[p%6]
		if len(b) == 0 {
			return
		}
		talk(t, string(b), func(l Line) error {
			return Receive(l, protocol, "x", func(Offer) (Sink, error) { return &taken{}, nil }, quiet)
		})
		talk(t, string(b), func(l Line) error {
			return Send(l, protocol, []File{file("a", []byte("hello"))}, quiet)
		})
	})
}

// rz may be gone before its last answer is on its way. A shell then has the
// line, and to that the end of a file is a user who logs out.
func TestReceiverLeavesWithoutAnAnswer(t *testing.T) {
	for _, x := range []struct {
		name    string
		answers []string // to each end that is sent
		ends    int
		shown   string
		err     error
	}{
		{"prompt", []string{"\xf2END0\r\nC:\\> "}, 1, "END0\r\nC:\\> ", ErrUnsaid},
		{"message before the answer", []string{"%LINK-3-UPDOWN\r\n\x06"}, 1, "%LINK-3-UPDOWN\r\n", nil},
		{"lost end", []string{"", "\x06"}, 2, "", nil},
		{"asked again", []string{"\x15", "\x06after"}, 2, "after", nil},
		{"message, then asked again", []string{"%LINK-3-UPDOWN\r\n\x15", "\x06"}, 2, "", nil},
		{"no room", []string{"%Error writing flash\r\n\x18\x18\x18"}, 1, "%Error writing flash\r\n", ErrCancelled},
	} {
		t.Run(x.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a, b := pair()
				ends := 0
				go func() {
					b.Write([]byte{nak})
					for {
						select {
						case p := <-b.in:
							if !bytes.Equal(p, []byte{eot}) {
								b.Write([]byte{ack})
								continue
							}
							if ends++; ends <= len(x.answers) {
								time.Sleep(time.Second)
								b.Write([]byte(x.answers[ends-1]))
							}
						case <-b.stop:
							return
						}
					}
				}()
				err := Send(a, X, []File{file("f", noise(3, 300))}, quiet)
				synctest.Wait()
				if !errors.Is(err, x.err) || ends != x.ends {
					t.Errorf("%v, the end was sent %d times", err, ends)
				}
				if string(a.left) != x.shown {
					t.Errorf("shown: %q", a.left)
				}
				close(a.stop)
			})
		})
	}
}
