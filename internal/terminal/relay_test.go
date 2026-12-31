package terminal

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/connection"
	"github.com/geekterm/geekterm/internal/sessions"
)

func (e *Engine) host(id string) (*client, chan struct{}) {
	c := &client{fakeStream: newStream(), ack: true}
	done := make(chan struct{})
	go func() { e.Host(c.fakeStream); c.cancel(); close(done) }()
	if id != "" {
		c.ctl(map[string]any{"type": "open", "sessionId": id, "cols": 80, "rows": 24})
	}
	return c, done
}

func (c *client) wait(t *testing.T, kind string) moving {
	t.Helper()
	c.until(t, kind, func(e event) bool { return e.Type == kind })
	i := strings.LastIndex(c.raw.String(), `{"type":"`+kind)
	var m moving
	if json.NewDecoder(strings.NewReader(c.raw.String()[i:])).Decode(&m) != nil {
		t.Fatal(c.raw.String())
	}
	return m
}

func (c *client) pack(t *testing.T, screen string) string {
	t.Helper()
	c.ctl(moving{Type: "move-leave"})
	ticket := c.wait(t, "move-left").Ticket
	c.in <- append([]byte{frameScreen}, screen...)
	c.ctl(moving{Type: "move-pack", Data: json.RawMessage(`{"cols":80}`)})
	return ticket
}

func gone(t *testing.T, what string, done chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("%s is still there", what)
	}
}

