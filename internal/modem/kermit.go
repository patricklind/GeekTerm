package modem

import (
	"bufio"
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// Kermit, for equipment that has nothing else, and for lines that do not carry
// every byte: all it sends is letters, apart from the byte that begins a
// packet and the one that ends it. It is written from the published protocol,
// with long packets, attributes, repeat counts and all three checks. There is
// one packet on its way at a time.

const (
	cr = 0x0d

	kLong  = 2 // what each end can do: long packets,
	kAttrs = 8 // and attributes of a file

	kQuote = '#' // before what stands for a control character
	kMost  = 94  // in an ordinary packet

	// What is received may be this long, and what is sent is never longer.
	kMaxLong = 4000
)

func tochar(n int) byte  { return byte(n + 32) }
func unchar(b byte) int  { return int(b&0x7f) - 32 }
func seven(b byte) byte  { return b & 0x7f }
func plain7(b byte) bool { return b&0x7f < 0x20 || b&0x7f == 0x7f }

type kpacket struct {
	typ  byte
	seq  int
	data []byte
}

type kermit struct {
	*link
	seq   int
	check int // 1, 2 or 3: how many letters it has

	// What the other end asked for.
	quote byte // it puts this before control characters
	eol   byte
	pads  []byte
	most  int // letters after the length in a packet to it
	attrs bool

	high byte // before a byte with the eighth bit set, or 0
	many byte // before a count, or 0

	narrow  bool // the line only carries seven bits
	letters int  // seen outside packets since something was sent
	echoed  bool // the packet came back since then
	echoes  bool // it does so also when the other end answers
	agreed  bool // the first packet has been answered
	nudges  int  // packets in a row that were not answered before the line ended
	needEOL bool // it does not see a packet before the line ends
}

func newKermit(l *link, narrow bool) *kermit {
	return &kermit{link: l, check: 1, quote: kQuote, eol: cr, most: 80, narrow: narrow}
}

func kcheck(b []byte, kind int) []byte {
	if kind == 3 {
		var c uint16
		for _, x := range b {
			c ^= uint16(x)
			for range 8 {
				if c&1 != 0 {
					c = c>>1 ^ 0x8408
				} else {
					c >>= 1
				}
			}
		}
		return []byte{tochar(int(c >> 12)), tochar(int(c >> 6 & 63)), tochar(int(c & 63))}
	}
	s := 0
	for _, x := range b {
		s += int(x)
	}
	if kind == 2 {
		return []byte{tochar(s >> 6 & 63), tochar(s & 63)}
	}
	return []byte{tochar((s + s>>6&3) & 63)}
}

// kpack makes a packet, without what ends the line.
func kpack(typ byte, seq int, data []byte, check int) []byte {
	b := []byte{soh, 0, tochar(seq), typ}
	if n := 2 + len(data) + check; n <= kMost {
		b[1] = tochar(n)
	} else {
		n -= 2
		b[1] = tochar(0)
		b = append(b, tochar(n/95), tochar(n%95))
		b = append(b, kcheck(b[1:], 1)...)
	}
	b = append(b, data...)
	return append(b, kcheck(b[1:], check)...)
}

// read waits for the next whole packet. Text around it is skipped.
func (k *kermit) read(last time.Time) (kpacket, error) {
	for {
		b, err := k.before(last)
		if err != nil {
			return kpacket{}, err
		}
		if seven(b) == soh {
			break
		}
		if k.narrow {
			b = seven(b)
		}
		if b > ' ' && b < 0x7f {
			k.letters++
		}
	}
	// One that is cut short is followed by the start of the next.
	// The longest takes a little over two minutes at 300 baud.
	whole := time.Now().Add(150 * time.Second)
again:
	for {
		var bad error
		next := func() byte {
			if bad != nil {
				return 0
			}
			b, err := k.before(minTime(whole, time.Now().Add(3*time.Second)))
			if errors.Is(err, ErrSilent) {
				err = errBad
			}
			if err == nil && (b == soh || k.narrow && seven(b) == soh) {
				err = errStep // not to be seen by the caller
			}
			bad = err
			return b
		}
		raw := []byte{next()}
		n := unchar(raw[0])
		if bad == nil && n == 0 {
			for range 5 {
				raw = append(raw, next())
			}
			if bad == nil {
				for i := range raw {
					raw[i] = seven(raw[i])
				}
				if raw[5] != kcheck(raw[:5], 1)[0] {
					return kpacket{}, errBad
				}
				n = unchar(raw[3])*95 + unchar(raw[4])
			}
		}
		if bad == nil && (n < 1 || len(raw) == 1 && n < 3) {
			return kpacket{}, errBad
		}
		head := len(raw)
		for i := 0; i < n && bad == nil; i++ {
			raw = append(raw, next())
		}
		if errors.Is(bad, errStep) {
			continue again
		} else if bad != nil {
			return kpacket{}, bad
		}
		raw[0] = seven(raw[0])
		try := func(kind int) bool {
			return len(raw)-kind >= max(head, 3) && bytes.Equal(raw[len(raw)-kind:], kcheck(raw[:len(raw)-kind], kind))
		}
		kind := k.check
		typ := seven(raw[2])
		if typ == 'S' { // before anything is agreed on
			kind = 1
		}
		// Nothing that is said before the two have agreed has an eighth bit, so
		// if there is one it is parity. The simplest check does not see it.
		parity := false
		strip := func() {
			for i := range raw {
				parity = parity || raw[i] > 0x7f
				raw[i] = seven(raw[i])
			}
		}
		if k.narrow || !k.agreed || typ == 'S' {
			strip()
		}
		if !try(kind) && !(typ == 'E' && try(1)) {
			if strip(); !parity || !try(kind) {
				return kpacket{}, errBad
			}
		}
		k.narrow = k.narrow || parity
		if !bytes.Equal(raw[len(raw)-kind:], kcheck(raw[:len(raw)-kind], kind)) {
			kind = 1
		}
		seq := unchar(raw[1])
		if seq < 0 || seq > 63 {
			return kpacket{}, errBad
		}
		return kpacket{typ: typ, seq: seq, data: raw[max(head, 3) : len(raw)-kind]}, nil
	}
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func (k *kermit) put(p []byte, end bool) error {
	b := append(bytes.Clone(k.pads), p...)
	if end {
		b = append(b, k.eol)
	}
	return k.line.Write(b)
}

func kfault(p kpacket) error {
	// A person is to read it.
	if s := strings.TrimSpace(strings.ToValidUTF8(string(p.data), "?")); s != "" {
		return fmt.Errorf("%w: %s", ErrCancelled, s)
	}
	return ErrCancelled
}

// ---- What the two ends agree on ----

// ours is what goes into the first packet, or the answer to it.
func (k *kermit) ours(high, check, many byte) []byte {
	return []byte{
		tochar(kMost), tochar(15), tochar(0), '@', tochar(cr), kQuote, high, check, many,
		tochar(kLong | kAttrs), tochar(0), tochar(kMaxLong / 95), tochar(kMaxLong % 95),
	}
}

func prefix(b byte) bool { return b > ' ' && b < '?' || b > '_' && b < 0x7f }

// theirs reads what the other end says, and returns its three choices.
func (k *kermit) theirs(d []byte) (high, check, many byte) {
	at := func(i int) byte {
		if i < len(d) {
			return seven(d[i])
		}
		return ' '
	}
	if n := unchar(at(0)); n >= 10 && n <= kMost {
		k.most = n
	}
	if n := unchar(at(2)); n > 0 && n <= kMost {
		k.pads = bytes.Repeat([]byte{at(3) ^ 64}, n)
	}
	if n := unchar(at(4)); n > 0 && n < 32 && n != soh {
		k.eol = byte(n)
	}
	if b := at(5); prefix(b) {
		k.quote = b
	}
	i := 9
	can := unchar(at(i))
	for more := can; more&1 != 0 && i < len(d); more = unchar(at(i)) {
		i++
	}
	k.attrs = can > 0 && can&kAttrs != 0
	if can > 0 && can&kLong != 0 {
		n := unchar(at(i+2))*95 + unchar(at(i+3))
		if n <= 0 {
			n = 500
		}
		k.most = max(k.most, min(n, kMaxLong))
	}
	return at(6), at(7), at(8)
}

// ---- Letters for bytes ----

func (k *kermit) quoted(out []byte, b byte, n int) []byte {
	if n > 1 {
		out = append(out, k.many, tochar(n))
	}
	if k.high != 0 && b&0x80 != 0 {
		out, b = append(out, k.high), seven(b)
	}
	if plain7(b) {
		return append(out, kQuote, b^64)
	}
	if c := seven(b); c == kQuote || k.high != 0 && c == k.high || k.many != 0 && c == k.many {
		out = append(out, kQuote)
	}
	return append(out, b)
}

// encode takes as much as there is room for, and tells how much it was.
func (k *kermit) encode(r *bufio.Reader, room int) (out []byte, used int, err error) {
	for {
		b, err := r.Peek(kMost)
		if len(b) == 0 {
			if err == io.EOF {
				err = nil
			}
			return out, used, err
		}
		n := 1
		for k.many != 0 && n < len(b) && b[n] == b[0] {
			n++
		}
		if n < 4 {
			n = 1
		}
		was := len(out)
		if out = k.quoted(out, b[0], n); len(out) > room {
			return out[:was], used, nil
		}
		used += n
		if _, err := r.Discard(n); err != nil {
			return out, used, err
		}
	}
}

func (k *kermit) decode(d []byte) ([]byte, error) {
	var out []byte
	for i := 0; i < len(d); {
		n, top := 1, byte(0)
		if k.many != 0 && d[i] == k.many {
			if i+2 >= len(d) {
				return nil, errStep
			}
			if n = unchar(d[i+1]); n < 0 || n > kMost {
				return nil, errStep
			}
			i += 2
		}
		if k.high != 0 && d[i] == k.high {
			if i++; i >= len(d) {
				return nil, errStep
			}
			top = 0x80
		}
		b := d[i]
		if b == k.quote {
			if i++; i >= len(d) {
				return nil, errStep
			}
			if b = d[i]; seven(b) >= '?' && seven(b) <= '_' {
				b ^= 64
			}
		}
		i++
		for range n {
			out = append(out, b|top)
		}
	}
	return out, nil
}

// ---- Sending ----

// ask sends a packet until it is answered, and returns the answer.
//
// The program at the other end may have died, and then a shell reads this. It
// runs nothing before the line ends, so a packet with a part of the file in it
// goes without its end until the other end is known to need that.
func (k *kermit) ask(typ byte, data []byte, tries int, wait time.Duration) (kpacket, error) {
	p, end := kpack(typ, k.seq, data, k.check), k.needEOL || typ == 'S'
	k.part()
	for range tries {
		k.letters, k.echoed = 0, false
		if err := k.put(p, end); err != nil {
			return kpacket{}, err
		}
		nudged := false
		for last := time.Now().Add(wait); ; {
			until := last
			if hint := time.Now().Add(wait / 3); !end && !nudged && hint.Before(last) {
				until = hint
			}
			a, err := k.read(until)
			if errors.Is(err, ErrSilent) {
				if typ != 'S' && (k.letters > 1 || k.echoed && !k.echoes) {
					if time.Now().Before(last) {
						nudged = true // no more than wait for it
						continue
					}
					// Somebody else writes there now. Take the line back.
					_ = k.line.Write([]byte{nak})
					return kpacket{}, ErrSilent
				}
				if !end && !nudged {
					nudged = true
					if err := k.line.Write([]byte{k.eol}); err != nil {
						return kpacket{}, err
					}
					continue
				}
				break
			} else if errors.Is(err, errBad) {
				break
			} else if err != nil {
				return kpacket{}, err
			}
			next := (k.seq + 1) % 64
			switch {
			case a.typ == 'E':
				return kpacket{}, kfault(a)
			case a.typ == 'Y' && a.seq == k.seq:
				// Once may be a slow line. What is concluded here makes a shell
				// run what it gets, should there be one later.
				if k.nudges++; !nudged || k.letters > 1 {
					k.nudges = 0
				}
				k.needEOL = k.needEOL || k.nudges > 1
				if typ == 'S' {
					k.echoes, k.agreed = k.echoed, true
				}
				k.seq = next
				return a, nil
			case a.typ == typ && a.seq == k.seq:
				k.echoed = true
			case a.typ == 'N' && a.seq == next && typ != 'S':
				k.seq = next // it waits for the next, so it has this one
				return kpacket{typ: 'Y'}, nil
			case a.typ == 'N' && a.seq == k.seq:
				if err := k.put(p, end); err != nil {
					return kpacket{}, err
				}
				if tries--; tries <= 0 {
					return kpacket{}, errGarbled
				}
				last = time.Now().Add(wait)
			}
			// Others are old, or our own that come back.
		}
	}
	return kpacket{}, ErrSilent
}

const kWait = 15 * time.Second

func (l *link) ksend(files []File, narrow bool) error {
	k := newKermit(l, narrow)
	high := byte('Y') // if the other end needs it
	if narrow {
		high = '&'
	}
	a, err := k.ask('S', k.ours(high, '3', '~'), int(forUser/(5*time.Second)), 5*time.Second)
	if err != nil {
		return err
	}
	h, check, many := k.theirs(a.data)
	switch {
	case h == kQuote:
		return errStep
	case prefix(h):
		k.high = h
	case narrow && h == 'Y':
		k.high = '&'
	case k.narrow && !narrow:
		return errNarrow
	case narrow:
		return errors.New("the other end cannot take the file over a line with seven bits")
	}
	if check == '3' {
		k.check = 3
	}
	if many == '~' && k.high != '~' {
		k.many = '~'
	}
	var skipped []string
	for _, f := range files {
		took, all, err := k.sendFile(f)
		if err != nil {
			return err
		}
		if !took {
			skipped = append(skipped, wireName(f.Name))
		}
		if all { // it wants no more
			break
		}
	}
	// All have been taken, so it is no mistake if nobody answers this.
	if _, err := k.ask('B', nil, 2, 5*time.Second); err != nil && !errors.Is(err, ErrSilent) && !errors.Is(err, errGarbled) {
		return err
	}
	if len(skipped) > 0 {
		return fmt.Errorf("%w: %s", ErrSkipped, strings.Join(skipped, ", "))
	}
	return nil
}

var errNarrow = errors.New("the line only carries seven bits; choose Kermit, seven bits")

// about tells of a file, one attribute after the other, as far as there is
// room for them.
func (k *kermit) about(f File) []byte {
	var b []byte
	add := func(tag byte, v string) {
		if len(b)+2+len(v) <= min(k.most, kMost)-2-k.check {
			b = append(append(b, tag, tochar(len(v))), v...)
		}
	}
	add('"', "B8")
	add('1', strconv.FormatInt(f.Size, 10))
	if f.Time.Unix() > 0 {
		add('#', f.Time.Local().Format("20060102 15:04:05"))
	}
	add('!', strconv.FormatInt((f.Size+1023)/1024, 10))
	return b
}

// sendFile reports whether the file was taken, and whether that was the last
// the other end wants.
func (k *kermit) sendFile(f File) (took, all bool, err error) {
	k.tell(f.Name, 0, f.Size)
	// The end of a name that is too long says more than its beginning.
	var name []byte
	for whole := []rune(wireName(f.Name)); ; whole = whole[1:] {
		var used int
		s := string(whole)
		if name, used, err = k.encode(bufio.NewReader(strings.NewReader(s)), min(k.most, 400)-2-k.check); err != nil {
			return false, false, err
		} else if used == len(s) {
			break
		}
	}
	if _, err := k.ask('F', name, maxTries, kWait); err != nil {
		return false, false, err
	}
	if k.attrs {
		a, err := k.ask('A', k.about(f), maxTries, kWait)
		if err != nil {
			return false, false, err
		}
		if len(a.data) > 0 && a.data[0] == 'N' {
			_, err := k.ask('Z', []byte("D"), maxTries, kWait)
			return false, false, err
		}
	}
	r := bufio.NewReader(io.LimitReader(f.Body, f.Size))
	// Small at first: the line may be slow, or not clean.
	done, size := int64(0), min(k.most, 500)
	for {
		room := size - 2 - k.check
		if size > kMost {
			room = size - k.check
		}
		d, n, err := k.encode(r, room)
		if err == nil && n == 0 && done != f.Size {
			err = errors.New("the file could not be read to its end")
		}
		if err != nil {
			return false, false, err
		}
		if n == 0 {
			break
		}
		began := time.Now()
		a, err := k.ask('D', d, maxTries, kWait)
		if err != nil {
			return false, false, err
		}
		switch took := time.Since(began); {
		case took < time.Second:
			size = min(size*2, k.most)
		case took > 4*time.Second:
			size = max(size/2, min(k.most, 60))
		}
		done += int64(n)
		k.tell(f.Name, done, f.Size)
		if len(a.data) == 1 && (a.data[0] == 'X' || a.data[0] == 'Z') {
			_, err := k.ask('Z', []byte("D"), maxTries, kWait)
			return false, a.data[0] == 'Z', err
		}
	}
	_, err = k.ask('Z', nil, maxTries, kWait)
	return err == nil, false, err
}

// ---- Receiving ----

type kfile struct {
	Offer
	sink  Sink
	text  bool // lines end in two characters on the way
	exact bool // Offer.Size is in bytes, and not rounded up
	held  bool // the first of them, at the end of a packet
	done  int64
}

func (f *kfile) write(b []byte) error {
	if f.text {
		if f.held {
			b = append([]byte{cr}, b...)
		}
		if f.held = len(b) > 0 && b[len(b)-1] == cr; f.held {
			b = b[:len(b)-1]
		}
		b = bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
	}
	_, err := f.sink.Write(b)
	f.done += int64(len(b))
	return err
}

// know reads the attributes that matter here.
func (f *kfile) know(d []byte) {
	kilo := int64(-1)
	for len(d) >= 2 {
		n := unchar(d[1])
		if n < 0 || n > len(d)-2 {
			break
		}
		v := string(d[2 : 2+n])
		switch d[0] {
		case '"':
			f.text = strings.HasPrefix(v, "A")
		case '1':
			if x, err := strconv.ParseInt(v, 10, 64); err == nil && x >= 0 {
				f.Size, f.exact = x, true
			}
		case '!':
			if x, err := strconv.ParseInt(v, 10, 32); err == nil && x >= 0 {
				kilo = x * 1024
			}
		case '#':
			for _, l := range []string{"20060102 15:04:05", "20060102 15:04", "20060102"} {
				if t, err := time.ParseInLocation(l, v, time.Local); err == nil && t.Unix() > 0 {
					f.Time = t
					break
				}
			}
		}
		d = d[2+n:]
	}
	if f.Size < 0 {
		f.Size = kilo
	}
}

func (l *link) kreceive(create Create, narrow bool) (err error) {
	k := newKermit(l, narrow)
	var f *kfile
	defer func() {
		if f != nil && f.sink != nil {
			f.sink.Close(false)
		}
	}()
	begin := func() (err error) {
		if f.sink == nil {
			f.sink, err = create(f.Offer)
		}
		return err
	}
	const waits = 20
	var last []byte    // the answer to the packet before
	var names []string // of files that were given up
	gone := 0
	began, tries, wait := false, 0, 5*time.Second
	again := func(b []byte) error {
		if tries++; tries > waits || began && tries > maxTries {
			return errGarbled
		}
		return k.put(b, true)
	}
	// It may have sent its first already, before this listened.
	if err := k.put(kpack('N', 0, nil, 1), true); err != nil {
		return err
	}
	until := time.Now().Add(wait)
	for {
		k.part()
		p, err := k.read(until)
		if errors.Is(err, ErrSilent) && began && k.letters > 1 {
			return ErrSilent // a shell writes there now
		}
		if errors.Is(err, ErrSilent) || errors.Is(err, errBad) {
			if again(kpack('N', k.seq, nil, k.check)) != nil {
				return cmp.Or(map[bool]error{true: ErrSilent}[errors.Is(err, ErrSilent)], errGarbled)
			}
			until = time.Now().Add(wait)
			continue
		} else if err != nil {
			return err
		}
		switch {
		case p.typ == 'E':
			return kfault(p)
		case p.typ == 'Y' || p.typ == 'N':
			continue // our own that comes back
		case began && p.seq == (k.seq+63)%64: // it did not hear the answer
			if err := again(last); err != nil {
				return err
			}
			until = time.Now().Add(wait)
			continue
		case !began && p.typ != 'S':
			continue
		case began && p.seq != k.seq:
			return errStep
		}
		var answer []byte
		check := k.check
		switch p.typ {
		case 'S':
			if began {
				return errStep
			}
			h, c, m := k.theirs(p.data)
			high := byte('Y')
			switch {
			case h == k.quote:
				return errStep
			case prefix(h):
				k.high = h
			case h == 'Y' && k.narrow:
				k.high, high = '&', '&'
			case k.narrow:
				return errors.New("the other end cannot send the file over a line with seven bits")
			}
			if c == '2' || c == '3' {
				check = int(c - '0')
			} else {
				c = '1'
			}
			if prefix(m) && m != k.quote && m != k.high {
				k.many = m
			} else {
				m = ' '
			}
			answer = k.ours(high, c, m)
			began, k.agreed, wait, k.seq = true, true, 10*time.Second, p.seq
		case 'F':
			if f != nil {
				return errStep
			}
			name, err := k.decode(p.data)
			if err != nil {
				return err
			}
			o := parseAbout(append(name, 0))
			f = &kfile{Offer: o}
			l.tell(f.Name, 0, f.Size)
		case 'A':
			if f == nil || f.sink != nil {
				return errStep
			}
			f.know(p.data)
			answer = []byte("Y")
			l.tell(f.Name, 0, f.Size)
		case 'D':
			if f == nil {
				return errStep
			}
			b, err := k.decode(p.data)
			if err == nil {
				err = begin()
			}
			if err == nil {
				err = f.write(b)
			}
			if err != nil {
				return err
			}
			l.tell(f.Name, f.done, f.Size)
		case 'Z':
			if f == nil {
				return errStep
			}
			if len(p.data) > 0 && p.data[0] == 'D' { // it gave this one up
				if f.sink != nil {
					f.sink.Close(false)
				}
				if gone++; gone <= 10 {
					names = append(names, f.Name)
				}
				f = nil
				break
			}
			if err := begin(); err != nil {
				return err
			}
			if f.held {
				if _, err := f.sink.Write([]byte{cr}); err != nil {
					return err
				}
			}
			if f.exact && !f.text && f.done < f.Size {
				return errors.New("the file was cut short")
			}
			s := f.sink
			f = nil
			if err := s.Close(true); err != nil {
				return err
			}
		case 'B':
			if f != nil {
				return errStep
			}
		default:
			return errStep
		}
		last = kpack('Y', k.seq, answer, k.check)
		if err := k.put(last, true); err != nil {
			return err
		}
		k.check, k.seq, k.letters, tries = check, (k.seq+1)%64, 0, 0
		until = time.Now().Add(wait)
		if p.typ == 'B' {
			if gone > len(names) {
				names = append(names, fmt.Sprintf("+%d", gone-len(names)))
			}
			if gone > 0 {
				return fmt.Errorf("%w: %s", ErrCancelled, strings.Join(names, ", "))
			}
			return nil
		}
	}
}

// part tells the line how to stop this, should somebody want to. The other end
// may be a shell by then: first what it was given is taken away, and the rest
// is something it makes nothing of.
func (k *kermit) part() {
	p, ok := k.line.(Parting)
	if !ok {
		return
	}
	seq := k.seq
	if tochar(seq) == '>' {
		seq = 0
	}
	b := kpack('E', seq, []byte(" # The transfer was stopped in GeekTerm"), k.check)
	b = append(append([]byte{nak}, b...), k.eol)
	// A packet that was cut short takes in what follows, whatever it is. Three
	// Ctrl-C are the way out of that, and mean nothing at a prompt.
	p.Parting(append(b, 3, 3, 3))
}
