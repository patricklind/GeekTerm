// Package terminal connects one frontend terminal to one connection. A
// terminal lives exactly as long as its stream: closing the tab, reloading or
// losing the window tears the connection down.
//
// Frames start with a type byte.
//
//	frontend -> core:  0 typed bytes | 1 JSON control | 2 pasted bytes
//	core -> frontend:  0 output bytes | 1 JSON event
//
// A terminal can go on in another window; see relay.go.
package terminal

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/geekterm/geekterm/internal/charset"
	"github.com/geekterm/geekterm/internal/configs"
	"github.com/geekterm/geekterm/internal/connection"
	"github.com/geekterm/geekterm/internal/credentials"
	"github.com/geekterm/geekterm/internal/modem"
	"github.com/geekterm/geekterm/internal/security"
	"github.com/geekterm/geekterm/internal/sessions"
	"golang.org/x/crypto/ssh"
)

const (
	frameData    = 0
	frameControl = 1
	framePaste   = 2
	frameRaw     = 3 // reports from the mouse, whose bytes are not text

	// window is how much output may be in flight before the frontend has
	// drawn it. When it is used up we stop reading from the network, so SSH
	// flow control slows the remote side instead of our memory growing.
	window   = 512 << 10
	readSize = 32 << 10
	// maxInput bounds pasted input waiting for a slow remote.
	maxInput = 8 << 20
	// exitWait is how long to wait for an exit status after output has ended.
	exitWait = 2 * time.Second
)

// Stream is the transport to the frontend (Wails' StreamConn).
type Stream interface {
	Send([]byte) error
	Receive() ([]byte, error)
	Context() context.Context
}

type Engine struct {
	Sessions *sessions.Store
	Profiles *credentials.Store
	Secrets  connection.Resolver
	Memory   *credentials.Memory
	HostKeys *security.HostKeys
	Audit    func(kind, detail string)
	LogDir   func() string
	Shell    func() string // that was chosen for local terminals
	// Proxy finds a saved proxy.
	Proxy func(ctx context.Context, id string) (*sessions.Proxy, error)

	NoDefaultKeys bool // tests
	// MoveWait is for tests; see moveWait.
	MoveWait time.Duration

	mu     sync.Mutex
	closed bool
	live   map[*term]chan struct{}
	recs   map[string]*recorder // by terminal, also after it has closed
	moving map[string]*relay    // by ticket

	// Locked tells that nobody may type, as the windows are locked.
	Locked func() bool
	// Ended is told when a terminal that had an SSH connection is gone.
	Ended func(id string)
}

// Place names what a terminal is connected to, the same for the next terminal
// there. It is "" without an SSH connection.
func (e *Engine) Place(id string) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	for t := range e.live {
		if t.id != "" && t.id == id {
			return t.place
		}
	}
	return ""
}

// SSH returns the connection of a terminal, for use beside its shell.
func (e *Engine) SSH(id string) (*ssh.Client, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for t := range e.live {
		if t.id != "" && t.id == id && t.ssh != nil {
			return t.ssh, nil
		}
	}
	return nil, errors.New("the terminal is not connected")
}

// SessionID reports the saved session currently used by a terminal. Quick
// connects and local terminals return an empty id.
func (e *Engine) SessionID(id string) string {
	e.mu.Lock()
	var found *term
	for t := range e.live {
		if t.id == id {
			found = t
			break
		}
	}
	e.mu.Unlock()
	if found == nil {
		return ""
	}
	found.mu.Lock()
	defer found.mu.Unlock()
	return found.sid
}

// SameServer tells whether the saved session of a terminal still leads to the
// server and user that the terminal was connected with.
func (e *Engine) SameServer(ctx context.Context, id string) (bool, error) {
	e.mu.Lock()
	var sid, way string
	for t := range e.live {
		if t.id == id {
			sid, way = t.waySID, t.way
		}
	}
	e.mu.Unlock()
	s, err := e.Sessions.Get(ctx, sid)
	if err != nil {
		return false, err
	}
	eff, err := e.Sessions.Effective(ctx, s)
	return err == nil && way == wayTo(s.Host, eff), err
}

