package terminal

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"slices"
	"sync"
	"time"
)

// A terminal can go from one window to another without its connection noticing.
// Between the two is a relay, which the terminal takes for its window:
//
//	old window  move-leave   nothing more is typed here
//	core        move-left    after the last output, with a ticket
//	old window  frames of type 4 with what is on the screen, then move-pack
//	new window  move-join    on a stream of its own, with the ticket
//	core        move-arrived, the screen, what came meanwhile, a question that
//	            is still open, move-settled
//	core        move-done    to the old window, which has kept it until now
//
// If nobody comes for it the old window gets it back. A terminal without a
// connection goes the same way, on a stream that begins with move-idle.
const (
	frameScreen = 4

	// moveWait is how long a new window may take to open and ask.
	moveWait = 30 * time.Second
	// maxScreen bounds what the screen and its history may take.
	maxScreen = 64 << 20
)

type relay struct {
	e      *Engine
	ctx    context.Context
	cancel context.CancelFunc

	sending sync.Mutex // held while a frame is on its way to a window

	mu     sync.Mutex
	at     Stream
	freed  chan struct{} // closed when another window has it
	first  []byte
	ticket string // "" when it is not moving
	packed bool
	ready  chan struct{} // closed when it is packed, or not moving after all
	about  json.RawMessage
	screen [][]byte
	size   int
	held   [][]byte // came while it was moving
	timer  *time.Timer
	asks   []asked // questions nobody has answered yet
	late   bool    // the frame read last came while it was moving
}

// A question belongs to the terminal and not to a window. The one that shows
// the terminal when the move is over gets it.
type asked struct {
	id    int
	frame []byte
}

type moving struct {
	Type   string          `json:"type"`
	Ticket string          `json:"ticket,omitempty"`
	Data   json.RawMessage `json:"data,omitempty"`
}

func message(m moving) []byte {
	b, _ := json.Marshal(m)
	return append([]byte{frameControl}, b...)
}

// moves reads a frame that is for the relay and not for the terminal.
func moves(b []byte) (m moving, ok bool) {
	if len(b) == 0 || b[0] != frameControl || !bytes.HasPrefix(b[1:], []byte(`{"type":"move-`)) {
		return m, false
	}
	return m, json.Unmarshal(b[1:], &m) == nil
}

// Host serves a stream from a window until the terminal has ended or is in
// another window. The caller then closes the stream.
func (e *Engine) Host(s Stream) {
	b, err := s.Receive()
	if err != nil {
		return
	}
	m, move := moves(b)
	if move && m.Type == "move-join" {
		e.mu.Lock()
		r := e.moving[m.Ticket]
		e.mu.Unlock()
		if r == nil {
			s.Send(message(moving{Type: "move-gone"}))
			return
		}
		if freed := r.join(m.Ticket, s); freed != nil {
			r.wait(freed)
		}
		return
	}
	r := &relay{e: e, at: s, freed: make(chan struct{})}
	r.ctx, r.cancel = context.WithCancel(context.Background())
	freed := r.freed
	if move && m.Type == "move-idle" {
		go r.idle()
	} else if !move {
		r.first = b
		go func() {
			defer r.end()
			e.Serve(r)
		}()
	} else {
		return
	}
	r.wait(freed)
}

func (r *relay) wait(freed chan struct{}) {
	select {
	case <-freed:
	case <-r.ctx.Done():
	}
}

// idle is the terminal of one that has no connection. It ends in the new window.
func (r *relay) idle() {
	defer r.end()
	for {
		if _, err := r.Receive(); err != nil {
			return
		}
	}
}

func (r *relay) end() {
	r.mu.Lock()
	r.asks = nil // nobody waits for the answers any more
	r.mu.Unlock()
	r.stay("") // so that its last words are heard
	r.mu.Lock()
	r.forget()
	r.mu.Unlock()
	r.cancel()
}

// forget makes the ticket worthless. The caller holds mu.
func (r *relay) forget() {
	if r.ticket == "" {
		return
	}
	r.timer.Stop()
	if !r.packed {
		close(r.ready)
	}
	r.e.mu.Lock()
	delete(r.e.moving, r.ticket)
	r.e.mu.Unlock()
	r.ticket, r.packed, r.about, r.screen, r.size, r.held = "", false, nil, nil, 0, nil
}

func (r *relay) Context() context.Context { return r.ctx }

// Send is called by the terminal. What it sends while it is moving is bounded,
// as nobody acknowledges it before it is there.
func (r *relay) Send(b []byte) error {
	r.sending.Lock()
	defer r.sending.Unlock()
	r.mu.Lock()
	if r.ticket != "" {
		r.held = append(r.held, b)
		r.mu.Unlock()
		return nil
	}
	at := r.at
	r.mu.Unlock()
	return at.Send(b)
}

// ask sends a question and keeps it for another window until it is settled.
func (r *relay) ask(id int, frame []byte) {
	r.sending.Lock()
	defer r.sending.Unlock()
	r.mu.Lock()
	r.asks = append(r.asks, asked{id, frame})
	at, moving := r.at, r.ticket != ""
	r.mu.Unlock()
	if !moving { // else it comes with the terminal
		at.Send(frame)
	}
}

