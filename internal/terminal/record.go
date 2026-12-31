package terminal

import (
	"bytes"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/geekterm/geekterm/internal/sessions"
)

// recorder turns what the user does into a script. It reads the finished line
// from the screen and not the keys, so completion and corrections come out
// right, and what the equipment does not show, as a password, is never kept.
type recorder struct {
	t      *term
	screen        // guarded by term.mu, like the rest
	typing bool   // a line has been started
	before string // what stood there when it was
	keys   bool   // something can be read of it
	queue  []entered
	missed int // lines that were not the one that is waited for
	steps  []step
	names  map[string]bool // of the equipment, from its prompts
	full   bool
}

// entered is a line that was sent and whose echo has not been seen.
type entered struct {
	before string
	keys   bool
	at     time.Time
}

// step is one line that was entered, or a key.
type step struct {
	before string // the prompt or question
	text   string
	kind   byte // 0 a line, 's' a password, 'k' a key, '?' not seen
}

const maxSteps = 1000

// unknown stands for a line whose prompt was not there yet, as in a paste.
const unknown = "\x00"

// Record starts to follow what is typed in a terminal.
func (e *Engine) Record(id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	for t := range e.live {
		if t.id == "" || t.id != id {
			continue
		}
		t.mu.Lock()
		defer t.mu.Unlock()
		if t.rec != nil {
			return errors.New("this terminal is already being recorded")
		}
		if t.half {
			return errors.New("a line is half typed in the terminal; press Enter or Ctrl+U there first")
		}
		t.rec = &recorder{t: t, screen: screen{width: min(t.cols, 500), limit: maxTap}}
		t.rec.write(t.out.line)
		t.rec.know(strings.TrimSpace(t.out.text()))
		for old, r := range e.recs { // those nobody can ask for any more
			if _, ok := e.live[r.t]; !ok {
				delete(e.recs, old)
			}
		}
		if e.recs == nil {
			e.recs = map[string]*recorder{}
		}
		e.recs[id] = t.rec
		return nil
	}
	return errors.New("the terminal is not connected")
}

// Recording tells whether something is being recorded, or waits to be fetched.
func (e *Engine) Recording() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, r := range e.recs {
		if _, ok := e.live[r.t]; ok {
			return true
		}
	}
	return false
}

// StopRecording gives the script. The terminal may be closed by now.
func (e *Engine) StopRecording(id string) (string, error) {
	e.mu.Lock()
	r := e.recs[id]
	delete(e.recs, id)
	e.mu.Unlock()
	if r == nil {
		return "", errors.New("this terminal is not being recorded")
	}
	r.t.mu.Lock()
	defer r.t.mu.Unlock()
	r.t.rec = nil
	return r.script(), nil
}

func (r *recorder) add(s step) {
	if len(r.steps) >= maxSteps {
		r.full = true
		return
	}
	r.steps = append(r.steps, s)
}

// typed looks at what goes out, with the line as it is on the screen.
func (r *recorder) typed(b []byte, line string) {
	line = strings.TrimSpace(line)
	if !r.typing && pager.MatchString(line) && !strings.ContainsAny(string(b), "\r\n") {
		return // run() turns the pages itself
	}
	// What was sent a while ago and has not been seen will not come after the
	// prompt that stands there now.
	if !r.typing && isPrompt(line) {
		for len(r.queue) > 0 && time.Since(r.queue[0].at) > 2*time.Second {
			r.add(step{before: r.queue[0].before, kind: '?'})
			r.queue = r.queue[1:]
		}
	}
	if !r.typing && len(b) == 1 && b[0] > ' ' && b[0] < 127 && oneKey.MatchString(line) {
		r.add(step{before: line, text: string(b), kind: 'k'})
		return
	}
	// Only the first line of a paste is typed at what stands there now.
	fresh := true
	for _, c := range b {
		if !r.typing && c != 21 {
			r.typing, r.before = true, unknown
			if fresh && len(r.queue) == 0 && line != "" {
				r.before = line
				r.know(line)
			}
		}
		switch c {
		case '\r':
			at, keys := r.before, r.keys
			r.typing, r.keys, fresh = false, false, false
			switch {
			case at != unknown && pager.MatchString(at):
			case at != unknown && secretLine(at, sessions.AsksSecret):
				r.add(step{before: at, kind: 's'})
			default:
				r.queue = append(r.queue, entered{at, keys, time.Now()})
			}
		case 3, 4, 26: // Ctrl+C, Ctrl+D, Ctrl+Z
			r.typing, r.keys, r.queue = false, false, nil
			r.add(step{before: r.before, text: string(rune(c)), kind: 'k'})
		default:
			r.keys = r.keys || c > ' ' && c != 127
		}
	}
}

// oneKey finds questions that may be answered without Enter.
var oneKey = regexp.MustCompile(`(?i)(\[confirm\]|\(y/n\)|\[y/n\])$`)

var anyPrompt = regexp.MustCompile(`^(\[[^\]]{1,80}\] ?[\w/ -]*>|[<\[]?[~*]?[\w.@()/:~*-]+(>[\w.()/:"-]+)*( \([\w.-]+\))? ?[#>$%\]])`)

