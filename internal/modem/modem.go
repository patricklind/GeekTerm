// Package modem moves files through the terminal itself, with XMODEM, YMODEM,
// ZMODEM and Kermit. It is what is left when there is no network: a boot loader on a
// serial port, or a server behind three others.
package modem

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// Line is the terminal's connection while a transfer has it.
type Line interface {
	// Read waits for at least one byte, and returns ErrSilent when none came.
	// With no time to wait it takes what is there already.
	Read(b []byte, wait time.Duration) (int, error)
	Write(b []byte) error
	// Unread gives back what came after the transfer.
	Unread(b []byte)
}

// Parting is a Line that can be told what to say to stop the transfer. Without
// it, Abort does that.
type Parting interface{ Parting(b []byte) }

// File is one to send.
type File struct {
	Name string
	Size int64
	Time time.Time
	Body io.ReadSeeker
}

// Sink takes one file that is received.
type Sink interface {
	io.Writer
	// Close ends the file; without done it is not whole.
	Close(done bool) error
}

// Offer is what the sender says of a file. Nothing in it can be trusted.
type Offer struct {
	Name string
	Size int64 // -1 when it is not told
	Time time.Time
}

type (
	Create func(Offer) (Sink, error)
	// Tell reports how far the file has come. size is -1 when nobody knows.
	Tell func(name string, done, size int64)
)

// Protocol names.
const (
	X  = "xmodem"
	XK = "xmodem-1k"
	Y  = "ymodem"
	Z  = "zmodem"
	K  = "kermit"
	K7 = "kermit-7" // for a line that only carries seven bits
)

var (
	ErrSilent    = errors.New("the other end does not answer")
	ErrCancelled = errors.New("the other end cancelled the transfer")
	// ErrSkipped names files that the receiver did not take. The rest have been sent.
	ErrSkipped = errors.New("the other end did not want these files; it may have them already")
	// ErrUnsaid is for a file that is sent, and taken packet by packet, when
	// the other end did not say that it was done.
	ErrUnsaid  = errors.New("all of the file was sent, but the other end did not confirm the end of it; check the file")
	errGarbled = errors.New("too many errors on the line")
	errBad     = errors.New("damaged")
	errStep    = errors.New("the two ends have lost each other")
	errBig     = errors.New("the file is too large for this protocol")
)

const (
	soh = 0x01
	stx = 0x02
	eot = 0x04
	ack = 0x06
	bs  = 0x08
	nak = 0x15
	can = 0x18
	sub = 0x1a

	maxTries = 10
)

// Send sends the files. XMODEM knows no names and takes one.
func Send(line Line, protocol string, files []File, tell Tell) error {
	if len(files) == 0 || ((protocol == X || protocol == XK) && len(files) != 1) {
		return errors.New("this protocol sends one file at a time")
	}
	l := &link{line: line, tell: tell}
	defer l.giveBack()
	switch protocol {
	case X, XK:
		return l.xsend(files[0], protocol == XK)
	case Y:
		return l.ysend(files)
	case Z:
		return l.zsend(files)
	case K, K7:
		return l.ksend(files, protocol == K7)
	}
	return errors.New("unknown protocol")
}

// Receive receives until the sender has no more. name is for XMODEM, which
// does not send one.
func Receive(line Line, protocol, name string, create Create, tell Tell) error {
	l := &link{line: line, tell: tell}
	defer l.giveBack()
	switch protocol {
	case X, XK:
		s, err := create(Offer{Name: name, Size: -1})
		if err != nil {
			return err
		}
		return l.body(s, Offer{Name: name, Size: -1})
	case Y:
		return l.yreceive(create)
	case Z:
		return l.zreceive(create)
	case K, K7:
		return l.kreceive(create, protocol == K7)
	}
	return errors.New("unknown protocol")
}

// Abort tells the other end to stop. The backspaces remove what a shell has
// taken as typed.
func Abort(line Line) {
	_ = line.Write([]byte(strings.Repeat("\x18", 10) + strings.Repeat("\b", 10)))
}