// settle forgets a question that needs no answer any more.
func (r *relay) settle(id int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.asks = slices.DeleteFunc(r.asks, func(a asked) bool { return a.id == id })
}

// answered settles a question, unless its answer came while the terminal was on
// its way: then the window that gets it asks, and an answer from the one it
// leaves is too much. The move may be over by now, so what counts is when the
// answer was read.
func (r *relay) answered(id int) bool {
	r.mu.Lock()
	late := r.late
	r.mu.Unlock()
	if !late {
		r.settle(id)
	}
	return !late
}

func (r *relay) Receive() ([]byte, error) {
	for {
		r.mu.Lock()
		if b := r.first; b != nil {
			r.first = nil
			r.mu.Unlock()
			return b, nil
		}
		at := r.at
		r.mu.Unlock()
		b, err := at.Receive()
		r.mu.Lock()
		moved := r.at != at
		r.late = r.ticket != ""
		r.mu.Unlock()
		if moved {
			continue // nothing more is taken from the window it has left
		}
		if err != nil {
			return nil, err
		}
		if len(b) > 0 && b[0] == frameScreen {
			r.keep(b)
			continue
		}
		m, ok := moves(b)
		if !ok {
			return b, nil
		}
		switch m.Type {
		case "move-leave":
			r.leave()
		case "move-pack":
			r.mu.Lock()
			if r.ticket != "" && !r.packed {
				r.packed, r.about = true, m.Data
				close(r.ready)
			}
			r.mu.Unlock()
		case "move-stay":
			r.stay("")
		}
	}
}

func (r *relay) keep(b []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ticket == "" || r.packed || r.size+len(b) > maxScreen {
		return
	}
	r.screen, r.size = append(r.screen, b), r.size+len(b)
}

func (r *relay) leave() {
	r.sending.Lock()
	defer r.sending.Unlock()
	r.mu.Lock()
	if r.ticket != "" {
		r.mu.Unlock()
		return
	}
	if r.e.Locked != nil && r.e.Locked() {
		at := r.at
		r.mu.Unlock()
		at.Send(message(moving{Type: "move-back"}))
		return
	}
	ticket := rand.Text()
	r.ticket, r.ready = ticket, make(chan struct{})
	r.timer = time.AfterFunc(r.e.moveLimit(), func() { r.stay(ticket) })
	r.e.mu.Lock()
	if r.e.moving == nil {
		r.e.moving = map[string]*relay{}
	}
	r.e.moving[ticket] = r
	r.e.mu.Unlock()
	at := r.at
	r.mu.Unlock()
	at.Send(message(moving{Type: "move-left", Ticket: ticket}))
}

func (e *Engine) moveLimit() time.Duration {
	if e.MoveWait > 0 {
		return e.MoveWait
	}
	return moveWait
}

// stay gives the terminal back to the window it was to leave. A ticket limits
// it to that move.
func (r *relay) stay(ticket string) {
	r.sending.Lock()
	defer r.sending.Unlock()
	r.mu.Lock()
	if r.ticket == "" || ticket != "" && ticket != r.ticket {
		r.mu.Unlock()
		return
	}
	at, held := r.at, r.held
	for _, a := range r.asks {
		held = append(held, a.frame)
	}
	r.forget()
	r.mu.Unlock()
	at.Send(message(moving{Type: "move-back"}))
	for _, b := range held {
		at.Send(b)
	}
}

// join hands the terminal to another window. It returns nil when that did not
// succeed; the terminal is then still where it was.
func (r *relay) join(ticket string, s Stream) chan struct{} {
	// The new window may be quicker than the screen, which comes another way.
	r.mu.Lock()
	ready := r.ready
	r.mu.Unlock()
	select {
	case <-ready:
	case <-s.Context().Done():
		return nil
	}
	r.sending.Lock()
	defer r.sending.Unlock()
	r.mu.Lock()
	if r.ticket != ticket || !r.packed || r.ctx.Err() != nil {
		r.mu.Unlock()
		s.Send(message(moving{Type: "move-gone"}))
		return nil
	}
	frames := append([][]byte{message(moving{Type: "move-arrived", Data: r.about})}, r.screen...)
	frames = append(frames, r.held...)
	for _, a := range r.asks {
		frames = append(frames, a.frame)
	}
	r.mu.Unlock()
	// Send is held back by sending, so held does not grow.
	for _, b := range append(frames, message(moving{Type: "move-settled"})) {
		if s.Send(b) != nil {
			return nil
		}
	}
	r.mu.Lock()
	if r.ctx.Err() != nil { // the old window was closed meanwhile
		r.mu.Unlock()
		return nil
	}
	old, left, freed := r.at, r.freed, make(chan struct{})
	r.at, r.freed = s, freed
	r.forget()
	r.mu.Unlock()
	old.Send(message(moving{Type: "move-done"}))
	close(left)
	return freed
}
