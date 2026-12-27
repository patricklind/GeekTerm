package modem

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"math"
	"strings"
	"time"
)

// Header types.
const (
	zRQInit = iota
	zRInit
	zSInit
	zAck
	zFile
	zSkip
	zNak
	zAbort
	zFin
	zRPos
	zData
	zEOF
	zFErr
	zCRC
	zChallenge
	zCompl
	zCan
	zFreeCnt
	zCommand
)

const (
	zpad = '*'
	zdle = can

	// How a data packet ends.
	crcE = 'h' // the frame ends too
	crcG = 'i' // more comes at once
	crcQ = 'j' // more comes, and an answer is wanted
	crcW = 'k' // the frame ends, and an answer is wanted

	frameEnd = 0x100

	canFull  = 0x01 // what the receiver can do: both ways at once,
	canOvIO  = 0x02 // write to disk meanwhile,
	canCRC32 = 0x20
	escCtl   = 0x40 // and wants all control characters escaped

	maxPacket = 32 << 10
)

type header struct {
	typ byte
	b   [4]byte
}

func at(typ byte, pos int64) header {
	h := header{typ: typ}
	binary.LittleEndian.PutUint32(h.b[:], uint32(pos))
	return h
}
func (h header) pos() int64 { return int64(binary.LittleEndian.Uint32(h.b[:])) }

// Start of a ZMODEM transfer as it is seen in the output of a terminal: the
// program at the other end sends files, or waits for some.
var (
	asksSend    = []byte("**\x18B01")
	asksReceive = []byte("**\x18B00")
)

// Watch finds the start of a transfer in output.
type Watch struct{ tail []byte }

// See returns "receive" when the other end is about to send, "send" when it
// waits for files, and otherwise "".
func (w *Watch) See(b []byte) string {
	n := len(asksSend) - 1
	// Most output has no such byte, and what is before does not end in one.
	if len(w.tail) == 0 && bytes.IndexByte(b, zpad) < 0 {
		return ""
	}
	s := append(w.tail, b...)
	found := ""
	if bytes.Contains(s, asksReceive) {
		found = "receive"
	} else if bytes.Contains(s, asksSend) {
		found = "send"
	}
	w.tail = nil
	if t := s[max(0, len(s)-n):]; found == "" && bytes.IndexByte(t, zpad) >= 0 {
		w.tail = bytes.Clone(t)
	}
	return found
}

func (l *link) escape(out []byte, b byte) []byte {
	switch {
	// The receiver may have ended without our knowing, and then a shell reads
	// this. Without a line end it runs nothing.
	case b&0x7f == 0x0a, b&0x7f == 0x03, b&0x7f == 0x04, b&0x7f == 0x1a:
		return append(out, zdle, b^0x40)
	case b == zdle, b&0x7f == 0x10, b&0x7f == 0x11, b&0x7f == 0x13, b&0x7f == 0x0d, l.ctl && b&0x60 == 0:
		return append(out, zdle, b^0x40)
	case l.ctl && b == 0x7f:
		return append(out, zdle, 'l')
	case l.ctl && b == 0xff:
		return append(out, zdle, 'm')
	}
	return append(out, b)
}

func hexHeader(h header) []byte {
	raw := append([]byte{h.typ}, h.b[:]...)
	raw = binary.BigEndian.AppendUint16(raw, crc16(raw))
	out := append([]byte{zpad, zpad, zdle, 'B'}, hex.EncodeToString(raw)...)
	out = append(out, '\r', '\n')
	if h.typ != zFin && h.typ != zAck {
		out = append(out, 0x11)
	}
	return out
}

func (l *link) sayHex(h header) error { return l.line.Write(hexHeader(h)) }

func (l *link) check(out, b []byte) []byte {
	var sum []byte
	if l.tx32 {
		sum = binary.LittleEndian.AppendUint32(nil, crc32.ChecksumIEEE(b))
	} else {
		sum = binary.BigEndian.AppendUint16(nil, crc16(b))
	}
	for _, x := range sum {
		out = l.escape(out, x)
	}
	return out
}

func (l *link) binHeader(h header) []byte {
	kind := byte('A')
	if l.tx32 {
		kind = 'C'
	}
	out, raw := []byte{zpad, zdle, kind}, append([]byte{h.typ}, h.b[:]...)
	for _, b := range raw {
		out = l.escape(out, b)
	}
	return l.check(out, raw)
}

