package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/geekterm/geekterm/internal/configs"
	"github.com/geekterm/geekterm/internal/script"
	"github.com/geekterm/geekterm/internal/terminal"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// ChangePlan is what will be sent to one terminal, or why nothing can be.
type ChangePlan struct {
	Term   string        `json:"term"`
	Prompt string        `json:"prompt"` // where the lines will go
	Error  string        `json:"error"`
	Plan   *configs.Plan `json:"plan"`
}

// ChangeTo is a terminal, and the equipment that the user was shown. A terminal
// may have gone on to another device since, or be there already.
type ChangeTo struct {
	Term   string `json:"term"`
	Kind   string `json:"kind"`
	Prompt string `json:"prompt"`
}

// Change tells how a change goes. The text of it is never in the audit log.
type Change struct {
	Run    string           `json:"run"`
	Term   string           `json:"term"`
	Name   string           `json:"name"`
	State  string           `json:"state"` // running, done, failed, stopped
	Step   string           `json:"step"`  // waiting, before, sending, keeping, after
	Error  string           `json:"error"`
	Total  int              `json:"total"`
	Lines  int              `json:"lines"`  // that the equipment took
	Undone bool             `json:"undone"` // nothing of it is in effect
	Said   []string         `json:"said"`   // answers that are not a refusal
	Before *configs.Version `json:"before"`
	After  *configs.Version `json:"after"`
	Same   bool             `json:"same"` // no difference was seen afterwards
}

const maxSaid = 50

// kindOf is what the equipment in a terminal is known to be.
func (s *ConfigService) kindOf(ctx context.Context, tap *terminal.Tap) (string, error) {
	v, err := deviceOf(tap)
	if err != nil || tap.Kind != "" {
		return tap.Kind, err
	}
	return s.c.Configs.Kind(ctx, v.Device), nil
}

// PlanChange works out what a text will send to each terminal. Nothing is sent.
func (s *ConfigService) PlanChange(ctx context.Context, terms []string, text string) []ChangePlan {
	out, seen := []ChangePlan{}, map[string]bool{}
	for _, id := range terms {
		p := ChangePlan{Term: id}
		var err error
		if tap, e := s.c.Engine.Attach(ctx, id); e != nil {
			err = e
		} else {
			var kind string
			if kind, err = s.kindOf(ctx, tap); err == nil {
				err = tap.AtPrompt()
			}
			if p.Prompt = steady(tap.Line()); err == nil {
				p.Plan, err = configs.Prepare(kind, p.Prompt, text)
			}
			if err == nil && configs.Inside(kind, p.Prompt) {
				err = configs.ErrInside
			}
			// The same equipment may be open in two terminals.
			if key := strings.ToLower(fmt.Sprint(tap.Host, " ", tap.Port, " ", p.Prompt)); err == nil && tap.Host != "" {
				if seen[key] {
					err = errors.New("this equipment is also in another terminal, and is only sent to once")
				}
				seen[key] = true
			}
			tap.Close()
		}
		if err != nil {
			p.Error, p.Plan = err.Error(), nil
		}
		out = append(out, p)
	}
	return out
}

// steady leaves out the marks that some prompts get when something has changed.
func steady(prompt string) string {
	return strings.Map(func(r rune) rune {
		if r == '*' || r == '^' {
			return -1
		}
		return r
	}, prompt)
}

// SendChange sends a text that the user has seen the plan for. The equipment is
// read before and after, so that the difference can be shown. The event
// "change" tells how it goes. With more than one terminal they are taken one at
// a time, and the rest are left alone when one does not go well, so that a
// mistake does not reach all of them. Risky lines are only sent when the user has
// agreed to them. Those where it could not start are returned with the reason.
func (s *ConfigService) SendChange(ctx context.Context, to []ChangeTo, text string, keep, risky bool) map[string]string {
	failed := map[string]string{}
	var before chan bool
	for _, x := range to {
		after := make(chan bool, 1)
		if err := s.send(x, text, keep, risky, before, after); err != nil {
			failed[x.Term] = err.Error()
			continue
		}
		before = after
	}
	return failed
}

func (s *ConfigService) send(to ChangeTo, text string, keep, risky bool, prior <-chan bool, next chan<- bool) error {
	if err := s.c.on("configs"); err != nil {
		return err
	}
	plan, err := configs.Prepare(to.Kind, to.Prompt, text)
	if err != nil {
		return err
	}
	if len(plan.Risks) > 0 && !risky {
		return errors.New("some lines need your permission first")
	}
	var mu sync.Mutex
	c := Change{Term: to.Term, State: "running", Step: "before", Total: len(plan.Lines), Said: []string{}}
	if prior != nil {
		c.Step = "waiting"
	}
	emit := func(set func()) {
		mu.Lock()
		defer mu.Unlock()
		set()
		now := c
		now.Said = slices.Clone(c.Said)
		if s.told != nil {
			s.told(now)
		} else if a := application.Get(); a != nil {
			a.Event.Emit("change", now)
		}
	}
	_, err = s.c.Scripts.Do(to.Term, "configuration", "config.send", func(e script.Event) {
		emit(func() { c.Run, c.State, c.Error = e.Run, e.State, e.Error })
		if e.State != "running" {
			next <- e.State == "done"
		}
	}, func(tap *terminal.Tap, _ func(string)) error {
		if err := s.c.on("configs"); err != nil { // turned off meanwhile
			return err
		}
		mu.Lock()
		c.Name = tap.Name
		mu.Unlock()
		if prior != nil {
			select {
			case ok := <-prior:
				if !ok {
					return errors.New("nothing was sent here, since it did not go well on the one before")
				}
			case <-tap.Context().Done():
				return context.Cause(tap.Context())
			}
			emit(func() { c.Step = "before" })
		}
		kind, err := s.kindOf(tap.Context(), tap)
		if err != nil {
			return err
		}
		if err := tap.AtPrompt(); err != nil {
			return err
		}
		other := errors.New("this is not the equipment that you were shown; nothing was sent")
		if steady(tap.Line()) != to.Prompt {
			return other
		}
		before, _, err := s.read(tap)
		if err != nil {
			return err
		}
		if kind != to.Kind || before.Kind != to.Kind || steady(tap.Prompt()) != to.Prompt {
			return other
		}
		emit(func() { c.Before, c.Step = &before, "sending" })
		done, err := configs.Send(tap, plan, func(line int, answer string) {
			if answer == "" && line%10 != 0 {
				mu.Lock()
				c.Lines = line
				mu.Unlock()
				return
			}
			emit(func() {
				c.Lines = line
				if answer != "" && len(c.Said) < maxSaid {
					c.Said = append(c.Said, strings.TrimSpace(plan.Lines[line-1])+"\n"+terminal.Printable(answer))
				}
			})
		})
		emit(func() { c.Lines, c.Undone = done.Lines, done.Undone })
		if done.Asks || context.Cause(tap.Context()) != nil {
			return err
		}
		if err == nil && keep && plan.Save != "" {
			emit(func() { c.Step = "keeping" })
			err = configs.Keep(tap, plan)
		}
		// Also after a refusal: some of it may be in effect.
		emit(func() { c.Step = "after" })
		after, _, e := s.read(tap)
		if e != nil {
			return errors.Join(err, errors.New("the configuration could not be read afterwards: "+e.Error()))
		}
		emit(func() { c.After, c.Same = &after, after.ID == before.ID })
		return err
	})
	return err
}