// placeOf is where a typed user name belongs: another server never gets it.
func placeOf(host string, eff sessions.Effective) string {
	return fmt.Sprintf("%q %d %q", host, eff.Port, eff.JumpHostID)
}

func wayTo(host string, eff sessions.Effective) string {
	return fmt.Sprintf("%q %d %q %q", host, eff.Port, eff.Username, eff.CredentialID)
}

// Close ends every terminal, so that logs get their last lines. It waits no
// longer than the limit.
func (e *Engine) Close(limit time.Duration) {
	e.mu.Lock()
	e.closed = true
	var ends []chan struct{}
	for t, end := range e.live {
		t.cancel()
		ends = append(ends, end)
	}
	e.mu.Unlock()
	late := time.After(limit)
	for _, end := range ends {
		select {
		case <-end:
		case <-late:
			return
		}
	}
}

// add registers a terminal; the result is called when it has ended.
func (e *Engine) add(t *term) (func(), bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil, false
	}
	if e.live == nil {
		e.live = map[*term]chan struct{}{}
	}
	end := make(chan struct{})
	e.live[t] = end
	return func() {
		e.mu.Lock()
		delete(e.live, t)
		e.mu.Unlock()
		close(end)
	}, true
}

type control struct {
	Type      string `json:"type"` // open, resize, ack, reply, break, log
	SessionID string `json:"sessionId"`
	Local     bool   `json:"local"`
	Quick     *struct {
		Host string `json:"host"`
		Port int    `json:"port"`
		User string `json:"user"`
	} `json:"quick"`
	User     string   `json:"user"`   // typed for an earlier connection of this terminal
	UserAt   string   `json:"userAt"` // where that was
	Cols     int      `json:"cols"`
	Rows     int      `json:"rows"`
	Bytes    int      `json:"bytes"`
	ID       int      `json:"id"`
	OK       bool     `json:"ok"`
	Remember bool     `json:"remember"`
	Values   []string `json:"values"`
	Action   string   `json:"action"` // log: on, off, pause, resume
}

type event struct {
	Type     string               `json:"type"` // state, notice, question, withdrawn, log, modem, look, device
	State    string               `json:"state,omitempty"`
	Text     string               `json:"text,omitempty"`
	Raw      string               `json:"raw,omitempty"` // what the name of the device was cut from, when that is not sure
	Error    bool                 `json:"error,omitempty"`
	Term     string               `json:"term,omitempty"`  // names the terminal
	Files    bool                 `json:"files,omitempty"` // it can move files
	User     string               `json:"user,omitempty"`  // the name that the user typed, and that worked
	UserAt   string               `json:"userAt,omitempty"`
	Retry    bool                 `json:"retry,omitempty"` // connecting again may help
	ID       int                  `json:"id,omitempty"`
	Question *connection.Question `json:"question,omitempty"`
	// How it looks and what its keys do.
	Kind string         `json:"kind,omitempty"`
	Keys []sessions.Key `json:"keys,omitempty"`
	// Charset is what the other end writes in, "" for UTF-8.
	Charset string `json:"charset,omitempty"`
	// Columns is a fixed width, 0 to follow the window.
	Columns int `json:"columns,omitempty"`
}

type term struct {
	e      *Engine
	s      Stream
	ctx    context.Context
	cancel context.CancelFunc

	mu         sync.Mutex
	sizing     sync.Mutex
	resized    chan struct{}
	cond       *sync.Cond
	inflight   int
	input      []chunk
	inputSize  int
	conn       connection.Conn
	cols, rows int
	replies    map[int]chan connection.Answer

	eff       sessions.Effective // set before the connection is
	codec     *charset.Codec     // likewise; nil for UTF-8
	log       *logger
	out       watch
	device    called
	lastInput time.Time
	half      bool  // a line has been typed but not sent
	own       shown // see give
	pasting   bool
	stopPaste chan struct{}
	auto      *auto  // nil without login steps
	host      string // for questions
	name      string
	sid       string          // of the session, or ""
	rec       *recorder       // follows what the user does
	tap       *Tap            // the script that has the terminal
	sending   *Tap            // the one whose text is being sent
	observe   *OutputObserver // opt-in observer of received terminal output
	raw       *Raw            // has the connection instead of the terminal
	calls     modem.Watch
	route     sync.Mutex // held while output is handed on

	id     string // guarded by Engine.mu, like ssh and place
	place  string
	way    string // where the session waySID led to
	waySID string
	ssh    *ssh.Client

	promptWait time.Duration
	alone      *unattended // nil when there is a window
}