func (l *link) dataPacket(out, b []byte, end byte) []byte {
	for _, x := range b {
		out = l.escape(out, x)
	}
	out = append(out, zdle, end)
	return l.check(out, append(b[:len(b):len(b)], end))
}

// unescaped reads one byte of a binary header or packet; the end of a packet
// has frameEnd added.
func (l *link) unescaped() (int, error) {
	const wait = 10 * time.Second
	flow := func(b byte) bool { return b&0x7f == 0x11 || b&0x7f == 0x13 }
	for {
		b, err := l.byte(wait)
		if err != nil {
			return 0, err
		}
		if flow(b) {
			continue // a terminal server's, not ours
		}
		if b != zdle {
			return int(b), nil
		}
		for cans := 1; ; {
			if b, err = l.byte(wait); err != nil {
				return 0, err
			}
			switch {
			case b == can:
				if cans++; cans >= 5 {
					return 0, ErrCancelled
				}
				continue
			case flow(b):
				continue
			case b >= crcE && b <= crcW:
				return frameEnd | int(b), nil
			case b == 'l':
				return 0x7f, nil
			case b == 'm':
				return 0xff, nil
			case b&0x60 == 0x40:
				return int(b ^ 0x40), nil
			}
			return 0, errBad
		}
	}
}

func (l *link) checked(raw []byte, is32 bool) error {
	n := 2
	if is32 {
		n = 4
	}
	sum := make([]byte, n)
	for i := range sum {
		c, err := l.unescaped()
		if err != nil {
			return err
		}
		if c&frameEnd != 0 {
			return errBad
		}
		sum[i] = byte(c)
	}
	if is32 && binary.LittleEndian.Uint32(sum) != crc32.ChecksumIEEE(raw) || !is32 && binary.BigEndian.Uint16(sum) != crc16(raw) {
		return errBad
	}
	return nil
}

// next finds the next header that is whole.
func (l *link) next(wait time.Duration) (header, error) {
	cans := 0
	for last := time.Now().Add(wait); ; {
		b, err := l.before(last)
		if err != nil {
			return header{}, err
		}
		if b == can {
			if cans++; cans >= 5 {
				return header{}, ErrCancelled
			}
			continue
		}
		cans = 0
		for b == zpad && err == nil {
			b, err = l.byte(time.Second)
		}
		if err != nil || b != zdle {
			if err != nil && !errors.Is(err, ErrSilent) {
				return header{}, err
			}
			continue
		}
		h, err := l.header()
		if err == nil {
			return h, nil
		} else if !errors.Is(err, errBad) && !errors.Is(err, ErrSilent) {
			return header{}, err
		}
		if time.Now().After(last) {
			return header{}, ErrSilent
		}
	}
}

// header reads one after its first bytes.
func (l *link) header() (header, error) {
	kind, err := l.byte(time.Second)
	if err != nil {
		return header{}, err
	}
	raw := make([]byte, 5)
	switch kind {
	case 'B':
		text := make([]byte, 14)
		for i := range text {
			if text[i], err = l.byte(time.Second); err != nil {
				return header{}, err
			}
			text[i] &= 0x7f
		}
		full := make([]byte, 7)
		if _, err := hex.Decode(full, text); err != nil || crc16(full[:5]) != binary.BigEndian.Uint16(full[5:]) {
			return header{}, errBad
		}
		copy(raw, full)
		l.rx32 = false
		// The line end belongs to it, as a packet may follow.
		if b, err := l.byte(time.Second); err == nil && b&0x7f == '\r' {
			_, err = l.byte(time.Second)
			if err != nil && !errors.Is(err, ErrSilent) {
				return header{}, err
			}
		}
	case 'A', 'C':
		for i := range raw {
			c, err := l.unescaped()
			if err != nil {
				return header{}, err
			}
			if c&frameEnd != 0 {
				return header{}, errBad
			}
			raw[i] = byte(c)
		}
		if err := l.checked(raw, kind == 'C'); err != nil {
			return header{}, err
		}
		l.rx32 = kind == 'C'
	default:
		return header{}, errBad
	}
	return header{raw[0], [4]byte(raw[1:])}, nil
}

