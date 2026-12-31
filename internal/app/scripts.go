package app

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"slices"
	"strings"

	"github.com/geekterm/geekterm/internal/script"
	"github.com/geekterm/geekterm/internal/sessions"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// Script is one the user has written.
type Script struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Source string `json:"source"`
}

const maxScripts = 200

func (x *Script) check() error {
	x.Name = strings.TrimSpace(x.Name)
	if err := plainText(x.Name, 64, false); err != nil {
		return err
	}
	x.Source = strings.ReplaceAll(x.Source, "\r\n", "\n")
	return script.Check(x.Source)
}

// ScriptService keeps the user's scripts and runs them. The interface can only
// run one that is saved, by its name here.
type ScriptService struct{ c *Core }

func NewScriptService(c *Core) *ScriptService { return &ScriptService{c: c} }

func (s *ScriptService) List(ctx context.Context) ([]Script, error) {
	return setting[Script](ctx, s.c, "scripts")
}

// Save checks a script and keeps it. Source that differs from before means
// that it was changed in another window, and then nothing is saved.
func (s *ScriptService) Save(ctx context.Context, x Script, before string) (*Script, error) {
	if err := x.check(); err != nil {
		return nil, err
	}
	s.c.desk.Lock()
	defer s.c.desk.Unlock()
	list, err := repair[Script](ctx, s.c, "scripts")
	if err != nil {
		return nil, err
	}
	if slices.ContainsFunc(list, func(y Script) bool { return y.ID != x.ID && strings.EqualFold(y.Name, x.Name) }) {
		return nil, errors.New("there is already a script with that name")
	}
	was := ""
	if x.ID == "" {
		if len(list) >= maxScripts {
			return nil, errors.New("too many scripts")
		}
		x.ID = rand.Text()
		list = append(list, x)
	} else {
		i := slices.IndexFunc(list, func(y Script) bool { return y.ID == x.ID })
		if i < 0 || list[i].Source != before {
			return nil, errors.New("the script was changed in another window; close it and open it again")
		}
		was, list[i] = list[i].Name, x
	}
	if err := s.put(ctx, list); err != nil || was == "" || was == x.Name {
		return &x, err
	}
	return &x, s.renamed(ctx, was, x.Name)
}

// renamed lets the keys that run a script follow it to its new name. The
// caller holds desk. A list that cannot be read is left as it is.
func (s *ScriptService) renamed(ctx context.Context, was, name string) error {
	keys, err := setting[Key](ctx, s.c, "keys")
	if err != nil {
		return nil
	}
	found := false
	for i := range keys {
		if keys[i].Menu == sessions.KeyScript && keys[i].Text == was {
			keys[i].Text, found = name, true
		}
	}
	if !found {
		return nil
	}
	return (&SystemService{c: s.c}).put(ctx, "keys", keys)
}

func (s *ScriptService) Delete(ctx context.Context, id string) error {
	s.c.desk.Lock()
	defer s.c.desk.Unlock()
	list, err := repair[Script](ctx, s.c, "scripts")
	if err != nil {
		return err
	}
	return s.put(ctx, slices.DeleteFunc(list, func(y Script) bool { return y.ID == id }))
}

func (s *ScriptService) put(ctx context.Context, list []Script) error {
	return (&SystemService{c: s.c}).put(ctx, "scripts", list)
}

// Start runs a script in each of the terminals. Those where it could not start
// are returned with the reason.
func (s *ScriptService) Start(ctx context.Context, id string, terms []string) (map[string]string, error) {
	if s.c.Locked() {
		return nil, errLocked
	}
	if err := s.c.on("scripts"); err != nil {
		return nil, err
	}
	list, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(list, func(y Script) bool { return y.ID == id })
	if i < 0 {
		return nil, errors.New("the script is gone")
	}
	failed := map[string]string{}
	for _, t := range terms {
		run, err := s.c.Scripts.Start(t, list[i].Name, list[i].Source)
		if err == nil {
			if err = s.c.on("scripts"); err != nil { // turned off meanwhile
				s.c.Scripts.Stop(run)
			}
		}
		if err != nil {
			failed[t] = err.Error()
		}
	}
	return failed, nil
}

// Record starts to write down what the user does in a terminal, as a script.
func (s *ScriptService) Record(term string) error {
	if err := s.c.on("scripts"); err != nil {
		return err
	}
	err := s.c.Engine.Record(term)
	if err == nil {
		if err = s.c.on("scripts"); err != nil { // turned off meanwhile
			_, _ = s.c.Engine.StopRecording(term)
		}
	}
	return err
}

// StopRecording gives the script, which is not saved yet.
func (s *ScriptService) StopRecording(term string) (string, error) {
	return s.c.Engine.StopRecording(term)
}

// ShowFiles opens the folder with what the scripts saved, in the system's own
// program for files.
func (s *ScriptService) ShowFiles() error {
	if s.c.Locked() {
		return errLocked
	}
	if err := s.c.on("scripts"); err != nil {
		return err
	}
	dir := s.c.Scripts.Dir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return application.Get().Env.OpenFileManager(dir, false)
}

func (s *ScriptService) Stop(runs []string) {
	if len(runs) > 0 {
		s.c.Scripts.Stop(runs...)
	}
}