func size(cols, rows int) (int, int) {
	return min(max(cols, 2), 1000), min(max(rows, 1), 1000)
}

// Serve runs one terminal to completion.
func (e *Engine) Serve(s Stream) {
	ctx, cancel := context.WithCancel(s.Context())
	t := &term{e: e, s: s, ctx: ctx, cancel: cancel, replies: map[int]chan connection.Answer{}, resized: make(chan struct{}, 1), promptWait: promptWait}
	t.cond = sync.NewCond(&t.mu)
	t.alone, _ = s.(*unattended)
	defer cancel()
	done, ok := e.add(t)
	if !ok {
		return
	}
	defer done()
	defer t.stopObserver()
	stop := context.AfterFunc(ctx, func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		t.cond.Broadcast()
		if t.conn != nil {
			go t.conn.Close()
		}
	})
	defer stop()

	b, err := s.Receive()
	if err != nil {
		return
	}
	var open control
	if len(b) < 2 || b[0] != frameControl || json.Unmarshal(b[1:], &open) != nil || open.Type != "open" {
		t.state("closed", "protocol error", true)
		return
	}
	t.cols, t.rows = size(open.Cols, open.Rows)
	go t.receive()
	go t.resizer()

	t.state("connecting", "", false)
	conn, err := t.connect(open)
	if err != nil {
		if ctx.Err() == nil {
			t.send(event{Type: "state", State: "closed", Text: Printable(err.Error()), Error: true, Retry: connection.Unreachable(err)})
		}
		return
	}
	defer conn.Close()
	defer t.log.finish()
	t.mu.Lock()
	t.conn, t.lastInput = conn, time.Now()
	t.mu.Unlock()
	if ctx.Err() != nil {
		return
	}
	t.resize() // the window may have changed while connecting
	id, client := rand.Text(), connection.Client(conn)
	e.mu.Lock()
	t.id, t.ssh = id, client
	if client != nil {
		// With the address and the user, as a session can be changed in
		// between, and the key, as an address can lead to another server.
		t.waySID, t.way = t.sid, wayTo(t.host, t.eff)
		t.place = fmt.Sprintf("%q %q %d %q %s", t.sid, t.host, t.eff.Port, client.User(), connection.HostKey(conn))
	}
	e.mu.Unlock()
	if client != nil && e.Ended != nil {
		defer e.Ended(id)
	}
	// Before anyone hears of the terminal, so that nothing gets it until the
	// login is over.
	steps := t.eff.LoginSteps
	pager := t.eff.NoPager && t.alone == nil && configs.Pager(t.eff.DeviceKind, "") != ""
	if len(steps) > 0 || pager {
		c, stop := context.WithCancel(ctx)
		t.mu.Lock()
		t.auto = &auto{ctx: c, cancel: stop, on: true, extra: len(steps) == 0}
		t.mu.Unlock()
	}
	up := event{Type: "state", State: "connected", Term: id, Files: client != nil, User: connection.TypedUser(conn)}
	if up.User != "" {
		up.UserAt = placeOf(t.host, t.eff)
	}
	t.send(up)
	if t.eff.LogEnabled {
		t.logging("on")
	}
	if len(steps) > 0 || pager {
		go t.login(steps, pager)
	}
	go t.write(conn)
	go t.antiIdle(t.eff.AntiIdleSec, t.eff.AntiIdleText)
	t.pump(conn)
	if ctx.Err() == nil {
		// The exit status arrives after the end of output, so closing at once
		// would lose it. A remote that never sends one gets closed.
		late := time.AfterFunc(exitWait, func() { conn.Close() })
		text := conn.Wait()
		late.Stop()
		t.send(event{Type: "state", State: "closed", Text: Printable(text), Retry: text == connection.Lost && !t.loginDoubt()})
	}
}

