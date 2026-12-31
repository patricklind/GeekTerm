package script

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/geekterm/geekterm/internal/terminal"
)

// Event tells the interface how a script is doing.
type Event struct {
	Run   string `json:"run"`
	Term  string `json:"term"`
	Name  string `json:"name"`  // of the script
	State string `json:"state"` // running, done, failed, stopped
	Line  string `json:"line"`  // what it printed, one or more lines
	Error string `json:"error"`
}

var errStopped = errors.New("stopped")

// Manager runs scripts, one at a time in each terminal.
type Manager struct {
	Engine *terminal.Engine
	Dir    func() string // where save() puts files
	Emit   func(Event)
	Audit  func(kind, detail string)

	mu   sync.Mutex
	runs map[string]run
}

type run struct {
	kind string // the audit name it was started under
	stop context.CancelCauseFunc
}

// Busy tells whether something with a kind that begins like this is running.
func (m *Manager) Busy(kind string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.runs {
		if strings.HasPrefix(r.kind, kind) {
			return true
		}
	}
	return false
}

// Start runs a script in a terminal and returns the name of the run.
func (m *Manager) Start(term, name, src string) (string, error) {
	if err := Check(src); err != nil {
		return "", err
	}
	return m.Do(term, name, "script.started", m.Emit, func(tap *terminal.Tap, print func(string)) error {
		return outside(tap, order{Name: tap.Name, Host: tap.Host, Source: src}, print,
			func(name, text string) (string, error) { return terminal.SaveOutput(m.Dir(), name, text) })
	})
}

// Do gives work a terminal, under the same rules as a script: it is alone with
// it, and ends when the user types or stops it.
func (m *Manager) Do(term, name, audit string, emit func(Event), work func(tap *terminal.Tap, print func(string)) error) (string, error) {
	ctx, cancel := context.WithCancelCause(context.Background())
	tap, err := m.Engine.Attach(ctx, term)
	if err != nil {
		cancel(nil)
		return "", err
	}
	id := rand.Text()
	m.mu.Lock()
	if m.runs == nil {
		m.runs = map[string]run{}
	}
	m.runs[id] = run{audit, cancel}
	m.mu.Unlock()
	if m.Audit != nil {
		m.Audit(audit, name+" "+tap.Name+" "+tap.Host)
	}
	go func() {
		ev := Event{Run: id, Term: term, Name: name, State: "running"}
		emit(ev)
		out := &printer{emit: func(s string) { emit(Event{Run: id, Term: term, Name: name, State: "running", Line: s}) }}
		end := make(chan error, 1)
		go func() (err error) {
			// A mistake in here must not take every terminal down.
			defer func() {
				defer func() { end <- err }()
				if r := recover(); r != nil {
					err = fmt.Errorf("the script could not go on: %v", r)
				}
			}()
			return work(tap, out.add)
		}()
		var err error
		select {
		case err = <-end:
		case <-tap.Context().Done():
			// Some work cannot be broken off at once. The terminal is free all
			// the same, and what still comes is ignored.
			err = context.Cause(tap.Context())
			select {
			case <-end:
			case <-time.After(300 * time.Millisecond):
			}
		}
		tap.Close()
		out.close()
		cancel(nil)
		m.mu.Lock()
		delete(m.runs, id)
		m.mu.Unlock()
		switch {
		case err == nil:
			ev.State = "done"
		case errors.Is(err, errStopped) || errors.Is(err, terminal.ErrTaken):
			ev.State, ev.Error = "stopped", err.Error()
		default:
			ev.State, ev.Error = "failed", terminal.Printable(err.Error())
		}
		emit(ev)
	}()
	return id, nil
}

// printer gathers what is printed, so that a script that prints a lot does not
// flood the interface.
type printer struct {
	emit func(string)
	mu   sync.Mutex
	text strings.Builder
	soon *time.Timer
	shut bool
}

func (p *printer) add(s string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.shut {
		return
	}
	p.text.WriteString(s + "\n")
	if p.soon == nil {
		p.soon = time.AfterFunc(100*time.Millisecond, p.flush)
	}
}

func (p *printer) close() {
	p.flush()
	p.mu.Lock()
	defer p.mu.Unlock()
	p.shut = true
}

func (p *printer) flush() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.soon = nil
	if s := p.text.String(); s != "" {
		p.text.Reset()
		p.emit(s)
	}
}

// Stop ends the runs with these names, or all of them.
func (m *Manager) Stop(ids ...string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, r := range m.runs {
		if len(ids) == 0 || slices.Contains(ids, id) {
			r.stop(errStopped)
		}
	}
}
