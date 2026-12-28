package app

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/geekterm/geekterm/internal/update"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/updater"
)

const (
	updateFirst = 20 * time.Second // after the start, when the terminals have opened
	updateEvery = 24 * time.Hour
)

// UpdateState is what the window shows.
type UpdateState struct {
	// State is off (this copy cannot look for updates), idle, checking, latest,
	// available, fetching, ready or restarting.
	State   string `json:"state"`
	Version string `json:"version"` // the new one
	Notes   string `json:"notes"`
	Page    string `json:"page"`
	Percent int    `json:"percent"`
	Error   string `json:"error"`
	// Cannot tells why this copy cannot replace itself. The user can still
	// fetch the new version from the page.
	Cannot string `json:"cannot"`
	// Admin is when Windows will ask for an administrator before it is installed.
	Admin bool `json:"admin"`
}

// UpdateService finds, fetches and installs new versions of GeekTerm.
type UpdateService struct {
	c      *Core
	u      *updater.Updater
	source *update.Source
	place  func() error
	kind   string // of installer, when that does the update
	hand   func(update.Job) error
	quit   func()
	job    update.Job // that is ready
	// restart closes GeekTerm in the way that the user expects, and calls do.
	restart func(do func() error, failed func(error))
	emit    func(UpdateState)

	last   time.Time // when it looked by itself; only Run uses it
	failed string    // a version that did not take the place of this one

	mu     sync.Mutex
	busy   sync.WaitGroup // fetching
	now    UpdateState
	cancel context.CancelFunc
	ctx    context.Context
	stop   context.CancelFunc
}

const notReplaced = "the new version could not take the place of this one; fetch it from its page"

// NewUpdateService takes the updater of Wails, which replaces the program.
func NewUpdateService(c *Core, u *updater.Updater, restart func(do func() error, failed func(error))) *UpdateService {
	s := &UpdateService{c: c, u: u, place: update.Place, kind: update.Kind(), hand: update.Hand, restart: restart, now: UpdateState{State: "off"}, emit: func(x UpdateState) {
		if a := application.Get(); a != nil {
			a.Event.Emit("update", x)
		}
	}}
	s.quit = func() {
		if a := application.Get(); a != nil {
			a.Quit()
		}
	}
	s.ctx, s.stop = context.WithCancel(context.Background())
	if !update.Enabled() {
		return s
	}
	s.source = &update.Source{Progress: func(p int) { s.set(func(x *UpdateState) { x.Percent = p }) }}
	if err := u.Init(updater.Config{CurrentVersion: Version, Providers: []updater.Provider{s.source}, Window: updater.WindowNone}); err != nil {
		slog.Error("updates", "error", err)
		return s
	}
	s.now.State = "idle"
	return s
}

// load sees whether the last run asked for a version that is not here.
func (s *UpdateService) load() {
	// The last thing that the earlier program did was to ask for this version.
	if want, _ := s.c.DB.Setting(s.ctx, "update-wanted"); want != "" {
		_ = s.c.DB.SetSetting(s.ctx, "update-wanted", "")
		if update.Newer(want, Version) {
			s.mu.Lock()
			s.failed, s.now.Error = want, notReplaced
			s.mu.Unlock()
		}
	}
}

// Run looks for a new version once a day, if the user has chosen it. The data
// must be open.
func (s *UpdateService) Run() {
	if s.State().State == "off" {
		return
	}
	s.load()
	go func() {
		update.Sweep(updateEvery)
		update.Listed(Version)
		for wait := updateFirst; ; wait = time.Hour {
			select {
			case <-s.ctx.Done():
				return
			case <-time.After(wait):
			}
			s.daily(time.Now())
		}
	}()
}

func (s *UpdateService) daily(now time.Time) {
	how := s.c.prefs.Load().Updates
	if how != "tell" && how != "fetch" {
		return
	}
	if at := s.State().State; at != "idle" && at != "latest" && at != "available" {
		return // it is being fetched, or is ready
	}
	if s.last.IsZero() {
		text, _ := s.c.DB.Setting(s.ctx, "update-checked")
		s.last, _ = time.Parse(time.RFC3339, text)
	}
	if !s.last.After(now) && now.Sub(s.last) < updateEvery {
		return
	}
	s.last = now
	// Nobody asked, so a computer without the internet hears nothing of it.
	if s.check(true) != nil {
		s.last = now.Add(time.Hour - updateEvery)
		return
	}
	// Remembered only when there was nothing: a new version is told about again
	// at the next start.
	if s.State().State != "available" {
		_ = s.c.DB.SetSetting(s.ctx, "update-checked", now.UTC().Format(time.RFC3339))
		return
	}
	if how == "fetch" && s.State().Error == "" {
		_ = s.Fetch()
	}
}

func (s *UpdateService) State() UpdateState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.now
}