// Told reports whether what comes after err is the other end's own words, to
// be shown. While ZMODEM sends, it may be an echo of the file.
func Told(err error, protocol string, up bool) bool {
	return errors.Is(err, ErrSkipped) || errors.Is(err, ErrUnsaid) || errors.Is(err, ErrCancelled) && !(up && protocol == Z)
}

// giveBack leaves out what only was a part of the protocol.
func (l *link) giveBack() { l.line.Unread(bytes.TrimLeft(l.in, "\x18\b")) }

// link reads the line through a buffer.
type link struct {
	line Line
	tell Tell
	in   []byte
	buf  [4096]byte
	tx32 bool // ZMODEM: which check each direction uses
	rx32 bool
	ctl  bool // ZMODEM: all control characters are escaped
}

// before is byte with a deadline, which also holds when the line never stops.
func (l *link) before(last time.Time) (byte, error) {
	wait := time.Until(last)
	if len(l.in) == 0 && wait <= 0 {
		return 0, ErrSilent
	}
	return l.byte(wait)
}

func (l *link) byte(wait time.Duration) (byte, error) {
	if len(l.in) == 0 {
		n, err := l.line.Read(l.buf[:], wait)
		if err != nil {
			return 0, err
		}
		l.in = l.buf[:n]
	}
	b := l.in[0]
	l.in = l.in[1:]
	return b, nil
}

// clear throws away what has come already.
func (l *link) clear() error {
	l.in = nil
	for {
		if _, err := l.line.Read(l.buf[:], 0); errors.Is(err, ErrSilent) {
			return nil
		} else if err != nil {
			return err
		}
	}
}

// settle throws away what comes until the line is quiet.
func (l *link) settle() error {
	l.in = nil
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); {
		if _, err := l.line.Read(l.buf[:], 200*time.Millisecond); errors.Is(err, ErrSilent) {
			return nil
		} else if err != nil {
			return err
		}
	}
	return nil
}

func crc16(b []byte) uint16 {
	var c uint16
	for _, x := range b {
		c ^= uint16(x) << 8
		for range 8 {
			if c&0x8000 != 0 {
				c = c<<1 ^ 0x1021
			} else {
				c <<= 1
			}
		}
	}
	return c
}

// ---- XMODEM ----

// packet reads one packet. Text around it, such as the equipment's own
// messages, is skipped. For EOT there is no data.
func (l *link) packet(crc bool, wait time.Duration) (num byte, data []byte, end bool, err error) {
	size, last := 0, time.Now().Add(wait)
	for size == 0 {
		b, err := l.before(last)
		if err != nil {
			return 0, nil, false, err
		}
		switch b {
		case soh:
			size = 128
		case stx:
			size = 1024
		case eot:
			return 0, nil, true, nil
		case can:
			if b, err := l.byte(time.Second); err == nil && b == can {
				return 0, nil, false, ErrCancelled
			}
		}
	}
	n := 2 + size + 1
	if crc {
		n++
	}
	p := make([]byte, n)
	for i := range p {
		if p[i], err = l.byte(time.Second); errors.Is(err, ErrSilent) {
			return 0, nil, false, errBad
		} else if err != nil {
			return 0, nil, false, err
		}
	}
	data = p[2 : 2+size]
	if p[0] != ^p[1] {
		return 0, nil, false, errBad
	}
	if crc {
		if crc16(data) != uint16(p[n-2])<<8|uint16(p[n-1]) {
			return 0, nil, false, errBad
		}
	} else {
		var sum byte
		for _, b := range data {
			sum += b
		}
		if sum != p[n-1] {
			return 0, nil, false, errBad
		}
	}
	return p[0], data, false, nil
}

