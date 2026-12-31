package terminal

import (
	"bytes"
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/geekterm/geekterm/internal/configs"
	"github.com/geekterm/geekterm/internal/connection"
	"github.com/geekterm/geekterm/internal/credentials"
	"github.com/geekterm/geekterm/internal/sessions"
)

const (
	// settled is how long output must pause before a text that is not the
	// last line counts, as a banner may still be on its way.
	settled = 500 * time.Millisecond
	// doubt is how long after a password a lost connection may mean that it
	// was refused.
	doubt = 30 * time.Second
)

// auto is the login steps while they run. Its fields are guarded by term.mu.
type auto struct {
	ctx    context.Context
	cancel context.CancelFunc
	on     bool
	seen   []byte    // since the last answer
	at     time.Time // of the last output
	secret time.Time // when a password was sent
	failed error     // why it stopped before the end
	extra  bool      // the login is over; only the pauses are left to turn off
}

func (a *auto) see(b []byte) {
	if !a.on {
		return
	}
	a.at = time.Now()
	if a.seen = append(a.seen, b...); len(a.seen) > 8192 {
		a.seen = append(a.seen[:0], a.seen[len(a.seen)-4096:]...)
	}
}

func (a *auto) lastLine() string {
	w := watch{line: a.seen[bytes.LastIndexByte(a.seen, '\n')+1:]}
	return w.text()
}

// asked reports whether the equipment is waiting with the text. A name or a
// password only answers the line that the cursor is on, never a banner.
func (a *auto) asked(s sessions.LoginStep) bool {
	calm := time.Since(a.at)
	if len(a.seen) == 0 || calm < quiet {
		return false
	}
	want := strings.ToLower(s.Wait)
	if strings.Contains(strings.ToLower(a.lastLine()), want) {
		return true
	}
	return s.Send == sessions.SendText && calm >= settled &&
		strings.Contains(strings.ToLower(escapes.ReplaceAllString(string(a.seen), "")), want)
}

// loginDoubt reports whether connecting again could repeat a refused password.
func (t *term) loginDoubt() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.auto != nil && (t.auto.on && !t.auto.extra || !t.auto.secret.IsZero() && time.Since(t.auto.secret) < doubt)
}

var errStepOver = errors.New("the question changed before the answer was ready")

// login answers the equipment by the session's steps. It stops for good when
// a text does not come, or when the user types.
func (t *term) login(steps []sessions.LoginStep, pager bool) {
	a := t.auto
	defer func() {
		t.mu.Lock()
		a.on = false
		t.mu.Unlock()
		a.cancel()
	}()
	for _, s := range steps {
		for from := time.Now(); s.Wait != ""; {
			t.mu.Lock()
			ok := a.asked(s)
			t.mu.Unlock()
			if ok {
				break
			}
			if time.Since(from) > t.promptWait {
				t.stopLogin(a, errors.New("This did not appear: "+s.Wait), ". ")
				return
			}
			select {
			case <-time.After(20 * time.Millisecond):
			case <-a.ctx.Done():
				return
			}
		}
		if err := t.answer(a, s); err != nil {
			if a.ctx.Err() == nil {
				t.stopLogin(a, err, ": ")
			}
			return
		}
	}
	if pager {
		t.mu.Lock()
		a.extra = true
		t.mu.Unlock()
		t.noPager(a)
	}
}

// loginLine is a line that asks for a name or a code, and what is typed there.
var loginLine = regexp.MustCompile(`(?i)\b(user ?name|user|login|password|passcode|passphrase|code|response|pin)\b[^:]*:\s*\S*$`)

// byHand reports whether what the user types only logs in, so the equipment
// is still on its way to the first prompt. Anything else may be a command.
func (a *auto) byHand(kind string, b []byte) bool {
	end := bytes.IndexAny(b, "\r\n")
	question := loginLine.MatchString(a.lastLine()) || kind == "asa" && lowPrompt.MatchString(a.lastLine())
	if end == 0 && len(bytes.Trim(b, "\r\n")) == 0 {
		if question {
			a.seen = a.seen[:0] // the question is answered
		}
		return true
	}
	if !question || end >= 0 && len(bytes.Trim(b[end:], "\r\n")) > 0 {
		return false
	}
	if end > 0 {
		a.seen = a.seen[:0] // the question is answered
	}
	return true
}

var (
	lowPrompt = regexp.MustCompile(`^\S+>[^#]*$`) // where only enable helps on ASA
	asksName  = regexp.MustCompile(`(?i)^\W*(user ?name|login|user|response|choice|password)\W*$`)
	oneWord   = regexp.MustCompile(`^(\S+|\(\S+\) \S*)$`) // some show the name as (name) #
)

