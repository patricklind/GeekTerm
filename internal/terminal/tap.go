package terminal

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/geekterm/geekterm/internal/sessions"
)

// maxTap is how much output a script may leave unread before the oldest goes.
const maxTap = 4 << 20

var (
	// ErrTaken ends a script when the user types in its terminal.
	ErrTaken  = errors.New("stopped because you typed in the terminal")
	errSecret = errors.New("the equipment asks for a password; use send_password()")
)

// Tap lets a script read and write one connected terminal.
type Tap struct {
	Name, Host string
	Session    string // its id, or "" for one that is not saved
	Port       int
	// What the session says of its equipment.
	Kind, ConfigCommand string

	t      *term
	ctx    context.Context
	cancel context.CancelCauseFunc

	// The rest is guarded by term.mu.
	screen             // unread output
	n        int       // counts arrivals
	entered  int       // how many lines there were at the last Enter
	since    time.Time // when that was
	answered int       // how many there were at the last password
	prompt   string    // the last one seen
	strayed  bool      // a message came after the prompt, so it is not on the last line
	dropped  bool      // what it had left to send is not sent
	body     bool      // a text over several lines, with no prompt between them
}

// Attach gives a script the terminal. Only one at a time can have it.
func (e *Engine) Attach(ctx context.Context, id string) (*Tap, error) {
	e.mu.Lock()
	var t *term
	for x := range e.live {
		if x.id != "" && x.id == id {
			t = x
		}
	}
	e.mu.Unlock()
	if t == nil {
		return nil, errors.New("the terminal is not connected")
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.tap != nil {
		return nil, errors.New("something is already running in this terminal")
	}
	if t.auto != nil && t.auto.on && t.auto.extra { // a script turns the pages itself
		t.auto.on = false
		t.auto.cancel()
	}
	if t.auto != nil && t.auto.on {
		return nil, errors.New("the automatic login has not finished")
	}
	if t.pasting || t.inputSize > 0 {
		return nil, errors.New("something is still being sent to this terminal")
	}
	if t.half {
		return nil, errors.New("a line is half typed in the terminal; press Enter or Ctrl+U there first")
	}
	c, cancel := context.WithCancelCause(ctx)
	p := &Tap{Name: t.name, Host: t.host, Session: t.sid, Port: t.eff.Port, Kind: t.eff.DeviceKind, ConfigCommand: t.eff.ConfigCommand, t: t, ctx: c, cancel: cancel, screen: screen{width: min(t.cols, 500), limit: maxTap}, entered: -1, answered: -1}
	stop := context.AfterFunc(t.ctx, func() { cancel(errors.New("the connection was closed")) })
	context.AfterFunc(c, func() {
		stop()
		if context.Cause(c) != context.Canceled { // it did not end by itself
			t.mu.Lock()
			defer t.mu.Unlock()
			p.drop()
		}
	})
	t.tap = p
	return p, nil
}

// Close gives the terminal back.
func (p *Tap) Close() {
	p.cancel(context.Canceled)
	p.t.mu.Lock()
	defer p.t.mu.Unlock()
	if p.t.tap == p {
		p.t.tap = nil
	}
}

// drop takes back what has not been sent yet. The caller holds term.mu.
func (p *Tap) drop() {
	t := p.t
	if p.dropped {
		return
	}
	p.dropped = true
	t.input = slices.DeleteFunc(t.input, func(c chunk) bool {
		if c.tap == p {
			t.inputSize -= len(c.b)
			if c.wipe {
				clear(c.b)
			}
		}
		return c.tap == p
	})
	if t.pasting && t.sending == p {
		select {
		case <-t.stopPaste:
		default:
			close(t.stopPaste)
		}
	}
}

func (p *Tap) Context() context.Context { return p.ctx }

func (p *Tap) see(b []byte) {
	p.n++
	p.screen.write(b)
}

// sent notes where the terminal was when something of the script's went out,
// so that a prompt or a question from before is not taken for the answer.
func (p *Tap) sent(c chunk) {
	if bytes.IndexByte(c.b, '\r') >= 0 {
		p.entered, p.since = p.t.out.lines, time.Now()
	}
	if c.wipe {
		p.answered = p.t.out.lines
	}
}

const secretWords = `(pass(word|wort|wd|phrase|code)|adgangskode|kodeord|kennwort|contraseña|mot de passe|secret)`

var (
	// asksPassword is what a password may be sent to, while AsksSecret is what
	// nothing else may be sent to: one must not be too wide, the other not too narrow.
	asksPassword = regexp.MustCompile(`(?i)((^|[^\w.-])` + secretWords + `([ (\[][^:?>#$%]{0,80})?[:?>]|^\W*` + secretWords + `)$`)
	onlySecret   = regexp.MustCompile(`(?i)^\W*` + secretWords + `\W*$`)
	menuPrompt   = regexp.MustCompile(`^\[[^\]\s]+@[^\]]+\] /?[\w/ -]*>$`)
	hostPrompt   = regexp.MustCompile(`^[<\[]?[~*]?[\w.@()/:~*-]+[>\]]$`)
)

// atSecret reports whether the cursor is at a question for a password that has
// not been answered. The caller holds term.mu.
func (p *Tap) atSecret(asks *regexp.Regexp) bool {
	return p.t.out.lines > p.answered && secretLine(strings.TrimSpace(p.t.out.text()), asks)
}

func secretLine(s string, asks *regexp.Regexp) bool {
	if s == "" || strings.ContainsAny(s[len(s)-1:], "#$%") {
		return false
	}
	// A prompt may have such a word in its name, or in its menu as RouterOS.
	if menuPrompt.MatchString(s) {
		return false
	}
	if hostPrompt.MatchString(s) && !onlySecret.MatchString(s) {
		return false
	}
	return asks.MatchString(s)
}

func (p *Tap) secret() bool { return p.atSecret(sessions.AsksSecret) }

// idle reports whether all the script has written is sent.
func (p *Tap) idle() bool { return p.t.inputSize == 0 && !p.t.pasting }

const maxPiece = 1024 // of what is sent at a time, so that a stop is quick

// Send types a text and returns when it is sent. A line break is Enter. It is
// refused where a password is asked for, since it would otherwise be a way to
// keep one in a script; that is looked at again for every line.
func (p *Tap) Send(text string) error {
	b := []byte(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\r"), "\n", "\r"))
	for first := true; len(b) > 0; first = false {
		n := bytes.IndexByte(b, '\r') + 1
		if n == 0 {
			n = len(b)
		}
		if n > maxPiece {
			for n = maxPiece; n > maxPiece-utf8.UTFMax && !utf8.RuneStart(b[n]); n-- {
			}
		}
		piece := b[:n:n]
		b = b[n:]
		if !first {
			if err := p.next(); err != nil {
				return err
			}
		}
		if err := p.typeText(piece); err != nil {
			return err
		}
	}
	return p.flush()
}

// next waits for the time to send one more line: when the equipment has
// answered the last one, or has nothing to say to it.
func (p *Tap) next() error {
	if err := p.flush(); err != nil {
		return err
	}
	t := p.t
	t.mu.Lock()
	enter := p.entered >= 0 && time.Since(p.since) < 10*time.Second
	e := t.eff
	if p.body {
		e.PastePrompt = ""
	}
	t.mu.Unlock()
	if !enter {
		return nil
	}
	limit := settled
	if e.PastePrompt != "" {
		limit = t.promptWait
	}
	err := p.until(limit, func() bool {
		if t.out.lines <= p.entered || time.Since(t.out.at) < quiet || time.Since(p.since) < time.Duration(e.LineDelayMs)*time.Millisecond {
			return false
		}
		s := strings.TrimRight(t.out.text(), " ")
		return e.PastePrompt == "" || (s != "" && strings.ContainsAny(s[len(s)-1:], e.PastePrompt)) || p.secret()
	})
	if errors.Is(err, ErrLate) && e.PastePrompt != "" {
		return errors.New("the rest was not sent: no prompt appeared")
	}
	if errors.Is(err, ErrLate) {
		return p.until(time.Minute, func() bool { return time.Since(p.since) >= time.Duration(e.LineDelayMs)*time.Millisecond })
	}
	return err
}

// flush waits until all is sent.
func (p *Tap) flush() error {
	err := p.until(time.Minute, p.idle)
	if errors.Is(err, ErrLate) {
		return errors.New("the remote side is not accepting data")
	}
	return err
}

func (p *Tap) typeText(b []byte) error {
	p.t.mu.Lock()
	defer p.t.mu.Unlock()
	if p.secret() && strings.Trim(string(b), "\r\x03\x04\x1b") != "" {
		return errSecret
	}
	return p.put(chunk{b: b, paste: true}) // keeps to the session's pauses
}

func (p *Tap) put(c chunk) error {
	t := p.t
	if err := context.Cause(p.ctx); err != nil {
		return err
	}
	if p.dropped {
		return ErrTaken
	}
	c.tap = p
	if t.inputSize+len(c.b) > maxInput {
		return errors.New("the remote side is not accepting data")
	}
	p.sent(c)
	t.input = append(t.input, c)
	t.inputSize += len(c.b)
	t.lastInput = time.Now()
	t.cond.Broadcast()
	return nil
}

// SendPassword waits for a question for a password and answers it from the
// session's credential profile, or by asking the user. The script never sees it.
func (p *Tap) SendPassword(wait time.Duration) error {
	t, line := p.t, ""
	// The words may also be in what the script typed, or in a prompt.
	asked := func() bool {
		line = t.out.text()
		return p.idle() && t.out.lines > p.entered && p.atSecret(asksPassword) && (p.prompt == "" || !strings.HasPrefix(strings.TrimSpace(line), p.prompt))
	}
	err := p.until(wait, func() bool { return asked() && time.Since(t.out.at) >= quiet })
	if err != nil {
		return err
	}
	was := line
	b, err := t.credential(p.ctx, sessions.LoginStep{Send: sessions.SendPassword})
	if err != nil {
		return err
	}
	t.mu.Lock()
	ok := asked() && line == was
	if ok {
		p.reset()
		err = p.put(chunk{b: b, wipe: true, mute: true})
	}
	t.mu.Unlock()
	if !ok || err != nil {
		clear(b)
		return cmp.Or(err, errStepOver)
	}
	return p.flush()
}

var (
	// ErrLate is returned when nothing that was waited for came.
	ErrLate = errors.New("it did not come in time")
	errLost = errors.New("more came at once than there is room for, and the first of it is gone")
)

// until calls ok with term.mu held until it is true.
func (p *Tap) until(limit time.Duration, ok func() bool) error {
	for from := time.Now(); ; {
		if err := context.Cause(p.ctx); err != nil {
			return err
		}
		p.t.mu.Lock()
		done := ok()
		p.t.mu.Unlock()
		if done {
			return nil
		}
		if time.Since(from) > limit {
			return ErrLate
		}
		select {
		case <-time.After(20 * time.Millisecond):
		case <-p.ctx.Done():
		}
	}
}

// lookBack is how far back a pattern is looked for again when more has come.
const lookBack = 64 << 10

// Wait reads until one of the patterns appears, and returns the text up to and
// with it, and which one it was.
func (p *Tap) Wait(want []*regexp.Regexp, limit time.Duration) (string, int, error) {
	seen, from, end := -1, 0, time.Now().Add(limit)
	for {
		var s string
		lost, done := false, 0
		err := p.until(max(0, time.Until(end)), func() bool {
			if p.n == seen {
				return false
			}
			seen, lost, done = p.n, p.lost, len(p.done)
			p.lost = false
			if from = min(from, done); from > 0 {
				from = bytes.LastIndexByte(p.done[:from], '\n') + 1
			}
			s = string(p.done[from:]) + string(p.line)
			return true
		})
		if err != nil {
			return "", 0, err
		}
		if lost {
			return "", 0, errLost
		}
		// The search is outside the lock, so the terminal goes on meanwhile.
		first, to, which := -1, 0, 0
		for i, re := range want {
			if m := re.FindStringIndex(s); m != nil && (first < 0 || m[0] < first) {
				first, to, which = m[0], m[1], i
			}
		}
		if first >= 0 {
			if text, ok := p.take(from, s[:to]); ok {
				return text, which, nil
			}
			seen = -1 // the line has been written over
			continue
		}
		from = max(0, done-lookBack)
	}
}

// take removes the text up to and with s, which starts at from. What follows
// stays for the next one to read.
func (p *Tap) take(from int, s string) (string, bool) {
	p.t.mu.Lock()
	defer p.t.mu.Unlock()
	if p.lost || from > len(p.done) {
		return "", false
	}
	n := from + len(s)
	if n <= len(p.done) {
		text := string(p.done[:n])
		p.done = append([]byte(nil), p.done[n:]...)
		return text, text[from:] == s
	}
	text := p.text()
	if len(text) < n || text[from:n] != s {
		return "", false
	}
	k := utf8.RuneCountInString(text[len(p.done):n])
	p.line = append([]rune(nil), p.line[k:]...)
	p.col = max(0, p.col-k)
	p.done = nil
	return text[:n], true
}

var (
	pager = regexp.MustCompile(`(?i)^<?-{2,}\s*\(?more\b.{0,90}$|^\(more \d+%\)$|^press (any key|<?space>?)\b.{0,60}$|^press q to quit\b.{0,90}$|^-- \[q quit.{0,40}\]$|^lines \d+-\d+.{0,30}$|^:$`)
	pages = regexp.MustCompile(`(?i)\(END\)$`)
)

// Room sets how much output may be left unread.
func (p *Tap) Room(n int) {
	p.t.mu.Lock()
	defer p.t.mu.Unlock()
	p.limit = n
}

// AtPrompt gives an error unless the terminal stands at a prompt for commands,
// and not at a question or in a program, where a command would be an answer.
func (p *Tap) AtPrompt() error {
	err := p.until(3*time.Second, func() bool {
		return p.idle() && time.Since(p.t.out.at) >= quiet && isPrompt(strings.TrimSpace(Render(p.t.out.line))) && !p.secret()
	})
	if errors.Is(err, ErrLate) {
		return errors.New("the terminal is not at a prompt for commands; finish what is open there, or press Enter")
	}
	return err
}

// Run sends a command, turns the pages, and returns what came before the
// prompt was back, without the command itself.
func (p *Tap) Run(cmd string, limit time.Duration) (string, error) {
	if strings.ContainsAny(cmd, "\r\n") {
		return "", errors.New("run() takes one line; use it once for each")
	}
	return p.run(cmd, limit)
}

// opensText is what equipment says when it takes the next lines as a text, as
// in "Enter TEXT message.  End with the character '#'."
var opensText = regexp.MustCompile(`(?im)^\W*enter\b.*\b(text|message|banner)\b`)
var opensCertificate = regexp.MustCompile(`(?im)^\W*enter the base 64 encoded (?:ca )?certificate\.?\s*$`)

// openLimit is long, as the right to a command may be asked for on a server.
var openLimit = 30 * time.Second

// Text sends a command that goes on over several lines, such as a banner or a
// certificate import. The lines after the first are only sent when the
// equipment says that it waits for text, since they would be commands
// otherwise. If it does not, opened is false and out is what it said. Else out
// is what came after the last line.
func (p *Tap) Text(lines []string, limit time.Duration) (out string, opened bool, err error) {
	if len(lines) < 2 {
		return "", false, errors.New("a text has more than one line")
	}
	prompt, err := p.begin(limit)
	if err != nil {
		return "", false, err
	}
	if err := p.Send(lines[0] + "\n"); err != nil {
		return "", false, err
	}
	if out, opened, err = p.result(lines[0], prompt, min(limit, openLimit), true); errors.Is(err, errNoPrompt) {
		err = errors.New("the equipment did not say that it waits for the text, so the text was not sent")
	}
	if err != nil || !opened {
		return out, false, err
	}
	body := func(on bool) {
		p.t.mu.Lock()
		p.body = on
		p.t.mu.Unlock()
	}
	body(true)
	defer body(false)
	rest := strings.Join(lines[1:], "\n")
	if err := p.Send(rest + "\n"); err != nil {
		return "", true, err
	}
	out, _, err = p.result(rest, prompt, limit, false)
	// What was written must not be taken for an answer.
	end, all := strings.TrimSpace(lines[len(lines)-1]), strings.Split(out, "\n")
	for i := len(all) - 1; i >= 0; i-- {
		if strings.HasSuffix(strings.TrimSpace(all[i]), end) {
			return strings.Join(all[i+1:], "\n"), true, err
		}
	}
	return out, true, err
}

func (p *Tap) run(cmd string, limit time.Duration) (string, error) {
	prompt, err := p.begin(limit)
	if err != nil {
		return "", err
	}
	if err := p.Send(cmd + "\n"); err != nil {
		return "", err
	}
	out, _, err := p.result(cmd, prompt, limit, false)
	return out, err
}

// begin waits for a prompt that a command can be written at, and gives it.
func (p *Tap) begin(limit time.Duration) (string, error) {
	t, prompt := p.t, ""
	err := p.until(min(limit, 5*time.Second), func() bool {
		prompt = strings.TrimSpace(Render(t.out.line))
		fresh := t.out.lines > p.entered && t.out.lines > p.answered
		if p.strayed && prompt == "" && p.idle() && time.Since(t.out.at) >= quiet {
			p.strayed = false
			_ = p.put(chunk{b: []byte("\r")}) // an empty line brings it back
			return false
		}
		return prompt != "" && p.idle() && fresh && time.Since(t.out.at) >= quiet
	})
	if errors.Is(err, ErrLate) {
		return "", errors.New("there is no prompt to run a command at")
	}
	if err != nil {
		return "", err
	}
	t.mu.Lock()
	secret := p.secret()
	if !secret {
		p.prompt, p.strayed = prompt, false
	}
	p.reset()
	t.mu.Unlock()
	if secret {
		return "", errSecret
	}
	return prompt, nil
}

var errNoPrompt = errors.New("the prompt did not come back")

// result waits until the prompt is back after cmd, and gives what came before
// it. With text it also ends when the equipment asks for one.
func (p *Tap) result(cmd, prompt string, limit time.Duration, text bool) (out string, opened bool, err error) {
	t := p.t
	echo, _, _ := strings.Cut(strings.TrimSpace(cmd), "\n")
	last := ""
	asked, lost, cut, looked, paged := false, false, -1, 0, -1
	err = p.until(limit, func() bool {
		if lost = p.lost; lost {
			return true
		}
		// The answer starts after the line where the command was written.
		// Before that the prompt may be the one from the last command.
		if cut < 0 {
			if i := bytes.Index(p.done[looked:], []byte(echo)); i >= 0 {
				if j := bytes.IndexByte(p.done[looked+i:], '\n'); j >= 0 {
					cut = looked + i + j + 1
				}
			}
			looked = max(0, len(p.done)-len(echo))
		}
		calm := time.Since(t.out.at)
		if t.out.lines <= p.entered || calm < quiet || (cut < 0 && calm < settled) {
			return false
		}
		if len(p.line) > 512 {
			return false
		}
		last = strings.TrimSpace(string(p.line))
		if end := pages.MatchString(last); end || pager.MatchString(last) {
			if p.n != paged && (last != ":" || calm >= settled) {
				paged = p.n
				key := " "
				if end {
					key = "q"
				}
				_ = p.put(chunk{b: []byte(key)})
			}
			return false
		}
		if calm >= settled && p.secret() && !strings.Contains(last, cmd) {
			asked = true
			return true
		}
		at := cut
		if at < 0 { // the command was not repeated as it was written
			at = bytes.IndexByte(p.done, '\n') + 1
		}
		if text && ((last == "" || last == ">") && opensText.Match(p.done[at:]) || opensCertificate.Match(p.done[at:])) {
			opened = true
			p.reset()
			return true
		}
		stop := len(p.done)
		switch {
		case last == prompt:
		case calm >= settled && promptLike(last, prompt):
		case calm >= settled+2*time.Second && len(last) <= 64 && !strings.Contains(strings.TrimRight(last[:max(0, len(last)-1)], " "), " ") && promptEnd(last):
			// Another name, as after a change of it.
		default:
			// A message from the equipment may have come after the prompt.
			i, found := -1, ""
			if calm >= settled {
				i, found = p.promptAbove(prompt, max(cut, 0))
			}
			if i < 0 {
				return false
			}
			stop = i
			last, p.strayed = found, true
		}
		out = strings.TrimSuffix(string(p.done[min(at, stop):stop]), "\n")
		p.prompt = last
		p.reset()
		return true
	})
	switch {
	case lost:
		return "", false, errLost
	case asked:
		return "", false, errSecret
	case errors.Is(err, ErrLate):
		return "", false, fmt.Errorf("%w; the last line is: %s", errNoPrompt, Printable(last))
	case err != nil:
		return "", false, err
	}
	lines := strings.Split(out, "\n")
	for i, l := range lines {
		lines[i] = pagerLeft.ReplaceAllString(l, "")
	}
	return strings.Join(lines, "\n"), opened, nil
}

// Line is what the cursor stands at.
func (p *Tap) Line() string {
	p.t.mu.Lock()
	defer p.t.mu.Unlock()
	return strings.TrimSpace(Render(p.t.out.line))
}

// Prompt is the one that stood there after the last command.
func (p *Tap) Prompt() string {
	p.t.mu.Lock()
	defer p.t.mu.Unlock()
	return p.prompt
}

// promptAbove finds the prompt alone on one of the last lines, and gives where
// that line starts. One that has changed, as in configuration mode, counts when
// only messages of the equipment come after it.
func (p *Tap) promptAbove(prompt string, from int) (int, string) {
	b := p.done[from:]
	messages := false
	if s := strings.TrimSpace(string(p.line)); s != "" {
		messages = notice.MatchString(s)
	} else {
		messages = true
	}
	for range 20 {
		if len(b) == 0 {
			return -1, ""
		}
		i := bytes.LastIndexByte(b[:len(b)-1], '\n') + 1
		s := strings.TrimSpace(string(b[i:]))
		if s == prompt || messages && len(s) <= 128 && promptLike(s, prompt) {
			return from + i, s
		}
		messages = messages && (s == "" || notice.MatchString(s))
		b = b[:i]
	}
	return -1, ""
}

// notice is a message that equipment writes at any time.
var notice = regexp.MustCompile(`%[A-Z][\w-]*-\d-\w+:`)

// Some equipment writes on after the page question instead of erasing it.
var pagerLeft = regexp.MustCompile(`(?i)^\s*<?-{2,}\s*\(?more\b[^\n]{0,20}?-{2,}>?\s*`)

func promptEnd(s string) bool { return s != "" && strings.ContainsAny(s[len(s)-1:], "#>$%]") }

// promptLike allows for a prompt that changes, as in configuration mode.
func promptLike(s, old string) bool {
	if !promptEnd(s) {
		return false
	}
	s, old = strings.TrimLeft(s, "<[~*"), strings.TrimLeft(old, "<[~*")
	n := min(len(s), len(old), 3)
	return s[:n] == old[:n]
}

// SaveOutput writes a file of its own and never replaces one.
func SaveOutput(dir, name, text string) (string, error) {
	path := logName(name, nil)
	// Kinds that no system runs may keep their own ending.
	if p := strings.TrimSuffix(path, ".log"); slices.Contains([]string{".cfg", ".conf", ".csv", ".json", ".xml"}, strings.ToLower(filepath.Ext(p))) {
		path = p
	}
	f, err := createLog(filepath.Join(dir, path), false)
	if err != nil {
		return "", err
	}
	_, err = f.WriteString(text)
	return f.Name(), errors.Join(err, f.Close())
}