// packetZ reads one data packet and how it ended.
func (l *link) packetZ() ([]byte, byte, error) {
	var b []byte
	for {
		c, err := l.unescaped()
		if err != nil {
			return nil, 0, err
		}
		if c&frameEnd == 0 {
			if len(b) >= maxPacket {
				return nil, 0, errBad
			}
			b = append(b, byte(c))
			continue
		}
		if err := l.checked(append(b[:len(b):len(b)], byte(c)), l.rx32); err != nil {
			return nil, 0, err
		}
		return b, byte(c), nil
	}
}

func soft(err error) bool { return errors.Is(err, errBad) || errors.Is(err, ErrSilent) }

func (l *link) zreceive(create Create) (err error) {
	var sink Sink
	var offer Offer
	var pos int64
	defer func() {
		if sink != nil {
			sink.Close(false)
		}
	}()
	// again says where we are, which also is the answer to anything unclear.
	again := func() error {
		if sink != nil {
			return l.sayHex(at(zRPos, pos))
		}
		return l.sayHex(header{typ: zRInit, b: [4]byte{3: canFull | canOvIO | canCRC32}})
	}
	if err := again(); err != nil {
		return err
	}
	tries := 0
	stumble := func(err error) error {
		if tries++; tries > maxTries {
			if errors.Is(err, errBad) {
				return errGarbled
			}
			return err
		}
		return again()
	}
	for {
		h, err := l.next(10 * time.Second)
		if soft(err) {
			if err := stumble(err); err != nil {
				return err
			}
			continue
		} else if err != nil {
			return err
		}
		switch h.typ {
		case zRQInit, zNak:
			if err := stumble(errStep); err != nil {
				return err
			}
		case zSInit:
			if _, _, err := l.packetZ(); err != nil {
				if !soft(err) {
					return err
				}
				if tries++; tries > maxTries {
					return errGarbled
				}
				if err := l.sayHex(at(zNak, 0)); err != nil {
					return err
				}
				continue
			}
			if err := l.sayHex(at(zAck, 1)); err != nil {
				return err
			}
		case zFile:
			b, _, err := l.packetZ()
			if err != nil {
				if !soft(err) {
					return err
				}
				if tries++; tries > maxTries {
					return errGarbled
				}
				if err := l.sayHex(at(zNak, 0)); err != nil {
					return err
				}
				continue
			}
			if sink == nil {
				offer, pos, tries = parseAbout(b), 0, 0
				if sink, err = create(offer); err != nil {
					sink = nil
					return err
				}
				l.tell(offer.Name, 0, offer.Size)
			}
			if err := again(); err != nil {
				return err
			}
		case zData:
			if sink == nil || h.pos() != pos {
				if err := stumble(errStep); err != nil {
					return err
				}
				continue
			}
			for more := true; more; {
				b, end, err := l.packetZ()
				if soft(err) {
					if err := stumble(err); err != nil {
						return err
					}
					break
				} else if err != nil {
					return err
				}
				if pos+int64(len(b)) > math.MaxUint32 {
					return errBig
				}
				if _, err := sink.Write(b); err != nil {
					return err
				}
				pos += int64(len(b))
				if len(b) > 0 {
					tries = 0
				} else if tries++; tries > maxTries && end != crcE {
					return errGarbled
				}
				l.tell(offer.Name, pos, offer.Size)
				if end == crcQ || end == crcW {
					if err := l.sayHex(at(zAck, pos)); err != nil {
						return err
					}
				}
				more = end == crcG || end == crcQ
			}
		case zEOF:
			if sink != nil {
				if h.pos() != pos {
					continue // it is on its way back to where we asked for
				}
				s := sink
				sink = nil
				if err := s.Close(true); err != nil {
					return err
				}
			}
			if err := again(); err != nil {
				return err
			}
		case zFin:
			if sink != nil {
				return errors.New("the file was cut short")
			}
			if err := l.sayHex(at(zFin, 0)); err != nil {
				return err
			}
			for range 2 { // "OO", over and out
				b, err := l.byte(500 * time.Millisecond)
				if err != nil {
					break
				} else if b != 'O' {
					l.in = append([]byte{b}, l.in...)
					break
				}
			}
			return nil
		case zFreeCnt:
			if err := l.sayHex(at(zAck, math.MaxUint32)); err != nil {
				return err
			}
		case zCommand:
			// The protocol lets the sender run commands here. Never.
			return errors.New("the other end asked to run a command on this computer, which is not allowed")
		case zCan, zAbort, zFErr:
			return ErrCancelled
		}
	}
}

