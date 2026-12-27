package app

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"

	"github.com/geekterm/geekterm/internal/sessions"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// Workspace remembers the tabs and panes of each window for the next start:
// which sessions, never what was typed or shown in them. The core only stores
// the layouts; the interface makes and checks them.
type Workspace struct {
	c *Core

	mu      sync.Mutex
	waiting []json.RawMessage // from the last run, for windows still to come
	windows []window          // in the order they were opened

	opening sync.Mutex
	began   bool            // the sessions for the start have been read
	start   []sessions.Item // those that wait for the window that has them
}

type window struct {
	id     uint
	layout json.RawMessage
	closed bool // the last window, kept until another one takes over
}

const (
	maxLayout  = 256 << 10
	maxWindows = 20
)

func NewWorkspace(ctx context.Context, c *Core) *Workspace {
	w := &Workspace{c: c}
	p, err := NewSystemService(c).Preferences(ctx)
	if err != nil || p.Restore == "off" {
		return w
	}
	if v, err := c.DB.Setting(ctx, "workspace"); err == nil && v != "" {
		_ = json.Unmarshal([]byte(v), &w.waiting) // a damaged one starts empty
	}
	w.waiting = w.waiting[:min(len(w.waiting), maxWindows)]
	return w
}

// Windows is how many windows the last run had, at least one.
func (w *Workspace) Windows() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return max(1, len(w.waiting))
}

func (w *Workspace) off(ctx context.Context) bool {
	p, err := NewSystemService(w.c).Preferences(ctx)
	return err != nil || p.Restore == "off"
}

func (w *Workspace) take(ctx context.Context, id uint) json.RawMessage {
	if w.off(ctx) {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, x := range w.windows { // the page was loaded again
		if x.id == id {
			return x.layout
		}
	}
	if len(w.waiting) == 0 {
		return nil
	}
	l := w.waiting[0]
	w.waiting = w.waiting[1:]
	w.windows = append(w.windows, window{id: id, layout: l})
	return l
}

func (w *Workspace) save(ctx context.Context, id uint, layout json.RawMessage) error {
	if len(layout) > maxLayout || !json.Valid(layout) {
		return errors.New("the layout is not valid")
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	i := slices.IndexFunc(w.windows, func(x window) bool { return x.id == id })
	if i < 0 {
		w.windows = slices.DeleteFunc(w.windows, func(x window) bool { return x.closed })
		w.windows = append(w.windows, window{id: id})
		i = len(w.windows) - 1
	}
	w.windows[i].layout = layout
	return w.store(ctx)
}

// Closed forgets a window that was closed. The last one that was open is kept,
// since closing it is how many people quit.
func (w *Workspace) Closed(ctx context.Context, id uint, last bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if last {
		for i := range w.windows {
			w.windows[i].closed = w.windows[i].closed || w.windows[i].id == id
		}
		return
	}
	w.windows = slices.DeleteFunc(w.windows, func(x window) bool { return x.id == id })
	_ = w.store(ctx)
}

func (w *Workspace) store(ctx context.Context) error {
	if w.off(ctx) {
		return w.c.DB.SetSetting(ctx, "workspace", "")
	}
	all := []json.RawMessage{}
	for _, x := range w.windows {
		all = append(all, x.layout)
	}
	b, err := json.Marshal(append(all, w.waiting...))
	if err != nil {
		return err
	}
	return w.c.DB.SetSetting(ctx, "workspace", string(b))
}

// WorkspaceService gives each window its own layout.
type WorkspaceService struct{ w *Workspace }

func NewWorkspaceService(w *Workspace) *WorkspaceService { return &WorkspaceService{w} }

func caller(ctx context.Context) (uint, error) {
	w, ok := ctx.Value(application.WindowKey).(application.Window)
	if !ok {
		return 0, errors.New("no window")
	}
	return w.ID(), nil
}

// Beginning is what a window begins with.
type Beginning struct {
	Layout   string          `json:"layout"`   // JSON, or "" for an empty window
	Sessions []sessions.Item `json:"sessions"` // to connect, in the layout or beside it
	Error    string          `json:"error"`    // of the sessions; the layout is whole
}

// Take returns what the window begins with.
func (s *WorkspaceService) Take(ctx context.Context) (Beginning, error) {
	id, err := caller(ctx)
	if err != nil {
		return Beginning{}, err
	}
	return s.w.open(ctx, id), nil
}

// open hands out each session for the start once: to the window that has it
// among its tabs already, and otherwise to the first one that asks.
func (w *Workspace) open(ctx context.Context, id uint) Beginning {
	w.opening.Lock()
	defer w.opening.Unlock()
	o := Beginning{Sessions: []sessions.Item{}}
	first := !w.began
	if first {
		w.began = true
		var err error
		if w.start, err = startup(ctx, w.c); err != nil {
			o.Error = err.Error()
		}
	}
	layout := w.take(ctx, id)
	o.Layout = string(layout)
	w.mu.Lock()
	later := slices.Clone(w.waiting)
	w.mu.Unlock()
	left := []sessions.Item{}
	for _, i := range w.start {
		if holds(layout, i.ID) || first && !slices.ContainsFunc(later, func(l json.RawMessage) bool { return holds(l, i.ID) }) {
			o.Sessions = append(o.Sessions, i)
		} else {
			left = append(left, i)
		}
	}
	w.start = left
	return o
}

// holds reports whether a layout has a terminal for the session.
func holds(layout json.RawMessage, id string) bool {
	var l struct {
		Panes map[string]struct {
			Spec struct {
				SessionID string `json:"sessionId"`
			} `json:"spec"`
		} `json:"panes"`
	}
	_ = json.Unmarshal(layout, &l) // a damaged one has none
	for _, p := range l.Panes {
		if p.Spec.SessionID == id {
			return true
		}
	}
	return false
}

func (s *WorkspaceService) Save(ctx context.Context, layout string) error {
	id, err := caller(ctx)
	if err != nil {
		return err
	}
	return s.w.save(ctx, id, json.RawMessage(layout))
}