// ready reports whether the line is the prompt of this kind of equipment,
// more strictly than elsewhere, as nobody has asked for what is sent.
func ready(kind, line string) bool {
	if kind == "asa" && !strings.HasSuffix(line, "#") {
		return false // it is refused before enable
	}
	return isPrompt(line) && line[len(line)-1] != '%' && // that is the shell under Junos
		strings.ContainsRune(configs.ProfileOf(kind).Prompt, rune(line[len(line)-1])) &&
		oneWord.MatchString(line) && !asksName.MatchString(line) && !sessions.AsksSecret.MatchString(line)
}

// noPager waits for the first prompt and turns the pauses off, however long the
// login takes, as on a console where nobody has pressed Enter yet. If the user writes a command or a script begins first, nothing is sent.
func (t *term) noPager(a *auto) {
	for {
		select {
		case <-time.After(20 * time.Millisecond):
		case <-a.ctx.Done():
			return
		}
		t.mu.Lock()
		line := strings.TrimSpace(a.lastLine())
		if a.ctx.Err() == nil && !t.half && !t.pasting && len(t.input) == 0 && time.Since(a.at) >= settled && ready(t.eff.DeviceKind, line) {
			b := []byte(configs.Pager(t.eff.DeviceKind, line) + "\r")
			a.on = false
			t.input = append(t.input, chunk{b: b})
			t.inputSize += len(b)
			t.lastInput = time.Now()
			t.cond.Broadcast()
			t.mu.Unlock()
			return
		}
		t.mu.Unlock()
	}
}

func (t *term) stopLogin(a *auto, err error, between string) {
	t.mu.Lock()
	a.failed = err
	t.mu.Unlock()
	t.Notice("The automatic login stopped" + between + err.Error())
}

func (t *term) answer(a *auto, s sessions.LoginStep) error {
	t.mu.Lock()
	line := a.lastLine()
	t.mu.Unlock()
	var b []byte
	var err error
	if s.Send == sessions.SendText {
		b, err = sessions.Keys(s.Text)
	} else {
		b, err = t.credential(a.ctx, s)
	}
	if err != nil {
		return err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if a.ctx.Err() != nil {
		clear(b)
		return a.ctx.Err()
	}
	// Approving a password takes time. The equipment may have given up, and
	// would then show or run what it gets.
	if s.Send != sessions.SendText && a.lastLine() != line {
		clear(b)
		return errStepOver
	}
	if s.Send == sessions.SendPassword || s.Send == sessions.SendOTP {
		a.secret = time.Now()
	}
	a.seen, a.at = a.seen[:0], time.Now()
	secret := s.Send == sessions.SendPassword || s.Send == sessions.SendOTP || sessions.AsksSecret.MatchString(line)
	t.input = append(t.input, chunk{b: b, wipe: true, mute: secret})
	t.inputSize += len(b)
	t.lastInput = time.Now()
	t.cond.Broadcast()
	return nil
}

// credential looks up a name or a password, or asks for it, and adds Enter.
func (t *term) credential(ctx context.Context, s sessions.LoginStep) ([]byte, error) {
	id := s.CredentialID
	if id == "" {
		id = t.eff.CredentialID
	}
	p := &credentials.Profile{}
	if id != "" {
		var err error
		if p, err = t.e.Profiles.Get(ctx, id); err != nil {
			return nil, err
		}
	}
	var value, ref string
	field := connection.Field{Label: "Password"}
	switch s.Send {
	case sessions.SendUsername:
		field = connection.Field{Label: "User name", Echo: true}
		value, ref = p.Username, p.UsernameRef
		if u := t.eff.Username; s.CredentialID == "" && u != "" && (!t.eff.ProfileFirst || value == "" && ref == "") {
			value, ref = u, ""
		}
	case sessions.SendPassword:
		ref = p.PasswordRef
	case sessions.SendOTP:
		field.Label, ref = "Verification code", p.OTPRef
	}
	var b []byte
	if value != "" {
		b = []byte(value)
	} else if ref != "" {
		v, err := secrets{t}.Resolve(ctx, ref)
		if err != nil {
			return nil, err
		}
		defer v.Wipe()
		b = slices.Clone(v.Bytes())
	} else {
		a, err := t.Ask(ctx, connection.Question{Kind: "auth", Host: t.host, Text: field.Label, Fields: []connection.Field{field}})
		if err != nil {
			return nil, err
		}
		if !a.OK || len(a.Values) != 1 {
			return nil, errors.New("cancelled")
		}
		b = []byte(a.Values[0])
	}
	// A line break would send the rest as a command.
	if bytes.ContainsFunc(b, unicode.IsControl) {
		clear(b)
		return nil, errors.New("the credential has control characters or more than one line")
	}
	if t.e.Audit != nil {
		t.e.Audit("login."+s.Send, t.host)
	}
	out := append(make([]byte, 0, len(b)+1), b...) // no copy is left behind
	clear(b)
	return append(out, '\r'), nil
}