func (l *link) zsend(files []File) error {
	var total int64
	for _, f := range files {
		if f.Size > math.MaxUint32 {
			return errBig
		}
		total += f.Size
	}
	// The receiver says what it can do.
	var can4 [4]byte
	for end, found := time.Now().Add(forUser), false; !found; {
		if time.Now().After(end) {
			return ErrSilent
		}
		if err := l.sayHex(at(zRQInit, 0)); err != nil {
			return err
		}
		for last := time.Now().Add(5 * time.Second); !found; {
			h, err := l.next(time.Until(last))
			if soft(err) {
				break
			} else if err != nil {
				return err
			}
			switch h.typ {
			case zRInit:
				can4, found = h.b, true
			case zChallenge:
				h.typ = zAck
				if err := l.sayHex(h); err != nil {
					return err
				}
			case zCan, zAbort:
				return ErrCancelled
			}
		}
	}
	l.tx32, l.ctl = can4[3]&canCRC32 != 0, can4[3]&escCtl != 0
	room := int(can4[0]) | int(can4[1])<<8
	if room == 0 && can4[3]&canOvIO == 0 {
		room = 8 << 10 // it cannot listen while it writes
	}
	var skipped []string
	for i, f := range files {
		if skip, err := l.zsendFile(f, room, len(files)-i, total); err != nil {
			return err
		} else if skip {
			skipped = append(skipped, wireName(f.Name))
		}
		total -= f.Size
	}
	var result error // every file has been taken
	if len(skipped) > 0 {
		result = fmt.Errorf("%w: %s", ErrSkipped, strings.Join(skipped, ", "))
	}
	for range 5 {
		if err := l.sayHex(at(zFin, 0)); err != nil {
			return err
		}
		for {
			h, err := l.next(3 * time.Second)
			if soft(err) {
				break
			} else if err != nil {
				return err
			}
			if h.typ == zFin {
				return cmp.Or(l.line.Write([]byte("OO")), result)
			}
		}
	}
	return result
}