func (t *term) send(ev event) {
	b, err := json.Marshal(ev)
	if err == nil {
		t.s.Send(append([]byte{frameControl}, b...))
	}
}

func (t *term) state(s, text string, isErr bool) {
	t.send(event{Type: "state", State: s, Text: Printable(text), Error: isErr})
}

// Printable removes control characters from server-supplied text that is shown
// outside the terminal emulator.
func Printable(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || (!unicode.IsControl(r) && !unicode.Is(unicode.Bidi_Control, r)) {
			return r
		}
		return -1
	}, s)
}

func (t *term) Notice(text string) { t.send(event{Type: "notice", Text: Printable(text)}) }

var lastQuestion atomic.Int64

func (t *term) Ask(ctx context.Context, q connection.Question) (connection.Answer, error) {
	if t.alone != nil {
		return connection.Answer{}, t.alone.refuse(q)
	}
	q.Text = Printable(q.Text)
	for i := range q.Fields {
		q.Fields[i].Label = Printable(q.Fields[i].Label)
	}
	ch := make(chan connection.Answer, 1)
	// No two questions have the same number, also not in different connections.
	// An answer that comes late can then never be taken for another one's.
	id := int(lastQuestion.Add(1))
	t.mu.Lock()
	t.replies[id] = ch
	t.mu.Unlock()
	question := event{Type: "question", ID: id, Question: &q}
	r, _ := t.s.(*relay)
	if r != nil {
		b, _ := json.Marshal(question)
		r.ask(id, append([]byte{frameControl}, b...))
	} else {
		t.send(question)
	}
	select {
	case a := <-ch:
		return a, nil
	case <-ctx.Done():
		t.mu.Lock()
		delete(t.replies, id)
		t.mu.Unlock()
		if r != nil {
			r.settle(id)
		}
		t.send(event{Type: "withdrawn", ID: id})
		return connection.Answer{}, ctx.Err()
	}
}

// secrets looks up references, and lets a password manager that is locked ask
// for its password in this terminal.
type secrets struct{ t *term }

func (s secrets) Resolve(ctx context.Context, ref string) (*credentials.Secret, error) {
	return s.t.e.Secrets.Resolve(credentials.WithAsk(ctx, func(ctx context.Context, u credentials.Unlock) (*credentials.Secret, error) {
		// A kind of its own: no text from a server can look like this question.
		a, err := s.t.Ask(ctx, connection.Question{Kind: "unlock", Host: u.Name, Text: u.Detail, Fields: []connection.Field{{Label: "Password"}}})
		if err != nil {
			return nil, err
		}
		if !a.OK || len(a.Values) != 1 {
			return nil, credentials.ErrCancelled
		}
		return credentials.NewSecret([]byte(a.Values[0])), nil
	}), ref)
}

// answer tells whether this is what a terminal says by itself when it is
// asked, such as where the cursor is. That goes on while nobody may type.
func answer(b []byte) bool {
	return len(b) > 2 && b[0] == 0x1b && strings.IndexByte("[]P", b[1]) >= 0 && !bytes.ContainsAny(b, "\r\n\x03")
}

// receive handles frontend frames. It must never block on the connection,
// because the acknowledgements that keep output moving arrive here too.
func (t *term) receive() {
	defer t.cancel()
	for {
		b, err := t.s.Receive()
		if err != nil {
			return
		}
		if len(b) == 0 {
			continue
		}
		shut := t.e.Locked != nil && t.e.Locked()
		if b[0] == frameData || b[0] == framePaste || b[0] == frameRaw {
			if shut && !answer(b[1:]) {
				continue
			}
			t.queue(chunk{b: b[1:], paste: b[0] == framePaste, raw: b[0] == frameRaw})
			continue
		}
		var c control
		if json.Unmarshal(b[1:], &c) != nil || shut && c.Type != "resize" && c.Type != "ack" {
			continue
		}
		switch c.Type {
		case "resize":
			t.mu.Lock()
			t.cols, t.rows = size(c.Cols, c.Rows)
			t.mu.Unlock()
			select {
			case t.resized <- struct{}{}:
			default: // one is waiting and will use the latest size
			}
		case "ack":
			t.mu.Lock()
			t.inflight = max(0, t.inflight-max(0, c.Bytes))
			t.cond.Broadcast()
			t.mu.Unlock()
		case "log":
			t.mu.Lock()
			up := t.conn != nil
			t.mu.Unlock()
			if up {
				t.logging(c.Action)
			}
		case "break":
			t.mu.Lock()
			conn := t.conn
			t.mu.Unlock()
			go t.sendBreak(conn)
		case "reply":
			t.mu.Lock()
			r, _ := t.s.(*relay)
			if ch := t.replies[c.ID]; ch != nil && (r == nil || r.answered(c.ID)) {
				delete(t.replies, c.ID)
				ch <- connection.Answer{OK: c.OK, Values: c.Values, Remember: c.Remember}
			}
			t.mu.Unlock()
		}
	}
}

