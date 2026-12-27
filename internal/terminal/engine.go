// Package terminal connects one frontend terminal to one connection. A
// terminal lives exactly as long as its stream: closing the tab, reloading or
// losing the window tears the connection down.
//
// Frames start with a type byte.
//
//	frontend -> core:  0 input bytes | 1 JSON control
//	core -> frontend:  0 output bytes | 1 JSON event
package terminal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/geekterm/geekterm/internal/connection"
	"github.com/geekterm/geekterm/internal/credentials"
	"github.com/geekterm/geekterm/internal/security"
	"github.com/geekterm/geekterm/internal/sessions"
)

const (
	frameData    = 0
	frameControl = 1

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
	HostKeys *security.HostKeys
	Audit    func(kind, detail string)
	LogDir   func() string

	NoDefaultKeys bool // tests
}

type control struct {
	Type      string `json:"type"` // open, resize, ack, reply, break
	SessionID string `json:"sessionId"`
	Local     bool   `json:"local"`
	Quick     *struct {
		Host string `json:"host"`
		Port int    `json:"port"`
		User string `json:"user"`
	} `json:"quick"`
	Cols   int      `json:"cols"`
	Rows   int      `json:"rows"`
	Bytes  int      `json:"bytes"`
	ID     int      `json:"id"`
	OK     bool     `json:"ok"`
	Values []string `json:"values"`
}

type event struct {
	Type     string               `json:"type"` // state, notice, question
	State    string               `json:"state,omitempty"`
	Text     string               `json:"text,omitempty"`
	Error    bool                 `json:"error,omitempty"`
	Retry    bool                 `json:"retry,omitempty"` // connecting again may help
	ID       int                  `json:"id,omitempty"`
	Question *connection.Question `json:"question,omitempty"`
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
	input      [][]byte
	inputSize  int
	conn       connection.Conn
	cols, rows int
	replies    map[int]chan connection.Answer
	nextID     int
}

func size(cols, rows int) (int, int) {
	return min(max(cols, 2), 1000), min(max(rows, 1), 1000)
}