func (l *link) zsendFile(f File, room, left int, bytes int64) (skipped bool, err error) {
	first := l.binHeader(header{typ: zFile, b: [4]byte{3: 1}}) // as it is
	first = l.dataPacket(first, about(f, left, bytes), crcW)
	l.tell(f.Name, 0, f.Size)
	pos, tries := int64(-1), 0
	// answer waits for one of the headers that move the transfer on.
	answer := func(again []byte) (header, error) {
		for {
			h, err := l.next(15 * time.Second)
			if soft(err) || err == nil && h.typ == zNak {
				if tries++; tries > maxTries {
					return h, errGarbled
				}
				if err := l.line.Write(again); err != nil {
					return h, err
				}
				continue
			} else if err != nil {
				return h, err
			}
			switch h.typ {
			case zCan, zAbort, zFErr, zFin:
				return h, ErrCancelled
			case zCRC:
				sum := crc32.NewIEEE()
				if _, err := f.Body.Seek(0, io.SeekStart); err != nil {
					return h, err
				}
				if _, err := io.Copy(sum, io.LimitReader(f.Body, f.Size)); err != nil {
					return h, err
				}
				if err := l.sayHex(at(zCRC, int64(sum.Sum32()))); err != nil {
					return h, err
				}
			default:
				return h, nil
			}
		}
	}
	if err := l.line.Write(first); err != nil {
		return false, err
	}
	asked := time.Now()
	for pos < 0 {
		h, err := answer(first)
		if err != nil {
			return false, err
		}
		if h.typ == zSkip {
			return true, nil
		} else if h.typ == zRPos {
			pos = h.pos()
		} else if h.typ == zRInit && time.Since(asked) > 5*time.Second {
			// It is still waiting, so it did not hear about the file.
			if tries++; tries > maxTries {
				return false, errGarbled
			}
			if err := l.line.Write(first); err != nil {
				return false, err
			}
			asked = time.Now()
		}
	}
	buf, far := make([]byte, 1024), int64(-1)
	back := func(to int64) error {
		if to > f.Size {
			return errStep
		}
		if to > far {
			far, tries = to, 0
		} else if tries++; tries > maxTries {
			return errGarbled
		}
		pos = to
		return nil
	}
	if err := back(pos); err != nil {
		return false, err
	}
	// How much may be on its way. A slow line behind a big buffer takes all at
	// once, and then nobody knows how far the file is, or can stop it.
	const step, least, most = 8 << 10, 32 << 10, 1 << 20
	type mark struct {
		pos  int64
		time time.Time
	}
	acked, window, marks := pos, int64(least), []mark(nil)
	heard := func(p int64) {
		if p <= acked || p > pos {
			return
		}
		acked, tries = p, 0
		for len(marks) > 0 && marks[0].pos <= p {
			if took := time.Since(marks[0].time); took < 500*time.Millisecond {
				window = min(window+step, most)
			} else if took > 2*time.Second {
				window = max(window/2, least)
			}
			marks = marks[1:]
		}
		l.tell(f.Name, acked, f.Size)
	}
	for {
		acked, marks = pos, nil
		if _, err := f.Body.Seek(pos, io.SeekStart); err != nil {
			return false, err
		}
		out, sent, moved := l.binHeader(at(zData, pos)), 0, false
		since := 0 // the last request for an answer
		for end := byte(crcG); end == crcG || end == crcQ; {
			end = crcG
			n, err := io.ReadFull(f.Body, buf[:min(int64(len(buf)), f.Size-pos)])
			if err != nil { // it may have become shorter
				return false, errors.New("the file could not be read to its end")
			}
			pos += int64(n)
			sent, since = sent+n, since+n
			if pos == f.Size {
				end = crcE
			} else if room > 0 && sent+len(buf) > room {
				end = crcW
			} else if room == 0 && since >= step {
				end, since = crcQ, 0
			}
			if out = l.dataPacket(out, buf[:n], end); len(out) < 8<<10 && end == crcG {
				continue
			}
			if err := l.line.Write(out); err != nil {
				return false, err
			}
			out = out[:0]
			if room > 0 {
				l.tell(f.Name, pos, f.Size)
			} else if end == crcQ {
				marks = append(marks, mark{pos, time.Now()})
			}
			if end == crcW {
				for want := pos; !moved; {
					h, err := answer(nil)
					if err != nil {
						return false, err
					}
					if h.typ == zRPos {
						if err := back(h.pos()); err != nil {
							return false, err
						}
						moved = true
					} else if h.typ == zAck && h.pos() == want {
						tries, moved = 0, true
					} else if h.typ == zSkip {
						return true, nil
					}
				}
				break
			}
			// The receiver only speaks up when something is wrong.
			h, err := l.heard()
			if err != nil {
				return false, err
			}
			for {
				if h.typ == zSkip {
					return true, nil
				} else if h.typ == zRPos {
					if err := back(h.pos()); err != nil {
						return false, err
					}
					moved = true
					break
				} else if h.typ == zAck {
					heard(h.pos())
				}
				if room > 0 || end == crcE || pos-acked < window {
					break
				}
				// An empty packet asks again, in case the answer was lost.
				if h, err = answer(l.dataPacket(nil, nil, crcQ)); err != nil {
					return false, err
				}
			}
			if moved {
				break
			}
		}
		if moved {
			continue
		}
		last := l.binHeader(at(zEOF, pos))
		if err := l.line.Write(last); err != nil {
			return false, err
		}
		for !moved {
			h, err := answer(last)
			if err != nil {
				return false, err
			}
			switch h.typ {
			case zSkip:
				return true, nil
			case zRInit:
				l.tell(f.Name, f.Size, f.Size)
				return false, nil
			case zAck:
				heard(h.pos())
			case zRPos:
				if err := back(h.pos()); err != nil {
					return false, err
				}
				moved = true
			}
		}
	}
}

// heard returns the last header that has come already, or one of no interest.
func (l *link) heard() (header, error) {
	h := header{typ: zNak}
	for {
		if len(l.in) == 0 {
			n, err := l.line.Read(l.buf[:], 0)
			if errors.Is(err, ErrSilent) {
				return h, nil
			} else if err != nil {
				return h, err
			}
			l.in = l.buf[:n]
		}
		i := bytes.IndexAny(l.in, "*\x18")
		if i < 0 {
			l.in = nil
			continue
		}
		l.in = l.in[i:]
		x, err := l.next(time.Second)
		if soft(err) {
			continue
		} else if err != nil {
			return h, err
		}
		switch x.typ {
		case zCan, zAbort, zFErr, zFin:
			return h, ErrCancelled
		case zRPos, zSkip:
			h = x
		case zAck:
			if h.typ == zNak || h.typ == zAck {
				h = x
			}
		}
	}
}