func (s *UpdateService) set(do func(*UpdateState)) {
	s.mu.Lock()
	do(&s.now)
	x := s.now
	s.mu.Unlock()
	s.emit(x)
}

// enter changes the state if it is one of those in from.
func (s *UpdateService) enter(to string, from ...string) bool {
	s.mu.Lock()
	ok := false
	for _, f := range from {
		ok = ok || s.now.State == f
	}
	if ok {
		s.now.State, s.now.Error, s.now.Percent = to, "", 0
	}
	x := s.now
	s.mu.Unlock()
	if ok {
		s.emit(x)
	}
	return ok
}

// Check looks for a new version now.
func (s *UpdateService) Check() error {
	if s.State().State == "off" {
		return errors.New("this copy of GeekTerm cannot look for updates")
	}
	return s.check(false)
}

func (s *UpdateService) check(quiet bool) error {
	before := s.State()
	if !s.enter("checking", "idle", "latest", "available") {
		return nil // it is being fetched, or is ready
	}
	r, err := s.u.Check(s.ctx)
	if err != nil {
		if e := s.source.Err(); e != nil {
			err = e
		}
		slog.Info("look for a new version", "error", err)
		s.set(func(x *UpdateState) {
			if *x = before; !quiet {
				x.Error = err.Error()
			}
		})
		return err
	}
	s.set(func(x *UpdateState) {
		if *x = (UpdateState{State: "latest"}); r != nil {
			*x = UpdateState{State: "available", Version: r.Version, Notes: r.Notes, Page: update.Base + "/tag/v" + r.Version, Admin: s.kind != ""}
			if err := s.place(); err != nil {
				x.Cannot = err.Error()
			} else if s.kind == "" && r.Artifact.Filename == "" || s.kind != "" && !s.source.Has(s.kind) {
				x.Cannot = "there is no new version for this kind of computer"
			}
			if r.Version == s.failed {
				x.Error = notReplaced
			}
		}
	})
	return nil
}

// Fetch gets the new version and makes it ready. It returns when that is done.
func (s *UpdateService) Fetch() error {
	if why := s.State().Cannot; why != "" {
		return errors.New(why)
	}
	ctx, cancel := context.WithCancel(s.ctx)
	defer cancel()
	if !s.enter("fetching", "available") {
		return nil
	}
	s.mu.Lock()
	s.cancel = cancel
	s.busy.Add(1)
	s.mu.Unlock()
	defer s.busy.Done()
	var err error
	if s.kind == "" {
		err = s.u.DownloadAndInstall(ctx)
	} else {
		var job update.Job
		job, err = s.source.Installer(ctx, s.kind)
		s.mu.Lock()
		s.job = job
		s.mu.Unlock()
	}
	s.set(func(x *UpdateState) {
		s.cancel = nil
		if x.State = "ready"; err != nil {
			if x.State = "available"; ctx.Err() == nil {
				x.Error = err.Error()
			}
		}
	})
	if ctx.Err() != nil {
		return nil
	}
	return err
}

// Cancel stops fetching.
func (s *UpdateService) Cancel() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		s.cancel()
	}
}

// Restart closes GeekTerm and opens the new version. The user is asked first
// if terminals are connected.
func (s *UpdateService) Restart() error {
	if s.c.Locked() {
		return errLocked
	}
	if s.State().State != "ready" {
		return errors.New("the new version is not ready")
	}
	s.restart(func() error {
		want := s.State().Version
		if !s.enter("restarting", "ready") {
			return nil // asked for in two windows
		}
		_ = s.c.DB.SetSetting(context.Background(), "update-wanted", want)
		if s.kind != "" {
			if err := s.hand(s.job); err != nil {
				return err
			}
			s.quit()
			return nil
		}
		if err := s.u.Restart(context.Background()); !errors.Is(err, updater.ErrRestartPending) {
			return err
		}
		return nil
	}, func(err error) {
		slog.Error("restart in the new version", "error", err)
		_ = s.c.DB.SetSetting(context.Background(), "update-wanted", "")
		s.set(func(x *UpdateState) { x.State, x.Error = "ready", err.Error() })
	})
	return nil
}

// Close ends what is going on. A new version that is ready, but not chosen, is
// removed from beside the program.
func (s *UpdateService) Close() {
	s.stop()
	done := make(chan struct{})
	go func() { s.busy.Wait(); close(done) }()
	select {
	case <-done: // it has removed what it fetched
	case <-time.After(3 * time.Second):
	}
	if s.State().State != "ready" {
		return // when it restarts, the files belong to the helper
	}
	if s.kind != "" {
		if err := s.job.Discard(); err != nil {
			slog.Warn("remove the new version", "error", err)
		}
		return
	}
	if dir := filepath.Dir(s.u.DownloadedPath()); strings.HasPrefix(filepath.Base(dir), "wails-update-") {
		if err := os.RemoveAll(dir); err != nil {
			slog.Warn("remove the new version", "error", err)
		}
	}
}