// stem is the name in a prompt, which stays when the mode changes.
func stem(s string) string {
	s = strings.TrimLeft(s, "<[~*")
	if len(s) > 2 && s[1] == ':' && s[0] >= 'A' && s[0] <= 'D' { // the active card
		s = s[2:]
	}
	if i := strings.IndexAny(s, "(:#>$%] "); i >= 0 {
		s = s[:i]
	}
	return s
}

func (r *recorder) know(prompt string) {
	if s := stem(prompt); s != "" && isPrompt(prompt) {
		if r.names == nil {
			r.names = map[string]bool{}
		}
		r.names[s] = true
	}
}

// raises finds commands that ask for a password. What follows one in a paste
// may be that password, shown because the question had not come yet.
var raises = regexp.MustCompile(`^(en|ena\w*|su|sudo|login|passwd|system-view|super|ssh|telnet)\b`)

// see follows the output, and picks out the lines that were entered.
func (r *recorder) see(b []byte) {
	r.write(b)
	from := 0
	for len(r.queue) > 0 {
		n := bytes.IndexByte(r.done[from:], '\n')
		if n < 0 {
			break
		}
		line := strings.TrimSpace(string(r.done[from : from+n]))
		from += n + 1
		at, keys := r.queue[0].before, r.queue[0].keys
		hidden := false
		if at == unknown {
			// Only a prompt with a name that has been seen counts: a password may
			// look like one.
			at = strings.TrimSpace(anyPrompt.FindString(line))
			if at == "" || !isPrompt(at) || !r.names[stem(at)] {
				r.miss()
				continue
			}
			hidden = len(r.steps) > 0 && raises.MatchString(r.steps[len(r.steps)-1].text)
		} else if !strings.HasPrefix(line, at) {
			r.miss()
			continue
		}
		r.queue, r.missed = r.queue[1:], 0
		s := step{before: at, text: strings.TrimSpace(line[len(at):])}
		if hidden || (s.text == "" && keys) {
			s.text, s.kind = "", '?' // the equipment did not repeat it
		}
		r.add(s)
	}
	r.done = append(r.done[:0], r.done[from:]...)
	if len(r.queue) == 0 {
		r.done, r.missed = nil, 0
	}
}

// miss gives a line up when it has not been shown after a while.
func (r *recorder) miss() {
	r.missed++
	most := 10
	if r.queue[0].before == unknown {
		most = 1000 // the output of the line before comes first
	}
	if r.missed >= most {
		r.add(step{before: r.queue[0].before, kind: '?'})
		r.queue, r.missed = r.queue[1:], 0
	}
}

var choice = regexp.MustCompile(`(?i)\[?\(?\b(y|yes)\b[^a-z]{0,3}\b(n|no)\b|confirm\]`)

// isPrompt tells a prompt for commands from a question.
func isPrompt(s string) bool {
	return promptEnd(s) && !strings.Contains(s, "?") && !choice.MatchString(s) && (s[len(s)-1] != ']' || s[0] == '[' || strings.HasPrefix(s, "HRP_"))
}

var shows = regexp.MustCompile(`^(show|display|get|sh) `)

func (r *recorder) script() string {
	for range r.queue {
		r.add(step{kind: '?'})
	}
	steps := append(r.steps, step{before: strings.TrimSpace(string(r.line))})
	var b strings.Builder
	line := func(s string) { b.WriteString(s + "\n") }
	question := func(q string) {
		line("if wait(" + strconv.Quote(q) + ") == None:\n    fail(" + strconv.Quote("no question: "+q) + ")")
	}
	does := false
	asked := false // the last line does not wait for the answer itself
	for i, s := range steps[:len(steps)-1] {
		next := steps[i+1].before
		switch {
		case s.kind == 's':
			line("send_password()")
			asked = true
		case s.kind == '?':
			line("# Something was typed here that could not be read.")
			asked = true
		case s.kind == 'k':
			if oneKey.MatchString(s.before) {
				question(s.before)
			}
			line("send(" + strconv.Quote(s.text) + ")")
			asked = true
		case isPrompt(s.before) && s.text == "":
		case isPrompt(s.before) && (next == unknown || isPrompt(next)):
			if shows.MatchString(s.text) {
				line("print(run(" + strconv.Quote(s.text) + "))")
			} else {
				line("do(" + strconv.Quote(s.text) + ")")
				does = true
			}
			asked = false
		default:
			if isPrompt(s.before) {
				if asked {
					line("wait(" + strconv.Quote(s.before) + ")")
				}
			} else if s.before != "" {
				question(s.before)
			}
			line("send(" + strconv.Quote(s.text+"\n") + ")")
			asked = true
		}
	}
	if r.full {
		line("# The recording was full, so the rest is not here.")
	}
	if does {
		return doer + b.String()
	}
	return b.String()
}

// doer stops a script when a command is refused. The next one could otherwise
// land in the wrong place, as "shutdown" on the interface before.
const doer = `def do(command):
    answer = run(command)
    if find("(?i)^\\s*(%+ ?(invalid|incomplete|ambiguous|unrecognized|unknown|bad|error|command)|error:|minor:|invalid|syntax error|bad command|unknown command|command fail|command parse error|.{0,20}unrecognized command)", answer):
        fail("refused: " + command)
    return answer

`