// body receives one file and ends the sink.
func (l *link) body(s Sink, o Offer) (err error) {
	ended := false
	defer func() {
		if !ended {
			s.Close(false)
		}
	}()
	crc, began, want, tries, done := true, false, byte(1), 0, int64(0)
	ask := byte('C')
	l.tell(o.Name, 0, o.Size)
	for {
		if ask != 0 {
			if err := l.line.Write([]byte{ask}); err != nil {
				return err
			}
		}
		wait := 10 * time.Second
		if !began {
			wait = 3 * time.Second
		}
		num, data, end, err := l.packet(crc, wait)
		switch {
		case errors.Is(err, errBad) || errors.Is(err, ErrSilent):
			limit := maxTries
			if !began {
				limit = 20 // the sender may still be waiting for its user
			}
			if tries++; tries > limit {
				if errors.Is(err, errBad) {
					return errGarbled
				}
				return err
			}
			if errors.Is(err, errBad) {
				if err := l.settle(); err != nil {
					return err
				}
				ask = nak
				if !began && o.Size < 0 {
					crc = !crc // it may have begun with the other check
				}
			} else if !began && tries%8 < 4 && o.Size < 0 {
				crc, ask = true, 'C'
			} else if !began && o.Size < 0 {
				crc, ask = false, nak // an old sender
			} else if !began {
				ask = 'C'
			} else {
				ask = nak
			}
			continue
		case err != nil:
			return err
		case end:
			// Noise can look like the end. After the real one it is quiet.
			if _, err := l.byte(300 * time.Millisecond); err == nil {
				if tries++; tries > maxTries {
					return errGarbled
				}
				if err := l.settle(); err != nil {
					return err
				}
				ask = nak
				continue
			} else if !errors.Is(err, ErrSilent) {
				return err
			}
			if o.Size >= 0 && done < o.Size {
				return errors.New("the file was cut short")
			}
			ended = true
			if err := s.Close(true); err != nil {
				return err
			}
			return l.line.Write([]byte{ack})
		case num == want-1:
			ask = ack // it did not hear the last answer
			if tries++; tries > maxTries {
				return errGarbled
			}
			continue
		case num != want:
			return errStep
		}
		began, tries, want, ask = true, 0, want+1, ack
		if o.Size >= 0 {
			data = data[:min(int64(len(data)), o.Size-done)]
		}
		if _, err := s.Write(data); err != nil {
			return err
		}
		done += int64(len(data))
		l.tell(o.Name, done, o.Size)
	}
}

// ready waits until the receiver asks for the first packet, and tells whether
// it wants the better check.
func (l *link) ready(wait time.Duration) (bool, error) {
	for last := time.Now().Add(wait); ; {
		b, err := l.before(last)
		if err != nil {
			return false, err
		}
		if b == 'C' || b == nak {
			// The same letter may be part of a message, and is then not alone.
			next, err := l.byte(100 * time.Millisecond)
			if errors.Is(err, ErrSilent) || err == nil && next == b {
				return b == 'C', nil
			} else if err != nil {
				return false, err
			}
			b = next
		}
		switch b {
		case can:
			if b, err := l.byte(time.Second); err == nil && b == can {
				return false, ErrCancelled
			}
		}
	}
}

// answered sends b until it is acknowledged. Some boot loaders ask again with
// C. When going it is that, and before it may be an old one from the start.
func (l *link) answered(b []byte, going bool) error {
	for range maxTries {
		if err := l.clear(); err != nil { // an old answer is not one to this
			return err
		}
		if err := l.line.Write(b); err != nil {
			return err
		}
		// A slow line has much to send before anybody can answer.
		for sent, last := time.Now(), time.Now().Add(15*time.Second); ; {
			c, err := l.before(last)
			if errors.Is(err, ErrSilent) {
				break
			} else if err != nil {
				return err
			}
			if c == ack {
				return nil
			} else if c == nak || c == 'C' && (going || time.Since(sent) > 2*time.Second) {
				break
			} else if c == can {
				if c, err := l.byte(time.Second); err == nil && c == can {
					return ErrCancelled
				}
			}
		}
	}
	return errGarbled
}

