package terminal

import (
	"errors"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const maxObservedLine = 4096
const observedLineTTL = 30 * time.Second

// OutputObserver sees only decoded device-to-window output from term.show.
// It retains one bounded, incomplete line and never records a transcript.
type OutputObserver struct {
	mu         sync.Mutex
	line       strings.Builder
	escape     byte
	discard    bool
	paused     bool
	on         bool
	deliver    func(string)
	timer      *time.Timer
	generation uint64
}

func newOutputObserver(deliver func(string)) *OutputObserver {
	return &OutputObserver{on: true, deliver: deliver}
}

// accept strips terminal control sequences for matching without touching the
// original bytes sent to xterm. Completed lines are returned for delivery.
func (o *OutputObserver) accept(chunk []byte) []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	if !o.on || o.paused {
		return nil
	}
	var lines []string
	for _, b := range chunk {
		if o.escape != 0 {
			switch o.escape {
			case 1: // ESC; recognize CSI, OSC and other short sequences
				if b == '[' {
					o.escape = 2
					continue
				}
				if b == ']' {
					o.escape = 3
					continue
				}
				o.escape = 0
			case 2: // CSI through its final byte
				if b >= 0x40 && b <= 0x7e {
					o.escape = 0
				}
				continue
			case 3: // OSC until BEL or ST
				if b == 0x07 {
					o.escape = 0
				} else if b == 0x1b {
					o.escape = 4
				}
				continue
			case 4: // possible ST terminator
				if b == '\\' {
					o.escape = 0
				} else {
					o.escape = 3
				}
				continue
			}
		}
		if b == 0x1b {
			o.escape = 1
			continue
		}
		if b == '\n' || b == '\r' {
			if !o.discard && o.line.Len() > 0 {
				lines = append(lines, o.line.String())
			}
			o.line.Reset()
			o.discard = false
			continue
		}
		if b == '\b' || b == 0x7f {
			if o.line.Len() > 0 {
				s := o.line.String()
				o.line.Reset()
				_, size := utf8.DecodeLastRuneInString(s)
				o.line.WriteString(s[:len(s)-size])
			}
			continue
		}
		if b < 0x20 && b != '\t' || b == 0x7f {
			continue
		}
		if o.discard {
			continue
		}
		if o.line.Len() >= maxObservedLine {
			o.line.Reset()
			o.discard = true
			continue
		}
		if b == '\t' {
			o.line.WriteByte(' ')
		} else {
			o.line.WriteByte(b)
		}
	}
	o.refreshExpiry()
	return lines
}

func (o *OutputObserver) refreshExpiry() {
	if o.timer != nil {
		o.timer.Stop()
		o.timer = nil
	}
	o.generation++
	if !o.on || o.paused || o.line.Len() == 0 {
		return
	}
	generation := o.generation
	o.timer = time.AfterFunc(observedLineTTL, func() { o.expirePending(generation) })
}

func (o *OutputObserver) expirePending(generation uint64) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if generation != o.generation {
		return
	}
	o.generation++
	o.line.Reset()
	o.discard = false
	o.escape = 0
	o.timer = nil
}

func (o *OutputObserver) deliverLines(lines []string) {
	if len(lines) == 0 {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if !o.on || o.paused || o.deliver == nil {
		return
	}
	for _, line := range lines {
		o.deliver(line)
	}
}

func (o *OutputObserver) pause(paused bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.paused = paused
	o.clearPendingLocked()
}

func (o *OutputObserver) clearPending() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.clearPendingLocked()
}

func (o *OutputObserver) clearPendingLocked() {
	if o.timer != nil {
		o.timer.Stop()
		o.timer = nil
	}
	o.generation++
	o.line.Reset()
	o.discard = false
	o.escape = 0
}

func (o *OutputObserver) stop() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.on = false
	o.deliver = nil
	o.clearPendingLocked()
}

// SetCLIAnalysis changes only the observer attached to the named live
// terminal. Supported actions are enable, pause, resume, clear and disable.
func (e *Engine) SetCLIAnalysis(id, action string, deliver func(string)) error {
	e.mu.Lock()
	var target *term
	for t := range e.live {
		if t.id == id {
			target = t
			break
		}
	}
	e.mu.Unlock()
	if target == nil {
		return errors.New("the terminal is not connected")
	}
	target.mu.Lock()
	defer target.mu.Unlock()
	switch action {
	case "enable":
		if target.observe != nil {
			return errors.New("CLI analysis is already enabled")
		}
		if deliver == nil {
			return errors.New("CLI analysis is unavailable")
		}
		target.observe = newOutputObserver(deliver)
	case "pause":
		if target.observe == nil {
			return errors.New("CLI analysis is off")
		}
		target.observe.pause(true)
	case "resume":
		if target.observe == nil {
			return errors.New("CLI analysis is off")
		}
		target.observe.pause(false)
	case "clear":
		if target.observe == nil {
			return errors.New("CLI analysis is off")
		}
		target.observe.clearPending()
	case "disable":
		if target.observe != nil {
			target.observe.stop()
			target.observe = nil
		}
	default:
		return errors.New("unknown CLI analysis action")
	}
	return nil
}

func (t *term) stopObserver() {
	t.mu.Lock()
	if t.observe != nil {
		t.observe.stop()
		t.observe = nil
	}
	t.mu.Unlock()
}

// DisableCLIAnalysis clears every transient observer, for example when the
// application locks while terminal connections remain open.
func (e *Engine) DisableCLIAnalysis() {
	e.mu.Lock()
	terms := make([]*term, 0, len(e.live))
	for t := range e.live {
		terms = append(terms, t)
	}
	e.mu.Unlock()
	for _, t := range terms {
		t.stopObserver()
	}
}
