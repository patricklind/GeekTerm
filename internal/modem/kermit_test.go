package modem

import (
	"bytes"
	"errors"
	"math/bits"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// A line that only carries seven bits, with the eighth always set or never.
func TestKermitSevenBits(t *testing.T) {
	body := noise(5, 20_000)
	for name, bit := range map[string]func([]byte) []byte{
		"none": func(b []byte) []byte {
			for i := range b {
				b[i] &= 0x7f
			}
			return b
		},
		"mark": func(b []byte) []byte {
			for i := range b {
				b[i] |= 0x80
			}
			return b
		},
	} {
		got, sent, received := move(t, K7, []File{file("æ", body)}, bit, bit)
		if sent != nil || received != nil || len(got) != 1 || got[0].Name != "æ" || !bytes.Equal(got[0].Bytes(), body) {
			t.Error(name, sent, received)
		}
	}
	// Not told, it must not end as a file that looks whole.
	got, sent, _ := move(t, K, []File{file("a", body)}, func(b []byte) []byte {
		for i := range b {
			b[i] &= 0x7f
		}
		return b
	}, nil)
	if sent == nil || len(got) > 0 && got[0].done {
		t.Error(sent)
	}
}

// far plays the other end: it is given each packet and says what to answer.
func far(t *testing.T, do func(Line) error, first string, answer func(kpacket) string) error {
	var err error
	synctest.Test(t, func(t *testing.T) {
		a, b := pair()
		if first != "" {
			a.out <- []byte(first)
		}
		go func() {
			l := newKermit(&link{line: a}, false)
			for {
				p, err := l.read(time.Now().Add(time.Hour))
				if errors.Is(err, errBad) {
					t.Error("damaged")
				} else if err != nil {
					return
				}
				l.agreed = true
				if s := answer(p); s != "" {
					a.Write([]byte(s))
				}
			}
		}()
		err = do(b)
		close(b.stop)
	})
	return err
}

func say(typ byte, seq int, data string) string {
	return string(kpack(typ, seq, []byte(data), 1)) + "\r"
}

// An old one says little: no long packets, no attributes, the simple check,
// no counts, and packets of 40 letters.
func TestKermitOldReceiver(t *testing.T) {
	var got []byte
	k := newKermit(&link{}, false)
	kinds := ""
	err := far(t, func(l Line) error {
		return Send(l, K, []File{file("run.cfg", []byte(strings.Repeat("a", 30)+"#&~\r\n\x01\xff"+strings.Repeat("bc", 50)))}, quiet)
	}, "", func(p kpacket) string {
		if !strings.HasSuffix(kinds, string(p.typ)) {
			kinds += string(p.typ)
		}
		if n := len(p.data) + 3; p.typ != 'S' && n > 40 {
			t.Error("too long", n)
		}
		switch p.typ {
		case 'S':
			return say('Y', p.seq, "H* @-#N1")
		case 'F':
			if string(p.data) != "run.cfg" {
				t.Errorf("%q", p.data)
			}
		case 'D':
			b, err := k.decode(p.data)
			if err != nil {
				t.Error(err)
			}
			got = append(got, b...)
		}
		return say('Y', p.seq, "")
	})
	if err != nil || kinds != "SFDZB" || string(got) != strings.Repeat("a", 30)+"#&~\r\n\x01\xff"+strings.Repeat("bc", 50) {
		t.Fatalf("%v %s %q", err, kinds, got)
	}
}

func TestKermitAnswers(t *testing.T) {
	send := func(l Line) error {
		return Send(l, K, []File{file("a", []byte("one")), file("b", []byte("two"))}, quiet)
	}
	const can = "~* @-#Y1~*"
	for name, x := range map[string]struct {
		at   byte
		say  func(kpacket) string
		want string
	}{
		"refused":  {'A', func(p kpacket) string { return say('Y', p.seq, "N1") }, ErrSkipped.Error() + ": a, b"},
		"enough":   {'D', func(p kpacket) string { return say('Y', p.seq, "Z") }, ErrSkipped.Error() + ": a"},
		"one less": {'D', func(p kpacket) string { return say('Y', p.seq, "X") }, ErrSkipped.Error() + ": a, b"},
		"error":    {'D', func(p kpacket) string { return say('E', p.seq, "disk full") }, ErrCancelled.Error() + ": disk full"},
		// The next one is asked for, so this has been taken.
		"next":        {'D', func(p kpacket) string { return say('N', p.seq+1, "") }, ""},
		"no last":     {'B', func(p kpacket) string { return "" }, ""},
		"its shell":   {'B', func(p kpacket) string { return "$ " }, ""},
		"old answers": {'D', func(p kpacket) string { return say('Y', p.seq-1, "") + say('Y', p.seq, "") }, ""},
		"echo":        {'D', func(p kpacket) string { return say('D', p.seq, "x") + say('Y', p.seq, "") }, ""},
		"message":     {'D', func(p kpacket) string { return "%LINK-3-UPDOWN: up\r\n" + say('Y', p.seq, "") }, ""},
	} {
		err := far(t, send, "", func(p kpacket) string {
			if p.typ == x.at {
				return x.say(p)
			}
			if p.typ == 'S' {
				return say('Y', p.seq, can)
			}
			return say('Y', p.seq, "")
		})
		if got := map[bool]string{true: ""}[err == nil]; err != nil && err.Error() != x.want || err == nil && x.want != got {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Text files come with two characters at the end of a line, as the protocol
// has it, and are saved with one.
func TestKermitReceivesText(t *testing.T) {
	for _, x := range []struct {
		about, want string
		size        int64
	}{
		{"\"!A1\"12#120240102 03:04:05", "ab\ncd\r\ne\r", 12},
		{"\"\"B8!!1", "ab\r\ncd\r\r\ne\r", 1024},
		{"", "ab\r\ncd\r\r\ne\r", -1},
		{"1", "ab\r\ncd\r\r\ne\r", -1},
		{"1~9", "ab\r\ncd\r\r\ne\r", -1},
	} {
		var got taken
		steps := []string{say('S', 0, "~* @-#N1 *"), say('F', 1, "dir/a.txt")}
		if x.about != "" {
			steps = append(steps, say('A', 2, x.about))
		}
		for _, d := range []string{"ab#M", "#Jcd#M#M#J", "e#M"} {
			steps = append(steps, say('D', len(steps), d))
		}
		steps = append(steps, say('Z', len(steps), ""), say('B', len(steps)+1, ""))
		next := 1
		err := far(t, func(l Line) error {
			return Receive(l, K, "", func(o Offer) (Sink, error) { got.Offer = o; return &got, nil }, quiet)
		}, steps[0], func(p kpacket) string {
			if p.typ == 'Y' && p.seq == next-1 && next < len(steps) {
				next++
				return steps[next-1]
			}
			return ""
		})
		if err != nil || !got.done || got.String() != x.want || got.Size != x.size || got.Name != "dir/a.txt" || x.size == 12 && got.Time.Format("2006-01-02 15:04:05") != "2024-01-02 03:04:05" {
			t.Errorf("%q: %v %q %+v", x.about, err, got.String(), got.Offer)
		}
	}
}

// The receiver dies in the middle. What a shell gets instead must not have a
// line end in it, or it would run a piece of the file.
func TestKermitReceiverDies(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, b := pair()
		var shell []byte
		dead := false
		gone := make(chan struct{})
		go func() {
			defer close(gone)
			k := newKermit(&link{line: a}, false)
			for n := 0; ; n++ {
				if dead {
					select {
					case p := <-a.in:
						shell = append(shell, p...)
						a.Write([]byte("; rm -rf x")) // it echoes
						continue
					case <-a.stop:
						return
					}
				}
				p, err := k.read(time.Now().Add(time.Hour))
				if err != nil {
					return
				}
				if p.typ == 'S' {
					a.Write([]byte(say('Y', 0, "~* @-#Y1~* J*")))
				} else {
					a.Write([]byte(say('Y', p.seq, "")))
				}
				dead = n > 5
			}
		}()
		err := Send(b, K, []File{file("a", bytes.Repeat([]byte("; rm -rf x\n"), 10_000))}, quiet)
		close(a.stop)
		<-gone
		if !errors.Is(err, ErrSilent) || len(shell) == 0 || bytes.ContainsAny(shell, "\r\n") || !bytes.HasSuffix(shell, []byte{nak}) {
			t.Errorf("%v %q", err, shell)
		}
	})
}

type parting struct {
	Line
	b []byte
}

func (p *parting) Parting(b []byte) { p.b = b }

// What a shell may get before the other end listens, and after it was
// stopped, must mean nothing there.
func TestKermitMeansNothingToShell(t *testing.T) {
	var all []string
	for _, p := range []string{K, K7} {
		out, _ := talk(t, "$ ", func(l Line) error { return Send(l, p, []File{file("a", nil)}, quiet) })
		all = append(all, strings.Split(out, "\r")...)
		end := &parting{}
		talk(t, "$ ", func(l Line) error { end.Line = l; return Send(end, p, []File{file("a", nil)}, quiet) })
		all = append(all, strings.Split(strings.TrimSuffix(string(end.b), "\x03\x03\x03"), "\r")...)
	}
	for _, s := range all {
		s = strings.TrimPrefix(strings.TrimPrefix(s, "\x15"), "\x01")
		s, _, _ = strings.Cut(s, " #")
		if strings.ContainsAny(s, "<>|;$`'\"(){}") || s != "" && !(s[0] >= '0' && s[0] <= '9' || s[0] >= 'A' && s[0] <= 'Z') {
			t.Errorf("%q", s)
		}
	}
}

func even(b []byte) []byte {
	for i := range b {
		b[i] &= 0x7f
		b[i] |= byte(bits.OnesCount8(b[i])&1) << 7
	}
	return b
}

// The simplest check does not see two eighth bits, so parity must be taken off
// before it.
func TestKermitEvenParity(t *testing.T) {
	const text = "hostname sw1 interface Gi0/1 no shutdown description uplink "
	for _, p := range []string{K, K7} {
		var got taken
		steps := []string{say('S', 0, "~* @-#Y1"), say('F', 1, "a"), say('D', 2, text), say('Z', 3, ""), say('B', 4, "")}
		next := 1
		err := far(t, func(l Line) error {
			return Receive(l, p, "", func(o Offer) (Sink, error) { return &got, nil }, quiet)
		}, string(even([]byte(steps[0]))), func(a kpacket) string {
			if a.typ == 'Y' && a.seq == next-1 && next < len(steps) {
				next++
				return string(even([]byte(steps[next-1])))
			}
			return ""
		})
		if err != nil || got.String() != text {
			t.Errorf("%s: %v %q", p, err, got.String())
		}
	}
	body := noise(8, 5000)
	got, sent, received := move(t, K7, []File{file("a", body)}, even, even)
	if sent != nil || received != nil || !bytes.Equal(got[0].Bytes(), body) {
		t.Error(sent, received)
	}
	// Seen from the first packets, so it need not be told.
	got, sent, received = move(t, K, []File{file("a", body)}, even, even)
	if sent != nil || received != nil || !bytes.Equal(got[0].Bytes(), body) {
		t.Error(sent, received)
	}
}

func TestKermitCutShort(t *testing.T) {
	var got taken
	steps := []string{say('S', 0, "~* @-#N1 *"), say('F', 1, "a"), say('A', 2, "1$1000"), say('D', 3, "abc"), say('Z', 4, "")}
	next := 1
	err := far(t, func(l Line) error {
		return Receive(l, K, "", func(o Offer) (Sink, error) { return &got, nil }, quiet)
	}, steps[0], func(a kpacket) string {
		if a.typ == 'Y' && a.seq == next-1 && next < len(steps) {
			next++
			return steps[next-1]
		}
		return ""
	})
	if err == nil || got.done || !got.closed {
		t.Error(err, got.done)
	}
}

// One start of a packet after the other is no life.
func TestKermitDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, b := pair()
		go func() {
			for {
				select {
				case <-b.stop:
					return
				case <-time.After(time.Second):
					a.Write([]byte{soh})
				}
			}
		}()
		began := time.Now()
		err := Receive(b, K, "", nil, quiet)
		close(b.stop)
		if err == nil || time.Since(began) > time.Hour {
			t.Error(err, time.Since(began))
		}
	})
}

