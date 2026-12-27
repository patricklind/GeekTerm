package terminal

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"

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
	return t.auto != nil && (t.auto.on || !t.auto.secret.IsZero() && time.Since(t.auto.secret) < doubt)
}

var errStepOver = errors.New("the question changed before the answer was ready")

// login answers the equipment by the session's steps. It stops for good when
// a text does not come, or when the user types.
func (t *term) login(steps []sessions.LoginStep) {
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
	t.input = append(t.input, chunk{b: b, wipe: true})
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