func TestATerminalGoesOnInAnotherWindow(t *testing.T) {
	e, s := setup(t, 1)
	a, aDone := e.host(s[0].ID)
	term := a.until(t, "connected", connected).Term
	a.typed("size\r")
	a.until(t, "size", func(event) bool { return strings.Contains(a.screen.String(), "80x24") })

	// There and back again, with output that comes while it is on its way.
	from, fromDone, to := a, aDone, (*client)(nil)
	for i := range 6 {
		from.typed(fmt.Sprintf("first%d\rsecond%d\r", i, i))
		ticket := from.pack(t, "what was seen")
		to = &client{fakeStream: newStream(), ack: true}
		toDone := make(chan struct{})
		go func(c *client) { e.Host(c.fakeStream); c.cancel(); close(toDone) }(to)
		to.ctl(moving{Type: "move-join", Ticket: ticket})
		if m := to.wait(t, "move-arrived"); string(m.Data) != `{"cols":80}` {
			t.Fatalf("%s", m.Data)
		}
		to.wait(t, "move-settled")
		from.wait(t, "move-done")
		gone(t, "the old window", fromDone)
		from.typed("lost\r")
		to.typed(fmt.Sprintf("third%d\r", i))
		to.until(t, "echo", func(event) bool { return strings.Contains(to.screen.String(), fmt.Sprintf("third%d", i)) })
		both := from.screen.String() + to.screen.String()
		x, y := strings.Index(both, fmt.Sprintf("first%d", i)), strings.Index(both, fmt.Sprintf("second%d", i))
		if x < 0 || y < x || strings.Contains(to.screen.String(), "lost") {
			t.Fatalf("round %d: %q", i, both)
		}
		from, fromDone = to, toDone
	}
	if _, err := e.SSH(term); err != nil {
		t.Fatal(err)
	}
	from.ctl(map[string]any{"type": "resize", "cols": 101, "rows": 31})
	time.Sleep(50 * time.Millisecond)
	from.typed("size\r")
	from.until(t, "resize", func(event) bool { return strings.Contains(from.screen.String(), "101x31") })
	from.cancel() // losing the window ends it, also this one
	gone(t, "the last window", fromDone)
	for range 100 {
		if _, err := e.SSH(term); err != nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := e.SSH(term); err == nil || len(e.moving) != 0 {
		t.Fatal("something is left")
	}
}

func TestATerminalNobodyTakesComesBack(t *testing.T) {
	e, s := setup(t, 1)
	e.MoveWait = 300 * time.Millisecond
	a, _ := e.host(s[0].ID)
	defer a.cancel()
	a.until(t, "connected", connected)
	a.typed("while away\r")
	ticket := a.pack(t, "")
	a.wait(t, "move-back")
	a.typed("home again\r")
	a.until(t, "echo", func(event) bool { return strings.Contains(a.screen.String(), "home again") })
	if !strings.Contains(a.screen.String(), "while away") {
		t.Fatalf("%q", a.screen.String())
	}
	b, done := e.host("")
	b.ctl(moving{Type: "move-join", Ticket: ticket})
	b.wait(t, "move-gone")
	gone(t, "the one that was late", done)
}

func TestMovingOnlyWhatIsReady(t *testing.T) {
	e, s := setup(t, 1)
	a, done := e.host(s[0].ID)
	a.until(t, "connected", connected)
	a.ctl(moving{Type: "move-leave"})
	ticket := a.wait(t, "move-left").Ticket
	b, bDone := e.host("") // before the screen is there
	b.ctl(moving{Type: "move-join", Ticket: ticket})
	select {
	case <-bDone:
		t.Fatal("it was turned away")
	case <-time.After(100 * time.Millisecond):
	}
	a.ctl(moving{Type: "move-stay"})
	a.wait(t, "move-back")
	b.wait(t, "move-gone")
	gone(t, "the early one", bDone)
	// It ends while it is on its way: the old window hears why.
	a.typed("exit 5\r")
	a.ctl(moving{Type: "move-leave"})
	a.until(t, "closed", func(e event) bool { return e.State == "closed" })
	gone(t, "the terminal", done)

	e, s = setup(t, 1)
	e.Locked = func() bool { return true }
	c, _ := e.host(s[0].ID)
	defer c.cancel()
	c.ctl(moving{Type: "move-leave"})
	c.wait(t, "move-back")
}

func TestATerminalWithoutConnectionMoves(t *testing.T) {
	e := &Engine{}
	a, aDone := e.host("")
	a.ctl(moving{Type: "move-idle"})
	ticket := a.pack(t, "old text")
	b, bDone := e.host("")
	b.ctl(moving{Type: "move-join", Ticket: ticket})
	b.wait(t, "move-arrived")
	seen := false
	for !seen {
		f := <-b.out
		seen = bytes.Equal(f, []byte("\x04old text"))
	}
	b.wait(t, "move-settled")
	gone(t, "the old window", aDone)
	b.cancel()
	gone(t, "the new window", bDone)
}

// joins opens a window that takes the terminal with this ticket.
func joins(t *testing.T, e *Engine, ticket string) *client {
	t.Helper()
	c := &client{fakeStream: newStream(), ack: true}
	go func() { e.Host(c.fakeStream); c.cancel() }()
	t.Cleanup(c.cancel)
	c.ctl(moving{Type: "move-join", Ticket: ticket})
	return c
}

func asks(ev event) bool { return ev.Question != nil }

func reply(c *client, id int, value string) {
	c.ctl(map[string]any{"type": "reply", "id": id, "ok": true, "values": []string{value}})
}

func TestAnOpenQuestionGoesWithTheTerminal(t *testing.T) {
	login := func(c net.Conn, line func() string) {
		fmt.Fprint(c, "login: ")
		line()
		fmt.Fprint(c, "\r\nPassword: ")
		line()
	}
	port, got := switchd(t, login)
	e, _ := setup(t, 0)
	s := session(t, e, port, sessions.LoginStep{Wait: "login:", Send: "username"}, sessions.LoginStep{Wait: "password", Send: "password"})
	a, aDone := e.host(s.ID)
	q := a.until(t, "the question", asks)
	// Another terminal that waits for an answer of its own is not touched.
	otherPort, otherGot := switchd(t, login)
	other, _ := e.host(session(t, e, otherPort, sessions.LoginStep{Wait: "login:", Send: "username"}).ID)
	t.Cleanup(other.cancel)
	otherQ := other.until(t, "the other question", asks)

	ticket := a.pack(t, "login: ")
	reply(a, q.ID, "on its way") // the terminal is not here any more
	b := joins(t, e, ticket)
	again := b.until(t, "the question in the new window", func(ev event) bool { return asks(ev) || ev.Type == "move-settled" })
	if again.ID != q.ID || again.Question == nil || again.Question.Fields[0] != q.Question.Fields[0] {
		t.Fatalf("%+v, not %+v", again, q)
	}
	b.wait(t, "move-settled")
	gone(t, "the old window", aDone)
	reply(a, q.ID, "too late")
	reply(b, otherQ.ID, "wrong terminal")
	reply(b, q.ID, "bo")
	sent(t, got, "bo\r")
	pw := b.until(t, "the password", asks)
	if pw.ID == q.ID {
		t.Fatal("the same question was asked again")
	}
	reply(b, q.ID, "twice")

	// It has been answered, so only the new one goes along.
	c := joins(t, e, b.pack(t, ""))
	if ev := c.until(t, "the open question", asks); ev.ID != pw.ID {
		t.Fatalf("%+v", ev)
	}
	c.wait(t, "move-settled")
	reply(c, pw.ID, "pw")
	sent(t, got, "pw\r")
	if len(got) > 0 || len(otherGot) > 0 {
		t.Fatal("an answer went to more than the one who asked")
	}
	reply(other, otherQ.ID, "eve")
	sent(t, otherGot, "eve\r")
}

func TestAnOpenQuestionComesBackWithTheTerminal(t *testing.T) {
	port, got := switchd(t, func(c net.Conn, line func() string) { fmt.Fprint(c, "login: "); line() })
	e, _ := setup(t, 0)
	a, _ := e.host(session(t, e, port, sessions.LoginStep{Wait: "login:", Send: "username"}).ID)
	defer a.cancel()
	q := a.until(t, "the question", asks)
	a.pack(t, "")
	a.ctl(moving{Type: "move-stay"})
	a.wait(t, "move-back")
	if again := a.until(t, "the question again", asks); again.ID != q.ID {
		t.Fatalf("%+v", again)
	}
	reply(a, q.ID, "bo")
	sent(t, got, "bo\r")
}

func TestAQuestionThatIsWithdrawnDoesNotMove(t *testing.T) {
	at := newStream()
	r := &relay{e: &Engine{}, at: at, freed: make(chan struct{})}
	r.ctx, r.cancel = context.WithCancel(context.Background())
	defer r.cancel()
	x := &term{e: r.e, s: r, replies: map[int]chan connection.Answer{}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { x.Ask(ctx, connection.Question{Text: "q"}); close(done) }()
	if b := <-at.out; !bytes.Contains(b, []byte(`"question"`)) {
		t.Fatalf("%s", b)
	}
	r.leave()
	cancel()
	<-done
	r.stay("")
	for len(at.out) > 0 {
		if b := <-at.out; bytes.Contains(b, []byte(`"question"`)) {
			t.Fatal("the question came back")
		}
	}
}

func TestAnAnswerReadDuringAMoveIsNotTakenAfterIt(t *testing.T) {
	old, next := newStream(), newStream()
	r := &relay{e: &Engine{}, at: old, freed: make(chan struct{})}
	r.ctx, r.cancel = context.WithCancel(context.Background())
	defer r.cancel()
	r.ask(7, []byte{frameControl})
	r.leave()
	old.in <- append([]byte{frameControl}, `{"type":"reply","id":7}`...)
	if _, err := r.Receive(); err != nil {
		t.Fatal(err)
	}
	// The move is over before the terminal has looked at what it read.
	r.mu.Lock()
	ticket := r.ticket
	r.packed = true
	close(r.ready)
	r.mu.Unlock()
	if r.join(ticket, next) == nil {
		t.Fatal("it did not move")
	}
	if r.answered(7) || len(r.asks) != 1 {
		t.Fatal("the window it left answered the question")
	}
	next.in <- append([]byte{frameControl}, `{"type":"reply","id":7}`...)
	if _, err := r.Receive(); err != nil {
		t.Fatal(err)
	}
	if !r.answered(7) || len(r.asks) != 0 {
		t.Fatal("the new window could not answer it")
	}
}