func (t *term) sendBreak(conn connection.Conn) {
	b, ok := conn.(connection.Breaker)
	if !ok {
		t.Notice("this connection has no break signal")
	} else if err := b.Break(); err != nil {
		t.Notice(err.Error())
	}
}

// resize sends the latest size. The lock keeps an older size from being sent
// after a newer one.
func (t *term) resize() {
	t.sizing.Lock()
	defer t.sizing.Unlock()
	t.mu.Lock()
	cols, rows, conn := t.cols, t.rows, t.conn
	t.mu.Unlock()
	if conn != nil {
		conn.Resize(cols, rows)
	}
}

func (t *term) resizer() {
	for {
		select {
		case <-t.resized:
			t.resize()
		case <-t.ctx.Done():
			return
		}
	}
}

// logging changes the session log and tells the frontend.
func (t *term) logging(action string) {
	path := ""
	switch action {
	case "on":
		var err error
		if path, err = t.log.start(); err != nil {
			t.Notice("Session log: " + err.Error())
		} else {
			t.Notice("Logging to " + path)
		}
	case "off":
		t.log.stop()
	case "pause", "resume":
		t.log.pause(action == "pause")
	default:
		return
	}
	t.send(event{Type: "log", State: t.log.state(), Text: path})
}

func (t *term) queue(c chunk) {
	b := c.b
	t.mu.Lock()
	if t.conn == nil { // typed before the connection was up
		t.mu.Unlock()
		return
	}
	if t.raw != nil {
		// Only Ctrl+C has a meaning now; anything else would hurt the file.
		if !c.paste && len(b) == 1 && b[0] == 3 {
			t.raw.p.cancel(ErrTaken)
		}
		t.mu.Unlock()
		return
	}
	t.typed(b)
	if !c.paste {
		// Esc and Ctrl+C stop a slow paste, and are then sent themselves.
		if t.pasting && len(b) == 1 && (b[0] == 3 || b[0] == 27) {
			select {
			case <-t.stopPaste:
			default:
				close(t.stopPaste)
			}
			t.input = slices.DeleteFunc(t.input, func(x chunk) bool {
				if x.paste {
					t.inputSize -= len(x.b)
				}
				return x.paste
			})
		}
	}
	full := t.inputSize+len(b) > maxInput
	if !full {
		t.input = append(t.input, c)
		t.inputSize += len(b)
		t.cond.Broadcast()
	}
	t.mu.Unlock()
	if full {
		t.Notice("Input discarded: the remote side is not accepting data")
	}
}

func (t *term) write(conn connection.Conn) {
	for {
		t.mu.Lock()
		for len(t.input) == 0 && t.ctx.Err() == nil {
			t.cond.Wait()
		}
		if t.ctx.Err() != nil {
			t.mu.Unlock()
			return
		}
		c := t.input[0]
		t.input = t.input[1:]
		t.sending = c.tap
		if c.tap != nil {
			c.tap.sent(c)
		}
		t.mu.Unlock()
		if c.paste {
			if !t.pace(conn, c.b) {
				return
			}
		} else {
			b := c.b
			if !c.raw {
				b = t.codec.Encode(b)
			}
			err := t.give(conn, b, c.mute, false)
			if c.wipe {
				clear(b)
				clear(c.b)
			}
			if err != nil {
				return
			}
		}
		t.mu.Lock()
		t.inputSize -= len(c.b)
		t.mu.Unlock()
	}
}

