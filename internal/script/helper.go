package script

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"strings"
	"sync"
	"time"

	"github.com/geekterm/geekterm/internal/process"
	"github.com/geekterm/geekterm/internal/terminal"
)

// A script runs in a process of its own: GeekTerm once more, with an argument.
// If it uses too much memory, or something goes wrong in there, only that
// process ends, and not the terminals. It has no terminal, no database and no
// secrets, and asks for all that it does over its input and output.

const (
	helperArg = "--script-helper"
	// helperVersion is for a program that was replaced while it runs.
	helperVersion = helperArg + "=1"
	exitMemory    = 3
	// maxCall is the longest thing that the process may ask for. The largest is
	// a file to save, in base64. GeekTerm itself must not run out of memory.
	maxCall = maxSaved/3*4 + 1<<20
	// maxText is the longest text to send, or that says what went wrong.
	maxText = 1 << 20
)

var errMemory = errors.New("the script used too much memory")

// order is the first thing that the process is told.
type order struct {
	Name   string `json:"name"`
	Host   string `json:"host"`
	Source string `json:"source"`
}

// call is what the process asks for. "print" and "end" have no answer.
type call struct {
	Do   string        `json:"do"`
	Text string        `json:"text,omitempty"`
	Body []byte        `json:"body,omitempty"`
	Want []string      `json:"want,omitempty"`
	Wait time.Duration `json:"wait,omitempty"`
	Bad  bool          `json:"bad,omitempty"`
}

type answer struct {
	Text  string `json:"text,omitempty"`
	Which int    `json:"which,omitempty"`
	Error string `json:"error,omitempty"`
	Late  bool   `json:"late,omitempty"`
}

// ---- in GeekTerm ----

