// Package script runs the user's scripts in connected terminals. They are
// written in Starlark, a dialect of Python without access to files, programs,
// the network or the clock except through the functions here.
package script

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	syntaxre "regexp/syntax"
	"strings"
	"time"

	"github.com/geekterm/geekterm/internal/terminal"
	"go.starlark.net/starlark"
	"go.starlark.net/starlarkstruct"
	"go.starlark.net/syntax"
)

const (
	// MaxSource is the largest script.
	MaxSource = 64 << 10
	maxOutput = 1 << 20
	maxSaved  = 16 << 20
	maxFiles  = 1000
	// find bounds the number of matches and capture values it can create from
	// terminal output in one call.
	maxFindMatches = 10_000
	maxFindValues  = 100_000
	// maxSteps stops a loop that never waits for anything. A turn of
	// a loop or a call is ten steps.
	maxSteps = 10_000_000
	maxWait  = 24 * time.Hour
	// maxWant is how large what wait() looks for may be, in steps of a
	// regular expression. A letter is one step.
	maxWant = 100_000
	// maxMemory is what the process of a script may use; see helper.go.
	maxMemory = 512 << 20
)

var options = &syntax.FileOptions{Set: true, While: true, TopLevelControl: true, GlobalReassign: true}

// terminalAPI is what a script does with a terminal; *terminal.Tap has it.
type terminalAPI interface {
	Context() context.Context
	Send(text string) error
	SendPassword(wait time.Duration) error
	Wait(want []*regexp.Regexp, limit time.Duration) (string, int, error)
	Run(cmd string, limit time.Duration) (string, error)
}

type job struct {
	term       terminalAPI
	name, host string
	print      func(string)
	save       func(name, text string) (string, error)
	now        func() time.Time
	printed    int
	saved      int
	files      int
}

func (j *job) names() starlark.StringDict {
	f := func(name string, fn func(*starlark.Thread, *starlark.Builtin, starlark.Tuple, []starlark.Tuple) (starlark.Value, error)) *starlark.Builtin {
		return starlark.NewBuiltin(name, fn)
	}
	d := starlark.StringDict{
		"send": f("send", j.send), "send_password": f("send_password", j.password), "wait": f("wait", j.wait), "run": f("run", j.run),
		"sleep": f("sleep", j.sleep), "find": f("find", find), "save": f("save", j.write), "now": f("now", j.clock),
		"session": starlarkstruct.FromStringDict(starlark.String("session"), starlark.StringDict{"name": starlark.String(j.name), "host": starlark.String(j.host)}),
	}
	d.Freeze()
	return d
}

// Check reports the first mistake that can be found without running.
func Check(src string) error {
	if len(src) > MaxSource {
		return errors.New("the script is too long")
	}
	_, _, err := starlark.SourceProgramOptions(options, "script", src, (&job{}).names().Has)
	return clean(err)
}

// clean gives an error with its line, and without Go's own words.
func clean(err error) error {
	var ev *starlark.EvalError
	if errors.As(err, &ev) {
		for i := len(ev.CallStack) - 1; i >= 0; i-- {
			if p := ev.CallStack[i].Pos; p.Line > 0 && p.Filename() == "script" {
				return fmt.Errorf("line %d: %w", p.Line, ev.Unwrap())
			}
		}
		return ev.Unwrap()
	}
	if err != nil {
		if m := position.FindStringSubmatch(err.Error()); m != nil {
			return fmt.Errorf("line %s: %s", m[1], m[2])
		}
	}
	return err
}

var position = regexp.MustCompile(`(?s)^script:(\d+):\d+: (.*)$`)

func (j *job) exec(src string) error {
	ctx := j.term.Context()
	th := &starlark.Thread{Name: "script", Print: func(_ *starlark.Thread, s string) { j.print(s) }}
	th.SetMaxExecutionSteps(maxSteps)
	stop := context.AfterFunc(ctx, func() { th.Cancel("stopped") })
	defer stop()
	j.print = j.limited(th, j.print)
	_, err := starlark.ExecFileOptions(options, th, "script", src, j.names())
	// Why it was stopped says more than where.
	if cause := context.Cause(ctx); err != nil && cause != nil {
		return cause
	}
	return clean(err)
}

func (j *job) limited(th *starlark.Thread, next func(string)) func(string) {
	return func(s string) {
		if j.printed += len(s) + 1; j.printed > maxOutput {
			th.Cancel("the script printed too much")
			return
		}
		next(terminal.Printable(s))
	}
}

func seconds(v starlark.Value, def time.Duration) (time.Duration, error) {
	if v == nil || v == starlark.None {
		return def, nil
	}
	s, ok := starlark.AsFloat(v)
	if !ok || !(s >= 0 && s <= maxWait.Seconds()) {
		return 0, errors.New("the number of seconds is not valid")
	}
	return time.Duration(s * float64(time.Second)), nil
}