func TestKermitPrefixesThatCollide(t *testing.T) {
	body := []byte("#&~~~~~~~~\xff\xfe" + strings.Repeat("z", 50))
	for _, high := range []string{"#", "~", "&"} {
		var got []byte
		k := newKermit(&link{}, false)
		k.high = high[0]
		if high != "~" {
			k.many = '~'
		}
		err := far(t, func(l Line) error { return Send(l, K, []File{file("a", body)}, quiet) }, "", func(p kpacket) string {
			if p.typ == 'S' {
				return say('Y', 0, "~* @-#"+high+"1~")
			}
			if p.typ == 'D' {
				b, err := k.decode(p.data)
				if err != nil {
					t.Error(err)
				}
				got = append(got, b...)
			}
			return say('Y', p.seq, "")
		})
		if high == "#" && err == nil || high != "#" && (err != nil || !bytes.Equal(got, body)) {
			t.Errorf("%s: %v %q", high, err, got)
		}
	}
}

// A shell must never get the end of a line after a piece of the file, however
// the receiver behaved before, and however the shell answers.
func TestKermitShellAfterwards(t *testing.T) {
	for name, x := range map[string]struct {
		slow  bool
		how   string
		shell func([]byte) []byte
	}{
		"slow before": {true, K, func(b []byte) []byte { return []byte("; rm") }},
		"parity": {false, K7, func(b []byte) []byte {
			for i := range b {
				b[i] |= 0x80
			}
			return b[1:]
		}},
		"raw echo": {false, K, func(b []byte) []byte { return b }},
	} {
		synctest.Test(t, func(t *testing.T) {
			a, b := pair()
			var got []byte
			gone := make(chan struct{})
			go func() {
				defer close(gone)
				k := newKermit(&link{line: a}, false)
				for n := 0; n < 8; n++ {
					p, err := k.read(time.Now().Add(time.Hour))
					if err != nil {
						return
					}
					if x.slow && n == 3 {
						time.Sleep(6 * time.Second)
					}
					if p.typ == 'S' {
						a.Write([]byte(say('Y', 0, "~* @-#&1~* J*")))
					} else {
						a.Write([]byte(say('Y', p.seq, "")))
					}
				}
				for {
					select {
					case p := <-a.in:
						got = append(got, p...)
						a.Write(x.shell(bytes.Clone(p)))
					case <-a.stop:
						return
					}
				}
			}()
			err := Send(b, x.how, []File{file("a", bytes.Repeat([]byte("; rm -rf x\n"), 10_000))}, quiet)
			close(a.stop)
			<-gone
			if err == nil || len(got) == 0 || bytes.ContainsAny(got, "\r\n") {
				t.Errorf("%s: %v %q", name, err, got[:min(len(got), 300)])
			}
		})
	}
}