func (t *term) pump(conn connection.Conn) {
	for {
		t.mu.Lock()
		for t.inflight >= window && t.ctx.Err() == nil {
			t.cond.Wait()
		}
		t.mu.Unlock()
		if t.ctx.Err() != nil {
			return
		}
		b := make([]byte, readSize+1) // Send keeps the slice, so no reuse
		n, err := conn.Read(b[1:])
		if n > 0 {
			b[0] = frameData
			t.route.Lock()
			ok := t.take(b[1:n+1]) || t.put(b[:n+1])
			t.route.Unlock()
			if !ok {
				return
			}
		}
		if err != nil {
			return
		}
	}
}

// put shows a frame that has just come, after making UTF-8 of it.
func (t *term) put(b []byte) bool {
	if t.codec != nil {
		text := t.codec.Decode(b[1:])
		if len(text) == 0 { // half a character
			return true
		}
		b = append([]byte{frameData}, text...)
	}
	return t.show(b)
}

// show sends a frame of output to the frontend, and to all that follow it. The
// caller holds route. It returns false when the frontend is gone.
func (t *term) show(b []byte) bool {
	text := b[1:]
	if err := t.log.write(text); err != nil {
		t.Notice("Session log stopped: " + err.Error())
		t.send(event{Type: "log", State: "off"})
	}
	t.mu.Lock()
	t.out.see(text)
	t.seeDevice(text)
	if t.rec != nil {
		t.rec.see(text)
	}
	if t.auto != nil {
		t.auto.see(text)
	}
	if t.tap != nil {
		t.tap.see(text)
	}
	observer := t.observe
	var lines []string
	if observer != nil {
		lines = observer.accept(text)
		if sessions.AsksSecret.MatchString(strings.TrimSpace(t.out.text())) {
			observer.clearPending()
			lines = nil
		}
	}
	if t.alone == nil { // nobody acknowledges
		t.inflight += len(text)
	}
	asks := t.calls.See(text)
	if t.tap != nil {
		asks = ""
	}
	t.mu.Unlock()
	if observer != nil {
		observer.deliverLines(lines)
	}
	ok := t.s.Send(b) == nil
	if ok && asks != "" {
		t.send(event{Type: "modem", Text: asks})
	}
	return ok
}

func (t *term) connect(open control) (connection.Conn, error) {
	ctx := t.ctx
	var s *sessions.Session
	var err error
	if open.Local {
		s = &sessions.Session{Name: "local", Protocol: sessions.ProtocolLocal}
	} else if open.Quick != nil {
		h, err := sessions.NormalizeHost(open.Quick.Host)
		if err != nil {
			return nil, err
		}
		s = &sessions.Session{Name: h, Host: h, Protocol: sessions.ProtocolSSH}
		if open.Quick.Port != 0 {
			s.Settings.Port = &open.Quick.Port
		}
		if open.Quick.User != "" {
			s.Settings.Username = &open.Quick.User
		}
	} else if s, err = t.e.Sessions.Get(ctx, open.SessionID); err != nil {
		return nil, fmt.Errorf("session: %w", err)
	}
	if t.eff, err = t.e.Sessions.Effective(ctx, s); err != nil {
		return nil, err
	}
	if s.Protocol == sessions.ProtocolLocal {
		t.eff.NoPager = false // from a folder; the shell here is no equipment
	} else {
		t.codec = charset.New(t.eff.Charset)
	}
	dir := ""
	if t.e.LogDir != nil {
		dir = t.e.LogDir()
	}
	t.log = newLogger(dir, s, t.eff)
	set := t.eff.Charset
	if t.codec == nil {
		set = "" // a local shell
	}
	t.send(event{Type: "look", Text: t.eff.Scheme, Kind: t.eff.DeviceKind, Keys: t.eff.Maps, Charset: set, Columns: t.eff.Columns})
	t.mu.Lock()
	if t.eff.Columns > 0 {
		t.cols = t.eff.Columns // the window follows when it has heard of it
	}
	t.host, t.name, t.sid = s.Host, s.Name, s.ID
	t.mu.Unlock()
	user := open.User
	if open.UserAt != placeOf(s.Host, t.eff) {
		user = ""
	}
	c, err := t.dial(ctx, s, user)
	if err == nil && s.ID != "" && t.alone == nil {
		t.e.Sessions.Touch(ctx, s.ID)
	}
	return c, err
}