// outside runs a script in a new process, and does in the terminal what it
// asks for.
func outside(term terminalAPI, o order, print func(string), save func(name, text string) (string, error)) error {
	ctx := term.Context()
	bin, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(bin, helperVersion)
	cmd.Env = []string{} // it needs none, and some of them may be private
	for _, k := range []string{"SystemRoot", "TZ"} {
		if v, ok := os.LookupEnv(k); ok {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}
	cmd.WaitDelay = 2 * time.Second
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	// The guard in the process should be the first to act. One value of a script
	// can be up to 1 GiB, on top of what the guard lets through.
	kill, err := process.Start(cmd, 4*maxMemory)
	if err != nil {
		return err
	}
	var once sync.Once
	end := func() { once.Do(kill) }
	stop := context.AfterFunc(ctx, end)
	err = serve(term, o, json.NewEncoder(in), out, print, save)
	stop()
	if errors.Is(err, errGone) {
		_ = in.Close()
		// It has closed its output, so it is about to end by itself. The way it
		// did is only known when it is not killed first.
		late := time.AfterFunc(2*time.Second, end)
		_ = cmd.Wait()
		late.Stop()
		if runtime.GOOS == "windows" {
			end() // closes the job; elsewhere the number may belong to another by now
		}
		if cmd.ProcessState.ExitCode() == exitMemory {
			err = errMemory
		}
	} else {
		end()
		_ = cmd.Wait()
	}
	if cause := context.Cause(ctx); err != nil && cause != nil {
		return cause
	}
	return err
}

var errGone = errors.New("the script ended without a reason")

func serve(term terminalAPI, o order, to *json.Encoder, out io.Reader, print func(string), save func(name, text string) (string, error)) error {
	if to.Encode(o) != nil {
		return errGone
	}
	in := &io.LimitedReader{R: out}
	from := json.NewDecoder(in)
	for {
		var c call
		in.N = maxCall
		if from.Decode(&c) != nil {
			return errGone
		}
		// What was asked for before it was stopped is not done any more.
		if err := context.Cause(term.Context()); err != nil {
			return err
		}
		var a answer
		var err error
		switch c.Do {
		case "end":
			if c.Bad {
				return errors.New(c.Text)
			}
			return nil
		case "print":
			print(c.Text)
			continue
		case "send":
			err = term.Send(c.Text)
		case "password":
			err = term.SendPassword(c.Wait)
		case "run":
			a.Text, err = term.Run(c.Text, c.Wait)
		case "wait":
			var want []*regexp.Regexp
			for _, s := range c.Want {
				x, bad := regexp.Compile(s)
				if bad != nil {
					return bad
				}
				want = append(want, x)
			}
			a.Text, a.Which, err = term.Wait(want, c.Wait)
		case "save":
			a.Text, err = save(c.Text, string(c.Body))
		default:
			return errGone
		}
		if err != nil {
			a.Error, a.Late = err.Error(), errors.Is(err, terminal.ErrLate)
		}
		if to.Encode(a) != nil {
			return errGone
		}
	}
}

// ---- in the process of the script ----

// Helper runs a script for another GeekTerm, if that is what this one was
// started for. It must come before anything else in main.
func Helper(args []string) bool {
	if len(args) != 1 || !strings.HasPrefix(args[0], helperArg) {
		return false
	}
	if args[0] == helperVersion {
		help(os.Stdin, os.Stdout)
	}
	return true
}

func help(in io.Reader, out io.Writer) {
	debug.SetMemoryLimit(maxMemory / 2)
	go guard()
	r := &remote{to: json.NewEncoder(out), answers: make(chan answer)}
	from := json.NewDecoder(in)
	var o order
	if from.Decode(&o) != nil {
		return
	}
	go func() {
		for {
			var a answer
			if from.Decode(&a) != nil {
				os.Exit(1) // GeekTerm is gone, and nobody would stop the script
			}
			r.answers <- a
		}
	}()
	j := &job{term: r, name: o.Name, host: o.Host, now: time.Now,
		print: func(s string) { r.tell(call{Do: "print", Text: s}) },
		save: func(name, text string) (string, error) {
			a, err := r.ask(call{Do: "save", Text: name, Body: []byte(text)})
			return a.Text, err
		}}
	c := call{Do: "end"}
	if err := j.exec(o.Source); err != nil {
		c.Text, c.Bad = err.Error(), true
		if len(c.Text) > maxText {
			c.Text = strings.ToValidUTF8(c.Text[:maxText], "")
		}
	}
	// guard may not have had its turn on a busy computer, and what was too much
	// may be gone again. The runtime keeps the addresses, so that still shows. It
	// can keep more than was used at one time, hence the margin.
	if used, mapped := memory(); used > maxMemory || mapped > maxMemory/2*3 {
		os.Exit(exitMemory)
	}
	r.tell(c)
}

// guard ends the process when it uses too much. The runtime cannot refuse an
// allocation, but a large one takes longer to fill than this takes to look.
func guard() {
	runtime.LockOSThread()
	for range time.Tick(5 * time.Millisecond) {
		look()
	}
}

func look() {
	if used, _ := memory(); used > maxMemory {
		os.Exit(exitMemory)
	}
}

// memory tells what is in use now, and what the runtime has ever asked for.
func memory() (used, mapped uint64) {
	s := []metrics.Sample{{Name: "/memory/classes/total:bytes"}, {Name: "/memory/classes/heap/released:bytes"}}
	metrics.Read(s)
	mapped = s[0].Value.Uint64()
	return mapped - s[1].Value.Uint64(), mapped
}

// remote is the terminal as the process of the script sees it.
type remote struct {
	mu      sync.Mutex
	to      *json.Encoder
	answers chan answer
}

func (r *remote) tell(c call) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.to.Encode(c) != nil {
		os.Exit(1)
	}
}

// ask is only used by the script itself, which does one thing at a time.
func (r *remote) ask(c call) (answer, error) {
	if len(c.Text) > maxText {
		return answer{}, errors.New("the text is too long")
	}
	r.tell(c)
	a := <-r.answers
	switch {
	case a.Late:
		return a, terminal.ErrLate
	case a.Error != "":
		return a, errors.New(a.Error)
	}
	return a, nil
}

// Context never ends: a script is stopped by ending its process.
func (r *remote) Context() context.Context { return context.Background() }

func (r *remote) Send(text string) error {
	_, err := r.ask(call{Do: "send", Text: text})
	return err
}

func (r *remote) SendPassword(wait time.Duration) error {
	_, err := r.ask(call{Do: "password", Wait: wait})
	return err
}

func (r *remote) Wait(want []*regexp.Regexp, limit time.Duration) (string, int, error) {
	c := call{Do: "wait", Wait: limit}
	for _, x := range want {
		c.Want = append(c.Want, x.String())
	}
	a, err := r.ask(c)
	return a.Text, a.Which, err
}

func (r *remote) Run(cmd string, limit time.Duration) (string, error) {
	a, err := r.ask(call{Do: "run", Text: cmd, Wait: limit})
	return a.Text, err
}