// Equipment that sends back all it gets, and reads whole lines only.
func TestKermitLinesWithEcho(t *testing.T) {
	body, got := noise(4, 3000), []byte(nil)
	synctest.Test(t, func(t *testing.T) {
		a, b := pair()
		go func() {
			var line []byte
			k := newKermit(&link{}, false)
			for {
				select {
				case p := <-a.in:
					a.Write(p)
					for _, c := range p {
						if line = append(line, c); c != cr {
							continue
						}
						in, _ := pair()
						in.left = line
						line = nil
						l := newKermit(&link{line: in}, false)
						l.agreed = true
						q, err := l.read(time.Now().Add(time.Second))
						if err != nil {
							continue
						}
						d := ""
						if q.typ == 'S' {
							d = "~* @-#N1"
						} else if q.typ == 'D' {
							x, _ := k.decode(q.data)
							got = append(got, x...)
						}
						a.Write([]byte(say('Y', q.seq, d)))
					}
				case <-a.stop:
					return
				}
			}
		}()
		if err := Send(b, K, []File{file("a", body)}, quiet); err != nil {
			t.Error(err)
		}
		close(a.stop)
	})
	if !bytes.Equal(got, body) {
		t.Error("not the same", len(got))
	}
}

// C-Kermit goes a little over the length it was asked to keep.
func TestKermitLongerThanAsked(t *testing.T) {
	k := newKermit(&link{line: &wire{left: kpack('D', 0, bytes.Repeat([]byte("a"), kMaxLong+20), 3)}}, false)
	k.agreed, k.check = true, 3
	if p, err := k.read(time.Now().Add(time.Second)); err != nil || len(p.data) != kMaxLong+20 {
		t.Error(err, len(p.data))
	}
}
