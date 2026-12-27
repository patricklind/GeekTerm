package terminal

import (
	"bytes"
	"strconv"
	"unicode/utf8"
)

// maxCode is the longest code that is waited for; what is longer is not one.
const maxCode = 4096

// screen turns output into lines of plain text, as they looked when they were
// done: a line that was erased or written over is not repeated. It takes the
// output as it comes, so its work does not grow with what it already holds.
type screen struct {
	width int // a code cannot move further right than this
	limit int // the most text that is kept, or 0
	done  []byte
	line  []rune
	col   int
	rest  []byte // the start of a code or a letter whose end has not come
	lost  bool   // the oldest text was thrown away
}

func (s *screen) reset() { s.done, s.line, s.col, s.lost = nil, nil, 0, false }

func (s *screen) text() string { return string(s.done) + string(s.line) }

func (s *screen) put(r rune) {
	switch {
	case r == '\n':
		n := len(s.line)
		for n > 0 && s.line[n-1] == ' ' {
			n--
		}
		for _, r := range s.line[:n] {
			s.done = utf8.AppendRune(s.done, r)
		}
		s.done = append(s.done, '\n')
		s.line, s.col = s.line[:0], 0
		if cap(s.line) > 1<<16 {
			s.line = nil
		}
		if s.limit > 0 && len(s.done) > s.limit {
			s.done, s.lost = append([]byte(nil), s.done[len(s.done)-s.limit/2:]...), true
		}
	case r == '\r':
		s.col = 0
	case r == '\b':
		s.col = max(0, s.col-1)
	case r < ' ' && r != '\t', r == 0x7f:
	default:
		if s.limit > 0 && len(s.line) >= s.limit {
			s.line, s.col, s.lost = nil, 0, true
		}
		for len(s.line) < s.col {
			s.line = append(s.line, ' ')
		}
		if s.col < len(s.line) {
			s.line[s.col] = r
		} else {
			s.line = append(s.line, r)
		}
		s.col++
	}
}

func (s *screen) write(b []byte) {
	if len(s.rest) > 0 {
		b = append(s.rest, b...)
		s.rest = nil
	}
	for len(b) > 0 {
		if b[0] == 0x1b {
			n := code(b)
			if n == 0 && len(b) < maxCode {
				break
			}
			if n == 2 && b[1] == 'E' {
				s.put('\n')
			}
			if n > 3 || (n == 3 && b[1] == '[') {
				s.move(b[2:n-1], b[1], b[n-1])
			}
			b = b[max(n, 1):]
			continue
		}
		if !utf8.FullRune(b) {
			break
		}
		r, n := utf8.DecodeRune(b)
		s.put(r)
		b = b[n:]
	}
	s.rest = append([]byte(nil), b...)
}

// move does what a code asks for, where it changes the line.
func (s *screen) move(num []byte, kind, what byte) {
	if kind != '[' {
		return
	}
	if what == 'H' || what == 'f' { // a place on the screen; only the column counts
		_, col, _ := bytes.Cut(num, []byte(";"))
		num, what = col, 'G'
	}
	n, err := strconv.Atoi(string(num))
	if err != nil && len(num) > 0 {
		if n == 0 { // not a number at all
			return
		}
	}
	n = min(max(n, 0), 1000) // the server decides the number
	switch what {
	case 'D':
		s.col = max(0, s.col-max(n, 1))
	case 'C':
		s.col = max(s.col, min(s.col+max(n, 1), max(s.width-1, len(s.line))))
	case 'G':
		s.col = min(max(n, 1)-1, max(s.width-1, len(s.line)))
	case 'K':
		switch {
		case n == 2:
			s.line = s.line[:0]
		case n == 1:
			for i := range s.line[:min(s.col+1, len(s.line))] {
				s.line[i] = ' '
			}
		case n == 0 && s.col < len(s.line):
			s.line = s.line[:s.col]
		}
	}
}

// code gives the length of the code that b starts with, or 0 when its end has
// not come. A title or the like never goes on past the end of the line.
func code(b []byte) int {
	if len(b) < 2 {
		return 0
	}
	switch b[1] {
	case '[':
		for i := 2; i < len(b); i++ {
			if b[i] >= '@' && b[i] <= '~' {
				return i + 1
			}
			if b[i] < ' ' || b[i] > '~' {
				return i // not a code after all
			}
		}
		return 0
	case ']', 'P', '^', '_', 'X':
		i := bytes.IndexAny(b[2:], "\x07\x1b\r\n")
		if i < 0 {
			return 0
		}
		i += 2
		if b[i] == 0x07 {
			return i + 1
		}
		if b[i] == 0x1b && i+1 == len(b) {
			return 0
		}
		if b[i] == 0x1b && b[i+1] == '\\' {
			return i + 2
		}
		return i
	}
	for i := 1; i < len(b); i++ {
		if b[i] < ' ' || b[i] > '/' {
			if b[i] < ' ' {
				return i
			}
			return i + 1
		}
	}
	return 0
}

// Render gives all of some output as plain text.
func Render(b []byte) string {
	s := screen{width: 1000}
	s.write(b)
	return s.text() // the last line keeps its spaces: a pattern may wait for "> "
}