func (l *link) block(num byte, data []byte, crc, going bool) error {
	p := make([]byte, 0, len(data)+5)
	if len(data) == 1024 {
		p = append(p, stx)
	} else {
		p = append(p, soh)
	}
	p = append(append(p, num, ^num), data...)
	if crc {
		c := crc16(data)
		p = append(p, byte(c>>8), byte(c))
	} else {
		var sum byte
		for _, b := range data {
			sum += b
		}
		p = append(p, sum)
	}
	return l.answered(p, going)
}

func (l *link) blocks(f File, crc, big bool) error {
	buf, num, done := make([]byte, 1024), byte(1), int64(0)
	l.tell(f.Name, 0, f.Size)
	for done < f.Size {
		n := 128
		if big && crc && f.Size-done >= 1024 {
			n = 1024
		}
		got, err := io.ReadFull(f.Body, buf[:min(int64(n), f.Size-done)])
		if err != nil {
			return errors.New("the file could not be read to its end")
		}
		for i := got; i < n; i++ {
			buf[i] = sub
		}
		if err := l.block(num, buf[:n], crc, done > 0); err != nil {
			return err
		}
		num, done = num+1, done+int64(got)
		l.tell(f.Name, done, f.Size)
	}
	return l.finish()
}

// finish tells the receiver that the file has ended. It has taken all of it by
// then, and may leave before its last answer is on its way: rz does. What
// comes is then a shell's prompt, and to a shell the same byte means that the
// user logs out, so it is not sent again to anyone who writes text.
func (l *link) finish() error {
	const quiet = 3 * time.Second
	for range maxTries {
		if err := l.clear(); err != nil {
			return err
		}
		if err := l.line.Write([]byte{eot}); err != nil {
			return err
		}
		var text []byte
		letters := 0
		for sent, last := time.Now(), time.Now().Add(15*time.Second); ; {
			until := last
			if letters > 1 {
				if q := time.Now().Add(quiet); q.Before(last) {
					until = q
				}
			}
			c, err := l.before(until)
			if errors.Is(err, ErrSilent) {
				break
			} else if err != nil {
				return err
			}
			if c == ack && letters < 2 {
				return nil
			} else if c == ack {
				l.in = append(text, l.in...)
				return nil
			}
			if c == nak { // it still listens, whatever it wrote
				letters = 0
				break
			} else if c == can {
				if next, err := l.byte(time.Second); err == nil && next == can {
					l.in = append(text, bytes.TrimLeft(l.in, "\x18\b")...)
					return ErrCancelled
				} else if err == nil {
					l.in = append([]byte{next}, l.in...)
				}
				continue
			} else if c == 'C' && letters == 0 && time.Since(sent) > 2*time.Second {
				// Asked again, unless it begins a word.
				next, err := l.byte(100 * time.Millisecond)
				if errors.Is(err, ErrSilent) {
					break
				} else if err != nil {
					return err
				}
				l.in = append([]byte{next}, l.in...)
			}
			if c >= ' ' && c < 0x7f {
				letters++
			}
			if letters > 0 {
				text = append(text, c)
			}
		}
		if letters > 1 {
			l.in = append(text, l.in...) // for the screen
			return ErrUnsaid
		}
	}
	return errGarbled
}

const forUser = 60 * time.Second // to start the other end

func (l *link) xsend(f File, big bool) error {
	crc, err := l.ready(forUser)
	if err != nil {
		return err
	}
	return l.blocks(f, crc, big)
}

// ---- YMODEM ----

// about describes a file, for YMODEM and ZMODEM.
func about(f File, left int, bytes int64) []byte {
	return fmt.Appendf(nil, "%s\x00%d %o 100644 0 %d %d\x00", wireName(f.Name), f.Size, max(0, f.Time.Unix()), left, bytes)
}

func wireName(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return '_'
		}
		return r
	}, s)
	for len(s) > 200 {
		s = s[:len(s)-1]
	}
	return strings.ToValidUTF8(s, "")
}