// Serve runs one terminal to completion.
func (e *Engine) Serve(s Stream) {
	ctx, cancel := context.WithCancel(s.Context())
	t := &term{e: e, s: s, ctx: ctx, cancel: cancel, replies: map[int]chan connection.Answer{}, resized: make(chan struct{}, 1)}
	t.cond = sync.NewCond(&t.mu)
	defer cancel()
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
	conn, log, err := t.connect(open)
	if err != nil {
		if ctx.Err() == nil {
			t.send(event{Type: "state", State: "closed", Text: Printable(err.Error()), Error: true, Retry: connection.Unreachable(err)})
		}
		return
	}
	defer conn.Close()
	if log != nil {
		defer log.Close()
	}
	t.mu.Lock()
	t.conn = conn
	t.mu.Unlock()
	if ctx.Err() != nil {
		return
	}
	t.resize() // the window may have changed while connecting
	t.state("connected", "", false)
	go t.write(conn)
	t.pump(conn, log)
	if ctx.Err() == nil {
		// The exit status arrives after the end of output, so closing at once
		// would lose it. A remote that never sends one gets closed.
		late := time.AfterFunc(exitWait, func() { conn.Close() })
		text := conn.Wait()
		late.Stop()
		t.send(event{Type: "state", State: "closed", Text: Printable(text), Retry: text == connection.Lost})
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

func (t *term) Ask(ctx context.Context, q connection.Question) (connection.Answer, error) {
	q.Text = Printable(q.Text)
	for i := range q.Fields {
		q.Fields[i].Label = Printable(q.Fields[i].Label)
	}
	ch := make(chan connection.Answer, 1)
	t.mu.Lock()
	t.nextID++
	id := t.nextID
	t.replies[id] = ch
	t.mu.Unlock()
	t.send(event{Type: "question", ID: id, Question: &q})
	select {
	case a := <-ch:
		return a, nil
	case <-ctx.Done():
		return connection.Answer{}, ctx.Err()
	}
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
		if b[0] == frameData {
			t.queue(b[1:])
			continue
		}
		var c control
		if json.Unmarshal(b[1:], &c) != nil {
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
		case "break":
			t.mu.Lock()
			conn := t.conn
			t.mu.Unlock()
			go t.sendBreak(conn)
		case "reply":
			t.mu.Lock()
			if ch := t.replies[c.ID]; ch != nil {
				delete(t.replies, c.ID)
				ch <- connection.Answer{OK: c.OK, Values: c.Values}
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

func (t *term) queue(b []byte) {
	t.mu.Lock()
	if t.conn == nil { // typed before the connection was up
		t.mu.Unlock()
		return
	}
	full := t.inputSize+len(b) > maxInput
	if !full {
		t.input = append(t.input, b)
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
		b := t.input[0]
		t.input = t.input[1:]
		t.mu.Unlock()
		if _, err := conn.Write(b); err != nil {
			return
		}
		t.mu.Lock()
		t.inputSize -= len(b)
		t.mu.Unlock()
	}
}

func (t *term) pump(conn connection.Conn, log *os.File) {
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
			if log != nil {
				if _, werr := log.Write(b[1 : n+1]); werr != nil {
					t.Notice("Session log stopped: " + werr.Error())
					log = nil
				}
			}
			t.mu.Lock()
			t.inflight += n
			t.mu.Unlock()
			if t.s.Send(b[:n+1]) != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}

func (t *term) connect(open control) (connection.Conn, *os.File, error) {
	ctx := t.ctx
	if open.Local {
		c, err := connection.Local("xterm-256color", t.cols, t.rows)
		return c, nil, err
	}
	var s *sessions.Session
	var err error
	if open.Quick != nil {
		h, err := sessions.NormalizeHost(open.Quick.Host)
		if err != nil {
			return nil, nil, err
		}
		s = &sessions.Session{Name: h, Host: h, Protocol: sessions.ProtocolSSH}
		if open.Quick.Port != 0 {
			s.Settings.Port = &open.Quick.Port
		}
		s.Settings.Username = &open.Quick.User
	} else if s, err = t.e.Sessions.Get(ctx, open.SessionID); err != nil {
		return nil, nil, fmt.Errorf("session: %w", err)
	}
	if s.Protocol == sessions.ProtocolLocal {
		t.e.Sessions.Touch(ctx, s.ID)
		c, err := connection.Local("xterm-256color", t.cols, t.rows)
		return c, nil, err
	}
	d := &connection.Dialer{HostKeys: t.e.HostKeys, Secrets: t.e.Secrets, UI: t, Audit: t.e.Audit, NoDefaultKeys: t.e.NoDefaultKeys}
	if s.Protocol == sessions.ProtocolSerial {
		eff, err := t.e.Sessions.Effective(ctx, s)
		if err != nil {
			return nil, nil, err
		}
		line := connection.Serial{}
		if s.Settings.Serial != nil {
			line = *s.Settings.Serial
		}
		c, err := d.Serial(s.Host, line)
		if err != nil {
			return nil, nil, err
		}
		return c, t.opened(s, eff), nil
	}
	if sessions.Plaintext(s.Protocol) && !s.Settings.AllowPlaintext {
		return nil, nil, errors.New("this protocol is not encrypted and must be allowed in the session's settings")
	}
	route, err := t.e.Sessions.Route(ctx, s)
	if err != nil {
		return nil, nil, err
	}
	var hops []connection.Target
	for i, h := range route {
		e := h.Effective
		// Only the first server is reached from this computer.
		if i > 0 && (e.ProxyCommand != "" || (e.Proxy != "" && h.Session.Settings.Proxy != nil)) {
			return nil, nil, fmt.Errorf("%s has both a jump host and a proxy; set the proxy on the first jump host", h.Session.Name)
		}
		tg := connection.Target{Name: h.Session.Name, Host: h.Session.Host, Port: e.Port, Username: e.Username,
			KeepaliveSec: e.KeepaliveSec, TimeoutSec: e.ConnectTimeoutSec, LegacyAlgorithms: e.LegacyAlgorithms}
		if e.CredentialID != "" {
			if tg.Profile, err = t.e.Profiles.Get(ctx, e.CredentialID); err != nil {
				return nil, nil, err
			}
			if e.ProfileFirst && (tg.Profile.Username != "" || tg.Profile.UsernameRef != "") {
				tg.Username = ""
			}
		}
		if i == 0 {
			tg.Proxy, tg.ProxyCommand = e.Proxy, e.ProxyCommand
			if e.ProxyCredentialID != "" {
				if tg.ProxyProfile, err = t.e.Profiles.Get(ctx, e.ProxyCredentialID); err != nil {
					return nil, nil, err
				}
			}
		}
		hops = append(hops, tg)
	}
	last := &hops[len(hops)-1]
	eff := route[len(route)-1].Effective
	last.Forwards, last.AgentForwarding = eff.Forwards, eff.AgentForwarding

	var c connection.Conn
	if sessions.Plaintext(s.Protocol) {
		c, err = d.Plain(ctx, hops[:len(hops)-1], *last, s.Protocol == sessions.ProtocolTelnet, eff.TermType, t.cols, t.rows)
	} else {
		c, err = d.SSH(ctx, hops, eff.TermType, t.cols, t.rows)
	}
	if err != nil {
		return nil, nil, err
	}
	return c, t.opened(s, eff), nil
}

// opened notes that a session is in use and starts its log, if it has one.
func (t *term) opened(s *sessions.Session, eff sessions.Effective) *os.File {
	if s.ID != "" {
		t.e.Sessions.Touch(t.ctx, s.ID)
	}
	if !eff.LogEnabled || t.e.LogDir == nil {
		return nil
	}
	log, err := openLog(t.e.LogDir(), s.Name)
	if err != nil {
		t.Notice("Session log: " + err.Error())
		return nil
	}
	t.Notice("Logging to " + log.Name())
	return log
}

// openLog creates a new file per connection. Session names are user data and
// may contain path separators, so they are reduced to safe characters.
func openLog(dir, name string) (*os.File, error) {
	if dir == "" {
		return nil, errors.New("no log folder")
	}
	safe := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, name)
	if r := []rune(safe); len(r) > 80 {
		safe = string(r[:80])
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	base := filepath.Join(dir, safe+"_"+time.Now().Format("2006-01-02_150405.000"))
	name = base + ".log"
	for i := 2; ; i++ { // several can start in the same millisecond
		f, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if !errors.Is(err, os.ErrExist) || i > 1000 {
			return f, err
		}
		name = fmt.Sprintf("%s_%d.log", base, i)
	}
}