func (e *Engine) savedProxy(ctx context.Context, id string) (*sessions.Proxy, error) {
	if e.Proxy == nil {
		return nil, sessions.ErrNoProxy
	}
	return e.Proxy(ctx, id)
}

// dial connects. user is for a session without a user name.
func (t *term) dial(ctx context.Context, s *sessions.Session, user string) (connection.Conn, error) {
	if s.Protocol == sessions.ProtocolLocal {
		shell := ""
		if t.e.Shell != nil {
			shell = t.e.Shell()
		}
		return connection.Local(shell, "xterm-256color", t.cols, t.rows)
	}
	d := &connection.Dialer{HostKeys: t.e.HostKeys, Secrets: secrets{t}, UI: t, Memory: t.e.Memory, Audit: t.e.Audit, NoDefaultKeys: t.e.NoDefaultKeys}
	if s.Protocol == sessions.ProtocolSerial {
		line := connection.Serial{}
		if s.Settings.Serial != nil {
			line = *s.Settings.Serial
		}
		return d.Serial(s.Host, line)
	}
	if sessions.Plaintext(s.Protocol) && !s.Settings.AllowPlaintext {
		return nil, errors.New("this protocol is not encrypted and must be allowed in the session's settings")
	}
	route, err := t.e.Sessions.Route(ctx, s)
	if err != nil {
		return nil, err
	}
	var hops []connection.Target
	for i, h := range route {
		e := h.Effective
		// Only the first server is reached from this computer.
		if i > 0 && (e.ProxyCommand != "" || (e.Proxy != "" && h.Session.Settings.Proxy != nil)) {
			return nil, fmt.Errorf("%s has both a jump host and a proxy; set the proxy on the first jump host", h.Session.Name)
		}
		tg := connection.Target{Name: h.Session.Name, Host: h.Session.Host, Port: e.Port, Username: e.Username, Key: e.Key,
			KeepaliveSec: e.KeepaliveSec, TimeoutSec: e.ConnectTimeoutSec, LegacyAlgorithms: e.LegacyAlgorithms}
		if e.CredentialID != "" {
			if tg.Profile, err = t.e.Profiles.Get(ctx, e.CredentialID); err != nil {
				return nil, err
			}
			if e.ProfileFirst && (tg.Profile.Username != "" || tg.Profile.UsernameRef != "") {
				tg.Username = ""
			}
		}
		if i == 0 {
			tg.Proxy, tg.ProxyCommand = e.Proxy, e.ProxyCommand
			login := e.ProxyCredentialID
			if id, ok := sessions.SavedProxy(e.Proxy); ok {
				p, err := t.e.savedProxy(ctx, id)
				if err != nil {
					return nil, err
				}
				tg.Proxy, login = p.Address, p.CredentialID
			}
			if login != "" {
				if tg.ProxyProfile, err = t.e.Profiles.Get(ctx, login); err != nil {
					return nil, err
				}
			}
		}
		hops = append(hops, tg)
	}
	last := &hops[len(hops)-1]
	if last.AsksUser() {
		last.Username = user
	}
	eff := route[len(route)-1].Effective
	last.Forwards, last.AgentForwarding, last.Command = eff.Forwards, eff.AgentForwarding, eff.RemoteCommand
	if t.alone != nil { // what the user did not ask for just now
		last.Forwards, last.AgentForwarding = nil, false
		if last.Command != "" {
			return nil, errors.New("the session runs a command instead of a shell, and cannot be read by the clock")
		}
	}

	kinds := map[string]connection.Kind{sessions.ProtocolTCP: connection.Raw, sessions.ProtocolTelnet: connection.Telnet, sessions.ProtocolTelnetTLS: connection.TelnetTLS}
	if kind, ok := kinds[s.Protocol]; ok {
		return d.Plain(ctx, hops[:len(hops)-1], *last, kind, eff.TermType, t.cols, t.rows)
	}
	return d.SSH(ctx, hops, eff.TermType, t.cols, t.rows)
}