func parseAbout(b []byte) Offer {
	name, rest, _ := strings.Cut(string(b), "\x00")
	if r := []rune(name); len(r) > 200 {
		name = string(r[len(r)-200:]) // the end is the file
	}
	rest, _, _ = strings.Cut(rest, "\x00")
	o := Offer{Name: name, Size: -1}
	f := strings.Fields(rest)
	if len(f) > 0 {
		if n, err := strconv.ParseInt(f[0], 10, 64); err == nil && n >= 0 {
			o.Size = n
		}
	}
	if len(f) > 1 {
		if n, err := strconv.ParseInt(f[1], 8, 64); err == nil && n > 0 && n < 1<<40 {
			o.Time = time.Unix(n, 0)
		}
	}
	return o
}

func (l *link) ysend(files []File) error {
	wait, unsaid := forUser, false
	for i := 0; ; i++ {
		if i == len(files) {
			if err := l.yend(); err != nil || !unsaid {
				return err
			}
			return ErrUnsaid
		}
		crc, err := l.ready(wait)
		if err != nil {
			return err
		}
		wait = 30 * time.Second
		f := files[i]
		var left int64
		for _, x := range files[i:] {
			left += x.Size
		}
		head := about(f, len(files)-i, left)
		p := make([]byte, 128)
		if len(head) > 128 {
			p = make([]byte, 1024)
		}
		copy(p, head)
		if err := l.block(0, p, crc, false); err != nil {
			return err
		}
		if crc, err = l.ready(wait); err != nil {
			return err
		}
		// If more are to be sent, the receiver tells by asking for the next.
		if err := l.blocks(f, crc, true); errors.Is(err, ErrUnsaid) {
			unsaid = true
		} else if err != nil {
			return err
		} else {
			unsaid = false
		}
	}
}

// yend says that there are no more files. All have been taken, so it is no
// mistake if nobody listens: a boot loader may have started what it got.
func (l *link) yend() error {
	var text []byte
	said := false
	defer func() { l.in = append(text, l.in...) }()
	for last := time.Now().Add(5 * time.Second); ; {
		b, err := l.before(last)
		if errors.Is(err, ErrSilent) {
			return nil
		} else if err != nil {
			return err
		}
		if b != 'C' && b != nak {
			if b == ack && said {
				return nil
			} else if b != ack {
				text = append(text, b)
			}
			continue
		}
		if next, err := l.byte(100 * time.Millisecond); err == nil {
			l.in = append([]byte{next}, l.in...)
			if next != b {
				text = append(text, b)
				continue
			}
		} else if !errors.Is(err, ErrSilent) {
			return err
		}
		if err := l.clear(); err != nil {
			return err
		}
		p := append([]byte{soh, 0, 0xff}, make([]byte, 128)...)
		if b == 'C' {
			p = append(p, 0) // the check of nothing but zeros
		}
		if err := l.line.Write(append(p, 0)); err != nil {
			return err
		}
		said = true
	}
}

func (l *link) yreceive(create Create) error {
	ask, tries, limit := byte('C'), 0, 20
	for {
		if err := l.line.Write([]byte{ask}); err != nil {
			return err
		}
		num, data, end, err := l.packet(true, 3*time.Second)
		switch {
		case errors.Is(err, errBad) || errors.Is(err, ErrSilent):
			if tries++; tries > limit {
				return err
			}
			ask = 'C'
			if errors.Is(err, errBad) {
				if err := l.settle(); err != nil {
					return err
				}
				ask = nak
			}
			continue
		case err != nil:
			return err
		case end:
			if tries++; tries > limit {
				return errStep
			}
			if err := l.line.Write([]byte{ack}); err != nil { // the last one was lost
				return err
			}
			ask = 'C'
			continue
		case num != 0:
			return errStep
		}
		if err := l.line.Write([]byte{ack}); err != nil {
			return err
		}
		if data[0] == 0 {
			return nil
		}
		o := parseAbout(data)
		s, err := create(o)
		if err != nil {
			return err
		}
		if err := l.body(s, o); err != nil {
			return err
		}
		ask, tries, limit = 'C', 0, maxTries
	}
}
