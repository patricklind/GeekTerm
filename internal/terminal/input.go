package terminal

import (
	"bytes"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/geekterm/geekterm/internal/charset"
	"github.com/geekterm/geekterm/internal/connection"
	"github.com/geekterm/geekterm/internal/sessions"
)

const (
	// quiet is how long output must pause before a prompt counts.
	quiet = 60 * time.Millisecond
	// promptWait is how long a line of a paste may wait for the prompt.
	promptWait = 30 * time.Second
	// answerWait is how long a line of a paste waits for an answer to the last
	// one, where the terminal shows what is sent.
	answerWait = 2 * time.Second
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
	line := t.out.lines + 1 // where it is shown, if the equipment shows it
	for i, c := range b {
		switch c {
		case '\r', '\n', 3, 4, 21: // Enter, Ctrl+C, Ctrl+D, Ctrl+U
			t.half = false
			// A program with the whole screen gives no new line for each Enter.
			if !t.device.full && (c == '\r' || c == '\n' && (i == 0 || b[i-1] != '\r')) {
				line++
			}
		default:
			t.half = true
			t.device.typed = max(t.device.typed, line)
		}
	}
}

// asksMore is questions for what must not be seen that the others do not have.
var asksMore = regexp.MustCompile(`(?i)(^|[^\pL\pN_.-])(pwd|pw|one-time \pL+|challenge|response|lösenord|passord|wachtwoord|senha|пароль|密码|密碼)([^\pL\pN][^:：?>#$%]{0,80})?[:：?>]$`)

// asksCode is the questions for a code that end as a prompt does.
var asksCode = regexp.MustCompile(`(?i)(^|\s)(pin|otp|token|verification code)(\s[^:?>#$%]{0,80})?>$`)

// hidden reports whether what is typed after line must not be seen. This may be
// too wide: then a line is typed without being shown.
func hidden(line string) bool {
	line = strings.TrimFunc(line, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) })
	return secretLine(line, asksPassword) || secretLine(line, asksMore) || secretLine(line, asksCode) ||
		!strings.HasSuffix(line, ">") && secretLine(line, sessions.AsksSecret) // a folder in a prompt can be called secrets
}

// shown follows a line that the terminal itself shows while it is typed, since
// the far end leaves that to it.
type shown struct {
	typed []byte // since the last Enter, as it is shown
	hide  bool   // it answers a question for a password
	lines int    // of the output, when that was decided
	wait  bool   // a pasted Enter has no answer yet
	enter int    // the lines of the output when it was sent
	late  bool   // none came in time, so the next line may be a password
	quiet bool   // the same, and the lines after it are not waited for
}

// question is the last line without what the user has typed on it.
func (t *term) question() string {
	s := t.out.text()
	for i := len(t.own.typed); i > 0; i-- { // the last of it may be on its way
		if q, ok := strings.CutSuffix(s, string(t.own.typed[:i])); ok {
			return q
		}
	}
	return s
}

// give sends what was typed, or a line of a paste. Where the terminal shows it,
// the answer to a question for a password is not shown.
func (t *term) give(conn connection.Conn, b []byte, mute, paste bool) error {
	s, ok := conn.(connection.Secret)
	if !ok || !s.Shows() {
		write := conn.Write
		if ok && mute { // it can change before this is sent
			write = s.WriteSecret
		}
		_, err := write(b)
		return err
	}
	for len(b) > 0 {
		n := bytes.IndexByte(b, '\r') + 1
		if n > 0 && n < len(b) && b[n] == '\n' {
			n++ // one line end, which would become two when it is sent in parts
		}
		if n == 0 {
			n = len(b)
		}
		hide := t.hides(b[:n], paste) || mute
		write := conn.Write
		if hide {
			write = s.WriteSecret
		}
		if _, err := write(b[:n]); err != nil {
			return err
		}
		b = b[n:]
	}
	return nil
}

// hides reports whether b, which has no Enter but at its end, must be hidden.
func (t *term) hides(b []byte, paste bool) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	w := &t.own
	q := t.question()
	switch {
	case !w.hide:
		w.hide, w.lines = w.late || hidden(q), t.out.lines
	case t.out.lines != w.lines && !hidden(q):
		if prompts(q) { // it has come instead; a message in between is none
			w.hide, w.typed = false, nil
		}
	}
	hide := w.hide
	w.wait, w.late = false, false
	if bytes.ContainsAny(b, "\r\n\x03\x04") {
		w.hide, w.typed = false, nil
		w.wait, w.enter = paste, t.out.lines
	} else if !hide && len(w.typed) < 1024 {
		w.typed = append(w.typed, charset.New(t.eff.Charset).Decode(connection.LocalEcho(b))...)
	}
	return hide
}

// prompts reports whether a line ends as those do that wait for an answer.
func prompts(line string) bool {
	line = strings.TrimSpace(line)
	return hidden(line) || line != "" && strings.ContainsAny(line[len(line)-1:], ":?>#$%]")
}

// answered waits until the far end asks for more after the last pasted line, as
// the next one may be a password. It returns false when the paste is stopped.
func (t *term) answered(stop chan struct{}) bool {
	for end := time.Now().Add(answerWait); ; time.Sleep(5 * time.Millisecond) {
		t.mu.Lock()
		ok := !t.own.wait || t.out.lines > t.own.enter && prompts(t.out.text()) && time.Since(t.out.at) >= quiet
		if ok {
			t.own.quiet = false
		} else if t.own.quiet || time.Now().After(end) || t.ctx.Err() != nil {
			t.own.quiet, t.own.late, ok = true, true, true
		}
		t.mu.Unlock()
		select {
		case <-stop:
			return false
		default:
		}
		if ok {
			return true
		}
	}
}

// pace writes a paste no faster than the equipment takes it. It returns false
// when the connection is gone.
func (t *term) pace(conn connection.Conn, b []byte) bool {
	e := t.eff
	s, ok := conn.(connection.Secret)
	if e.CharDelayMs == 0 && e.LineDelayMs == 0 && e.PastePrompt == "" && !(ok && s.Shows()) {
		return t.give(conn, t.codec.Encode(b), false, false) == nil
	}
	t.mu.Lock()
	t.pasting, t.stopPaste = true, make(chan struct{})
	stop, byHand := t.stopPaste, t.sending == nil // a script waits by itself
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
			return t.give(conn, shut, false, byHand) == nil
		}
		return true
	}
	if bracket {
		b = bytes.TrimSuffix(b[len(open):], shut)
		if err := t.give(conn, open, false, byHand); err != nil {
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
		if byHand && !t.answered(stop) {
			return ended()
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
			if err := t.give(conn, t.codec.Encode(row[:k]), false, byHand); err != nil {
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
