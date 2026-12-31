package app

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"

	"github.com/geekterm/geekterm/internal/sessions"
	"github.com/geekterm/geekterm/internal/terminal"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// Workspace remembers the tabs and panes of each window for the next start:
// which sessions, never what was typed or shown in them. The core only stores
// the layouts; the interface makes and checks them.
type Workspace struct {
	c *Core
	// Windows of the program, which only the desktop part knows.
	Desk Desk

	mu      sync.Mutex
	waiting []json.RawMessage // from the last run, for windows still to come
	windows []window          // in the order they were opened

	opening sync.Mutex
	began   bool            // the sessions for the start have been read
	start   []sessions.Item // those that wait for the window that has them
	making  sync.Mutex      // held while a window is made, until its parcel is there
	parcels map[uint]string // terminals that a new window was opened for
	names   map[uint]string // windows that have loaded, and what they show
}

// Desk moves and names windows.
type Desk interface {
	// New opens a window with its title at a place, or beside another one.
	New(from uint, at *Spot) uint
	// Give tells a window about terminals that are on their way to it.
	Give(to uint, parcel string) error
	// Under finds the window at a place in another one, or 0, and where that is
	// on the screen. The size is that of the page in it.
	Under(from uint, x, y, width, height float64) (uint, Spot)
	Rename(id uint, name string)
}

// Spot is a place on the screen.
type Spot struct {
	X int `json:"x"`
	Y int `json:"y"`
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
	w.Load(ctx)
	return w
}

// EmptyWorkspace is for a core that is not loaded yet; Load must follow.
func EmptyWorkspace(c *Core) *Workspace { return &Workspace{c: c} }

// Load reads what the last run had.
func (w *Workspace) Load(ctx context.Context) {
	c := w.c
	p, err := NewSystemService(c).Preferences(ctx)
	if err != nil || p.Restore == "off" {
		return
	}
	if v, err := c.DB.Setting(ctx, "workspace"); err == nil && v != "" {
		_ = json.Unmarshal([]byte(v), &w.waiting) // a damaged one starts empty
	}
	w.waiting = w.waiting[:min(len(w.waiting), maxWindows)]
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
	w.opening.Lock()
	delete(w.names, id)
	delete(w.parcels, id)
	w.opening.Unlock()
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
	Parcel   string          `json:"parcel"`   // terminals that come from another window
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
	w.making.Lock()
	defer w.making.Unlock()
	w.opening.Lock()
	defer w.opening.Unlock()
	o := Beginning{Sessions: []sessions.Item{}}
	if p := w.parcels[id]; p != "" {
		delete(w.parcels, id)
		o.Parcel = p
		return o
	}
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

// Place is a window that terminals can be moved to.
type Place struct {
	ID   uint   `json:"id"`
	Name string `json:"name"`
}

var errNoWindow = errors.New("the window is not there any more")

// Name tells what the window shows, for its title and for the other windows.
func (s *WorkspaceService) Name(ctx context.Context, name string) error {
	id, err := caller(ctx)
	if err != nil {
		return err
	}
	s.w.name(id, name)
	return nil
}

func (w *Workspace) name(id uint, name string) {
	r := []rune(strings.TrimSpace(strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return ' '
		}
		return r
	}, terminal.Printable(name))))
	name = string(r[:min(len(r), 100)])
	w.opening.Lock()
	if w.names == nil {
		w.names = map[uint]string{}
	}
	w.names[id] = name
	w.opening.Unlock()
	w.Desk.Rename(id, name)
}

// Others lists the other windows, in the order they were opened.
func (s *WorkspaceService) Others(ctx context.Context) ([]Place, error) {
	id, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	return s.w.others(id), nil
}

func (w *Workspace) others(id uint) []Place {
	w.opening.Lock()
	defer w.opening.Unlock()
	out := []Place{}
	for x, n := range w.names {
		if x != id {
			out = append(out, Place{x, n})
		}
	}
	slices.SortFunc(out, func(a, b Place) int { return int(a.ID) - int(b.ID) })
	return out
}

// Under is what lies under a place that is outside the window that asks.
type Under struct {
	Window uint `json:"window"` // or 0
	Spot   Spot `json:"spot"`
}

func (s *WorkspaceService) Under(ctx context.Context, x, y, width, height float64) (Under, error) {
	id, err := caller(ctx)
	if err != nil {
		return Under{}, err
	}
	to, at := s.w.Desk.Under(id, x, y, width, height)
	if !slices.ContainsFunc(s.w.others(id), func(p Place) bool { return p.ID == to }) {
		to = 0 // one that has not loaded cannot take anything
	}
	return Under{to, at}, nil
}

// Give passes terminals on, to a window or to a new one when to is 0. The
// parcel has the tickets and places of the terminals and is not read here.
func (s *WorkspaceService) Give(ctx context.Context, to uint, at *Spot, parcel string) error {
	id, err := caller(ctx)
	if err != nil {
		return err
	}
	return s.w.give(id, to, at, parcel)
}

// Open opens an empty window.
func (s *WorkspaceService) Open(ctx context.Context) error {
	id, err := caller(ctx)
	if err != nil {
		return err
	}
	return s.w.fresh(id)
}

func (w *Workspace) fresh(from uint) error {
	if w.c.Locked() {
		return errLocked
	}
	w.making.Lock()
	defer w.making.Unlock()
	w.Desk.New(from, nil)
	return nil
}

func (w *Workspace) give(from, to uint, at *Spot, parcel string) error {
	if len(parcel) > maxLayout || !json.Valid([]byte(parcel)) {
		return errors.New("the layout is not valid")
	}
	if w.c.Locked() {
		return errors.New("GeekTerm is locked")
	}
	if to != 0 {
		if !slices.ContainsFunc(w.others(from), func(p Place) bool { return p.ID == to }) {
			return errNoWindow
		}
		return w.Desk.Give(to, parcel)
	}
	// Making it needs the main thread, which may be closing another window and
	// want opening for that.
	w.making.Lock()
	defer w.making.Unlock()
	id := w.Desk.New(from, at)
	w.opening.Lock()
	defer w.opening.Unlock()
	if w.parcels == nil {
		w.parcels = map[uint]string{}
	}
	w.parcels[id] = parcel
	return nil
}
