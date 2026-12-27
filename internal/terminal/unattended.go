package terminal

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/geekterm/geekterm/internal/connection"
)

// A terminal without a window, for work at a time when nobody is there. What
// only the user can answer is never answered: the work then fails.

// atPrompt is how long equipment may take to be ready after the login.
const atPrompt = 30 * time.Second

var (
	errNewHost    = errors.New("the server is not known yet; connect to it once yourself and compare the fingerprint")
	errOtherHost  = errors.New("the host key has changed; connect to it yourself and find out why")
	errNeedsLogin = errors.New("it asks for a login that is not saved, or does not accept the one that is")
	errNeedsOpen  = errors.New("the password manager is locked")
)

type away struct{ error }

// Away reports whether the equipment did not answer, so that it does no harm
// to try again later. After a refused login it could lock an account.
func Away(err error) bool {
	var a away
	return errors.As(err, &a)
}

type unattended struct {
	ctx    context.Context
	open   []byte
	up     chan string // the terminal is connected
	mu     sync.Mutex
	asked  error  // the first question
	closed string // why the connection ended
	away   bool   // the equipment never answered
}

func (u *unattended) Context() context.Context { return u.ctx }

func (u *unattended) Receive() ([]byte, error) {
	if b := u.open; b != nil {
		u.open = nil
		return b, nil
	}
	<-u.ctx.Done()
	return nil, u.ctx.Err()
}

func (u *unattended) Send(b []byte) error {
	if b[0] != frameControl {
		return nil
	}
	var e event
	if json.Unmarshal(b[1:], &e) != nil || e.Type != "state" {
		return nil
	}
	switch e.State {
	case "connected":
		u.up <- e.Term
	case "closed":
		u.mu.Lock()
		defer u.mu.Unlock()
		// Error: it never came as far as a terminal.
		u.closed, u.away = e.Text, e.Retry && e.Error
	}
	return nil
}

func (u *unattended) refuse(q connection.Question) error {
	err := errNeedsLogin
	switch q.Kind {
	case "hostkey":
		err = errNewHost
	case "hostkey-changed":
		err = errOtherHost
	case "unlock":
		err = errNeedsOpen
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.asked == nil {
		u.asked = err
	}
	return err
}

// why tells what stopped it, best reason first.
func (u *unattended) why() error {
	u.mu.Lock()
	defer u.mu.Unlock()
	switch {
	case u.asked != nil:
		return u.asked
	case u.away:
		return away{errors.New(u.closed)}
	case u.closed != "":
		return errors.New(u.closed)
	}
	return errors.New("the connection was closed")
}

// Unattended connects to a saved session, waits for its prompt, and gives the
// terminal to work. The connection is closed afterwards.
func (e *Engine) Unattended(ctx context.Context, session string, work func(*Tap) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	open, _ := json.Marshal(control{Type: "open", SessionID: session, Cols: 200, Rows: 50})
	u := &unattended{ctx: ctx, open: append([]byte{frameControl}, open...), up: make(chan string, 1)}
	end := make(chan struct{})
	go func() {
		defer close(end)
		e.Serve(u)
	}()
	defer func() { cancel(); <-end }()
	var id string
	select {
	case id = <-u.up:
	case <-end:
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		return u.why()
	}
	tap, err := e.ready(ctx, id, u, end)
	if err != nil {
		return err
	}
	defer tap.Close()
	return work(tap)
}

// ready waits for the login steps and the prompt.
func (e *Engine) ready(ctx context.Context, id string, u *unattended, end <-chan struct{}) (*Tap, error) {
	var tap *Tap
	var err error
	var late time.Time
	for {
		if tap == nil {
			if tap, err = e.Attach(ctx, id); err == nil {
				late = time.Now().Add(atPrompt)
			}
		}
		if tap != nil {
			if stopped := tap.stopped(); stopped != nil {
				tap.Close()
				u.mu.Lock()
				defer u.mu.Unlock()
				if u.asked != nil {
					return nil, u.asked
				}
				return nil, stopped
			}
			if err = tap.AtPrompt(); err == nil {
				return tap, nil
			}
			if time.Now().After(late) {
				tap.Close()
				return nil, err
			}
		}
		select {
		case <-ctx.Done():
			return nil, context.Cause(ctx)
		case <-end:
			return nil, u.why()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// stopped tells why the login steps did not come to their end, if they did not.
func (p *Tap) stopped() error {
	p.t.mu.Lock()
	defer p.t.mu.Unlock()
	if p.t.auto == nil {
		return nil
	}
	return p.t.auto.failed
}
