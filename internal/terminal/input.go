package terminal

import (
	"bytes"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/geekterm/geekterm/internal/connection"
	"github.com/geekterm/geekterm/internal/sessions"
)

const (
	// quiet is how long output must pause before a prompt counts.
	quiet = 60 * time.Millisecond
	// promptWait is how long a line of a paste may wait for the prompt.
	promptWait = 30 * time.Second
)

// chunk is input on its way to the connection.
type chunk struct {
	b     []byte
	paste bool
	raw   bool // not text, so not in any character set
	wipe  bool // may be a secret; cleared when it has been sent
	mute  bool // is a secret; never shown by the terminal itself
	tap   *Tap // the script it comes from
}

// watch follows the last line of the output.
type watch struct {
	line  []byte
	lines int
	at    time.Time
}

func (w *watch) see(b []byte) {
	w.at = time.Now()
	if i := bytes.LastIndexByte(b, '\n'); i >= 0 {
		w.lines += bytes.Count(b, []byte{'\n'})
		w.line, b = w.line[:0], b[i+1:]
	}
	if w.line = append(w.line, b...); len(w.line) > 1024 {
		w.line = append(w.line[:0], w.line[len(w.line)-512:]...)
	}
}

var escapes = regexp.MustCompile("\x1b(\\[[0-?]*[ -/]*[@-~]|\\][^\x07\x1b\r\n]*(\x07|\x1b\\\\)?|[@-Z\\\\^_=>()][0-9A-B]?)")

// text is the line as a person sees it.
func (w *watch) text() string {
	s := escapes.ReplaceAllString(string(w.line), "")
	s = strings.TrimRight(s, "\r\x00")
	return s[strings.LastIndexByte(s, '\r')+1:]
}

// Answers the terminal gives by itself, such as its kind and the focus.
var report = regexp.MustCompile("^(\x1b(\\[[?>0-9;]*[cnRIO]|[P\\]].*))+$")

// typed notes whether a line is half written, as anti-idle text would then
// become part of it, or run it.
func (t *term) typed(b []byte) {
	if report.Match(b) {
		return
	}
	if t.auto != nil && t.auto.on && !(t.auto.extra && t.auto.byHand(t.eff.DeviceKind, b)) {
		t.auto.on = false
		t.auto.cancel() // the user has taken over
		if !t.auto.extra {
			go t.Notice("The automatic login stopped because you typed")
		}
	}
	if t.tap != nil {
		t.tap.cancel(ErrTaken)
		t.tap.drop()
	}
	t.lastInput = time.Now()
	if t.rec != nil {
		t.rec.typed(b, t.out.text())
	}
	for _, c := range b {
		switch c {
		case '\r', '\n', 3, 4, 21: // Enter, Ctrl+C, Ctrl+D, Ctrl+U
			t.half = false
		default:
			t.half = true
		}
	}
}

// pace writes a paste no faster than the equipment takes it. It returns false
// when the connection is gone.
func (t *term) pace(conn connection.Conn, b []byte) bool {
	e := t.eff
	if e.CharDelayMs == 0 && e.LineDelayMs == 0 && e.PastePrompt == "" {
		_, err := conn.Write(t.codec.Encode(b))
		return err == nil
	}
	t.mu.Lock()
	t.pasting, t.stopPaste = true, make(chan struct{})
	stop := t.stopPaste
	if t.sending != nil && t.sending.dropped {
		close(stop)
	}
	t.mu.Unlock()
	defer func() {
		t.mu.Lock()
		t.pasting = false
		t.mu.Unlock()
	}()
	// A program that asked for it gets the paste in brackets and holds it
	// until the end, so there is no prompt between the lines.
	open, shut := []byte("\x1b[200~"), []byte("\x1b[201~")
	bracket := bytes.HasPrefix(b, open)
	ended := func() bool {
		if bracket {
			_, err := conn.Write(shut)
			return err == nil
		}
		return true
	}
	if bracket {
		b = bytes.TrimSuffix(b[len(open):], shut)
		if _, err := conn.Write(open); err != nil {
			return false
		}
	}
	sleep := func(d time.Duration) bool {
		if d <= 0 {
			select {
			case <-stop:
				return false
			default:
				return t.ctx.Err() == nil
			}
		}
		h := time.NewTimer(d)
		defer h.Stop()
		select {
		case <-h.C:
			return true
		case <-stop:
		case <-t.ctx.Done():
		}
		return false
	}
	char, line := time.Duration(e.CharDelayMs)*time.Millisecond, time.Duration(e.LineDelayMs)*time.Millisecond
	for len(b) > 0 {
		n := bytes.IndexByte(b, '\r') + 1
		if n == 0 {
			n = len(b)
		}
		row, enter := b[:n], b[n-1] == '\r'
		b = b[n:]
		t.mu.Lock()
		before := t.out.lines
		t.mu.Unlock()
		for len(row) > 0 {
			k := len(row)
			if char > 0 {
				_, k = utf8.DecodeRune(row)
			}
			if _, err := conn.Write(t.codec.Encode(row[:k])); err != nil {
				return false
			}
			if row = row[k:]; !sleep(char) {
				return ended()
			}
		}
		if !enter || len(b) == 0 {
			continue
		}
		if e.PastePrompt != "" && !bracket {
			for sent := time.Now(); !t.prompted(before); {
				if time.Since(sent) > t.promptWait {
					t.Notice("The rest of the paste was dropped: no prompt appeared")
					return true
				}
				if !sleep(20 * time.Millisecond) {
					return true
				}
			}
		}
		if !sleep(line) {
			return ended()
		}
	}
	return ended()
}

// prompted reports whether the equipment has answered and is ready again.
func (t *term) prompted(before int) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.out.lines <= before || time.Since(t.out.at) < quiet {
		return false
	}
	s := strings.TrimRight(t.out.text(), " ")
	return s != "" && strings.ContainsAny(s[len(s)-1:], t.eff.PastePrompt)
}

// antiIdle sends the user's text when nothing has been typed for a while.
func (t *term) antiIdle(sec int, text string) {
	keys, err := sessions.Keys(text)
	if sec <= 0 || err != nil || len(keys) == 0 {
		return
	}
	every := time.Duration(sec) * time.Second
	h := time.NewTimer(every)
	defer h.Stop()
	for {
		select {
		case <-h.C:
		case <-t.ctx.Done():
			return
		}
		t.mu.Lock()
		wait := every - time.Since(t.lastInput)
		if wait <= 0 {
			wait = every
			if !t.half && !t.pasting && len(t.input) == 0 && (t.auto == nil || !t.auto.on || t.auto.extra) && t.tap == nil && !sessions.AsksSecret.MatchString(t.out.text()) {
				t.input = append(t.input, chunk{b: keys})
				t.inputSize += len(keys)
				t.cond.Broadcast()
			}
		}
		t.mu.Unlock()
		h.Reset(wait)
	}
}