func (j *job) send(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
	var text string
	if err := starlark.UnpackArgs(b.Name(), args, kw, "text", &text); err != nil {
		return nil, err
	}
	return starlark.None, j.term.Send(text)
}

func (j *job) password(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
	var limit starlark.Value
	if err := starlark.UnpackArgs(b.Name(), args, kw, "timeout?", &limit); err != nil {
		return nil, err
	}
	d, err := seconds(limit, 30*time.Second)
	if err != nil {
		return nil, err
	}
	if err = j.term.SendPassword(d); errors.Is(err, terminal.ErrLate) {
		err = errors.New("no question for a password came")
	}
	return starlark.None, err
}

// wait returns the text up to and with what was waited for, or None when it
// did not come in time.
func (j *job) wait(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
	var what, limit starlark.Value
	var re bool
	if err := starlark.UnpackArgs(b.Name(), args, kw, "text", &what, "timeout?", &limit, "regex?", &re); err != nil {
		return nil, err
	}
	d, err := seconds(limit, 30*time.Second)
	if err != nil {
		return nil, err
	}
	var list []*regexp.Regexp
	size := 0
	add := func(v starlark.Value) error {
		s, ok := starlark.AsString(v)
		if !ok || s == "" {
			return errors.New("wait() needs a text or a list of texts")
		}
		if !re {
			s = regexp.QuoteMeta(s)
		}
		// GeekTerm makes them once more, and a short one can become large.
		tree, err := syntaxre.Parse(s, syntaxre.Perl)
		if err != nil {
			return err
		}
		prog, err := syntaxre.Compile(tree.Simplify())
		if err != nil {
			return err
		}
		if size += len(prog.Inst); size > maxWant {
			return errors.New("wait() was given too much to look for")
		}
		x, err := regexp.Compile(s)
		list = append(list, x)
		return err
	}
	if it, ok := what.(starlark.Iterable); ok {
		for v := range starlark.Elements(it) {
			if err := add(v); err != nil {
				return nil, err
			}
		}
	} else if err := add(what); err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, errors.New("wait() needs a text or a list of texts")
	}
	text, _, err := j.term.Wait(list, d)
	if errors.Is(err, terminal.ErrLate) {
		return starlark.None, nil
	}
	return starlark.String(text), err
}

func (j *job) run(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
	var cmd string
	var limit starlark.Value
	if err := starlark.UnpackArgs(b.Name(), args, kw, "command", &cmd, "timeout?", &limit); err != nil {
		return nil, err
	}
	d, err := seconds(limit, 60*time.Second)
	if err != nil {
		return nil, err
	}
	out, err := j.term.Run(cmd, d)
	return starlark.String(out), err
}

func (j *job) sleep(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
	var v starlark.Value
	if err := starlark.UnpackArgs(b.Name(), args, kw, "seconds", &v); err != nil {
		return nil, err
	}
	d, err := seconds(v, 0)
	if err != nil {
		return nil, err
	}
	ctx := j.term.Context()
	h := time.NewTimer(d)
	defer h.Stop()
	select {
	case <-h.C:
		return starlark.None, nil
	case <-ctx.Done():
		return nil, context.Cause(ctx)
	}
}

// find returns bounded matches: their groups as tuples, or their text without groups.
func find(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
	var pattern, text string
	if err := starlark.UnpackArgs(b.Name(), args, kw, "pattern", &pattern, "text", &text); err != nil {
		return nil, err
	}
	re, err := regexp.Compile("(?m)" + pattern)
	if err != nil {
		return nil, err
	}
	limit := min(maxFindMatches, maxFindValues/(re.NumSubexp()+1))
	matches := re.FindAllStringSubmatch(text, limit+1)
	if len(matches) > limit {
		return nil, errors.New("find() found too many matches")
	}
	var out []starlark.Value
	for _, m := range matches {
		if len(m) == 1 {
			out = append(out, starlark.String(m[0]))
			continue
		}
		t := make(starlark.Tuple, len(m)-1)
		for i, s := range m[1:] {
			t[i] = starlark.String(s)
		}
		out = append(out, t)
	}
	return starlark.NewList(out), nil
}

func (j *job) write(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
	var name, text string
	if err := starlark.UnpackArgs(b.Name(), args, kw, "name", &name, "text", &text); err != nil {
		return nil, err
	}
	if strings.TrimSpace(name) == "" {
		return nil, errors.New("the file needs a name")
	}
	if err := context.Cause(j.term.Context()); err != nil {
		return nil, err
	}
	j.files++
	if j.saved += len(text); j.saved > maxSaved || j.files > maxFiles {
		return nil, errors.New("the script saved too much")
	}
	path, err := j.save(name, text)
	if err != nil {
		return nil, err
	}
	j.print("Saved " + path)
	return starlark.String(path), nil
}

func (j *job) clock(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
	if err := starlark.UnpackArgs(b.Name(), args, kw); err != nil {
		return nil, err
	}
	return starlark.String(j.now().Format("2006-01-02_150405")), nil
}
