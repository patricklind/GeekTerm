package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/geekterm/geekterm/internal/sessions"
	"github.com/geekterm/geekterm/internal/terminal"
	"github.com/google/uuid"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// Configurations are read at fixed times while GeekTerm runs and is not
// locked. Nobody is there then, so nothing is answered for the user: a server
// that is not known, or a password that is not saved, makes that one fail.

const (
	schedulesKey = "schedules"
	runsKey      = "schedule-runs"

	lookEach   = 15 * time.Second
	afterSleep = time.Minute
	onTime     = 10 * time.Minute // later than this it was missed
	oneDevice  = 10 * time.Minute // the longest that one may take
	atOnce     = 4                // connections at a time
	mostInPlan = 1000             // sessions
)

// Schedule is when to read which configurations.
type Schedule struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	On       bool     `json:"on"`
	At       string   `json:"at"`       // 24 hours, local time
	Days     []int    `json:"days"`     // 0 is Sunday
	Late     bool     `json:"late"`     // as soon as possible if the time was missed
	Whole    bool     `json:"whole"`    // everything in Folder, and the folders in it
	Folder   string   `json:"folder"`   // "" is all sessions
	Sessions []string `json:"sessions"` // when not Whole
	Since    int64    `json:"since"`    // times before this do not count
	Tries    int      `json:"tries"`    // how often to try again what did not answer
	Wait     int      `json:"wait"`     // minutes before each of them
}

// ScheduleResult is how it went with one session.
type ScheduleResult struct {
	Session string `json:"session"`
	Name    string `json:"name"`
	State   string `json:"state"` // first, changed, same, failed
	Error   string `json:"error"`
	Away    bool   `json:"away"` // it did not answer, which may be different later
}

// ScheduleRun is the last time a schedule was due.
type ScheduleRun struct {
	Due     int64            `json:"due"` // the time in the schedule, or 0 when the user started it
	Slot    int64            `json:"slot"`
	Started int64            `json:"started"`
	Ended   int64            `json:"ended"` // 0 when GeekTerm was closed before the end
	Missed  bool             `json:"missed"`
	Error   string           `json:"error"` // for all of it
	Results []ScheduleResult `json:"results"`
}

// ScheduleState is what the interface shows.
type ScheduleState struct {
	Schedule
	Names   map[string]string `json:"names"` // of its sessions
	Next    int64             `json:"next"`
	Running bool              `json:"running"`
	Done    int               `json:"done"`
	Total   int               `json:"total"`
	Again   int64             `json:"again"` // it waits until then to try some once more
	Last    *ScheduleRun      `json:"last"`
}

type progress struct {
	cancel      context.CancelCauseFunc
	done, total int
	again       int64
	partly      bool // it tries some once more, or waits to: another run may take over
}

type schedules struct {
	mu     sync.Mutex
	runs   map[string]*progress
	shut   bool
	ctx    context.Context
	cancel context.CancelFunc
	all    sync.WaitGroup
	slots  chan struct{} // one for each connection
	minute time.Duration // shorter in tests
}

func (p *schedules) start(c *Core) {
	p.ctx, p.cancel = context.WithCancel(context.Background())
	p.runs, p.slots = map[string]*progress{}, make(chan struct{}, atOnce)
	p.minute = time.Minute
	p.all.Go(func() {
		tick := time.NewTicker(lookEach)
		defer tick.Stop()
		var asleep napper
		for {
			select {
			case <-tick.C:
				if now := wall(); !asleep.just(now) {
					c.lookAtSchedules(now)
				}
			case <-p.ctx.Done():
				return
			}
		}
	})
}

// napper tells when the computer has just been awake again. The network needs
// some time to come back, and a schedule is only tried once.
type napper struct{ seen, until time.Time }

func (n *napper) just(now time.Time) bool {
	if !n.seen.IsZero() && now.Sub(n.seen) > 4*lookEach {
		n.until = now.Add(afterSleep)
	}
	n.seen = now
	// A clock that was set back must not make it wait for long.
	return now.Before(n.until) && n.until.Sub(now) <= afterSleep
}

// halt ends what is running, and says why.
func (p *schedules) halt(why error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, r := range p.runs {
		r.cancel(why)
	}
}

func (p *schedules) close() {
	p.mu.Lock()
	p.shut = true
	p.mu.Unlock()
	p.cancel()
	end := make(chan struct{})
	go func() { p.all.Wait(); close(end) }()
	select {
	case <-end:
	case <-time.After(3 * time.Second):
	}
}

var clock = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)

func (x *Schedule) check() error {
	x.Name = strings.TrimSpace(x.Name)
	if err := plainText(x.Name, 64, false); err != nil {
		return err
	}
	if !clock.MatchString(x.At) {
		return errors.New("the time must be written as 02:30")
	}
	slices.Sort(x.Days)
	x.Days = slices.Compact(x.Days)
	if len(x.Days) == 0 {
		return errors.New("choose at least one day")
	}
	if x.Days[0] < 0 || x.Days[len(x.Days)-1] > 6 {
		return errors.New("the day is not valid")
	}
	if x.Tries < 0 || x.Tries > 5 || x.Tries > 0 && (x.Wait < 1 || x.Wait > 120) {
		return errors.New("it can try again up to 5 times, with 1 to 120 minutes between")
	}
	if x.Tries == 0 {
		x.Wait = 0
	}
	if x.Whole {
		x.Sessions = []string{}
		return nil
	}
	x.Folder = ""
	if len(x.Sessions) == 0 {
		return errors.New("choose at least one session")
	}
	if len(x.Sessions) > mostInPlan {
		return fmt.Errorf("there can be at most %d sessions in a schedule", mostInPlan)
	}
	return nil
}

// on returns the time of the schedule on the day that is some days from now.
func (x *Schedule) on(now time.Time, days int) (time.Time, bool) {
	at, err := time.Parse("15:04", x.At)
	if err != nil {
		return time.Time{}, false
	}
	day := time.Date(now.Year(), now.Month(), now.Day()+days, 12, 0, 0, 0, time.UTC) // of the calendar
	t := time.Date(day.Year(), day.Month(), day.Day(), at.Hour(), at.Minute(), 0, 0, now.Location())
	if t.Day() != day.Day() { // summer time removes midnight: the first moment of the day
		if _, end := t.ZoneBounds(); !end.IsZero() {
			t = end.In(now.Location())
		}
	}
	return t, t.Day() == day.Day() && slices.Contains(x.Days, int(day.Weekday()))
}

// latest is the last time it should have run, and next the one after now.
func (x *Schedule) latest(now time.Time) (time.Time, bool) {
	for d := 0; d >= -7; d-- {
		if t, ok := x.on(now, d); ok && !t.After(now) {
			return t, t.Unix() >= x.Since
		}
	}
	return time.Time{}, false
}

func (x *Schedule) next(now time.Time) int64 {
	for d := 0; x.On && d <= 7; d++ {
		if t, ok := x.on(now, d); ok && t.After(now) {
			return t.Unix()
		}
	}
	return 0
}

// lookAtSchedules starts those that are due.
func (c *Core) lookAtSchedules(now time.Time) {
	c.idle() // it may be time to lock, such as after a sleep
	if c.Locked() {
		return // the password managers are closed too
	}
	if c.on("schedules") != nil {
		return
	}
	ctx := c.plans.ctx
	list, err := setting[Schedule](ctx, c, schedulesKey)
	if err != nil {
		return
	}
	for _, x := range list {
		slot, ok := x.latest(now)
		if !x.On || !ok {
			continue
		}
		last, err := c.lastRun(ctx, x.ID)
		if err != nil {
			return
		}
		// A slot in the future comes from a clock that was wrong.
		if last != nil && last.Slot >= slot.Unix() && last.Slot <= now.Unix() {
			continue
		}
		missed := !x.Late && now.Sub(slot) > onTime
		c.plans.mu.Lock()
		r := c.plans.runs[x.ID]
		busy, over := r != nil, r != nil && r.partly && !missed
		if over { // only for some: the new time takes over, at the next look
			r.cancel(errStoppedRun)
		}
		c.plans.mu.Unlock()
		if over {
			continue
		}
		if busy { // one that has just read them all will do, and nothing takes the place of a missed one
			c.desk.Lock()
			_ = c.changeRuns(ctx, func(all map[string]ScheduleRun) {
				if r, ok := all[x.ID]; ok {
					r.Slot = slot.Unix()
					all[x.ID] = r
				}
			})
			c.desk.Unlock()
			continue
		}
		if missed {
			_ = c.keepRun(ctx, x.ID, ScheduleRun{Due: slot.Unix(), Slot: slot.Unix(), Missed: true, Results: []ScheduleResult{}})
			changed(schedulesKey)
			continue
		}
		_ = c.runSchedule(x, slot.Unix(), now)
	}
}

func (c *Core) readRuns(ctx context.Context) (map[string]ScheduleRun, error) {
	out := map[string]ScheduleRun{}
	v, err := c.DB.Setting(ctx, runsKey)
	if err != nil || v == "" {
		return out, err
	}
	if json.Unmarshal([]byte(v), &out) != nil || out == nil {
		out = map[string]ScheduleRun{} // it is only a memory of how it went
	}
	return out, nil
}

func (c *Core) lastRun(ctx context.Context, id string) (*ScheduleRun, error) {
	all, err := c.readRuns(ctx)
	if r, ok := all[id]; ok {
		return &r, err
	}
	return nil, err
}

func (c *Core) keepRun(ctx context.Context, id string, r ScheduleRun) error {
	c.desk.Lock()
	defer c.desk.Unlock()
	return c.changeRuns(ctx, func(all map[string]ScheduleRun) {
		if was := all[id]; r.Slot == 0 || was.Started == r.Started && was.Slot > r.Slot { // started by the user: the next time still counts
			r.Slot = all[id].Slot
		}
		all[id] = r
	})
}

// changeRuns needs the lock of the lists.
func (c *Core) changeRuns(ctx context.Context, change func(map[string]ScheduleRun)) error {
	all, err := c.readRuns(ctx)
	if err != nil {
		return err
	}
	change(all)
	list, err := setting[Schedule](ctx, c, schedulesKey)
	if err != nil {
		return err
	}
	for id := range all { // one can be deleted while it runs
		if !slices.ContainsFunc(list, func(x Schedule) bool { return x.ID == id }) {
			delete(all, id)
		}
	}
	b, err := json.Marshal(all)
	if err != nil {
		return err
	}
	return c.DB.SetSetting(ctx, runsKey, string(b))
}

// members finds the sessions of a schedule. One that is deleted is left out.
func (c *Core) members(ctx context.Context, x *Schedule) ([]sessions.Item, error) {
	network := func(p string) bool { return p != sessions.ProtocolLocal && p != sessions.ProtocolSerial }
	out := []sessions.Item{}
	if x.Whole {
		var list []sessions.Item
		if x.Folder == "" {
			all, err := c.Sessions.All(ctx)
			if err != nil {
				return nil, err
			}
			for _, s := range all {
				list = append(list, sessions.Item{ID: s.ID, Name: s.Name, Host: s.Host, Protocol: s.Protocol})
			}
		} else {
			folders, err := c.Sessions.Folders(ctx)
			if err != nil {
				return nil, err
			}
			if !slices.ContainsFunc(folders, func(f sessions.Folder) bool { return f.ID == x.Folder }) {
				return nil, errors.New("the folder of the schedule no longer exists")
			}
			if list, err = c.Sessions.Below(ctx, x.Folder, mostInPlan+1); err != nil {
				return nil, err
			}
		}
		for _, i := range list {
			if network(i.Protocol) {
				out = append(out, i)
			}
		}
	} else {
		for _, id := range x.Sessions {
			s, err := c.Sessions.Get(ctx, id)
			if errors.Is(err, sessions.ErrNotFound) {
				continue
			}
			if err != nil {
				return nil, err
			}
			out = append(out, sessions.Item{ID: s.ID, Name: s.Name, Host: s.Host, Protocol: s.Protocol})
		}
	}
	switch {
	case len(out) == 0:
		return nil, errors.New("there are no sessions in the schedule any more")
	case len(out) > mostInPlan:
		return nil, fmt.Errorf("there can be at most %d sessions in a schedule", mostInPlan)
	}
	return out, nil
}

// runSchedule starts one and returns. slot is 0 when the user asked for it.
func (c *Core) runSchedule(x Schedule, slot int64, now time.Time) error {
	p := &c.plans
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.shut {
		return errors.New("GeekTerm is closing")
	}
	if err := c.on("schedules"); err != nil { // halt waits for the same lock
		return err
	}
	if p.runs[x.ID] != nil {
		return errors.New("the schedule is already running")
	}
	ctx, cancel := context.WithCancelCause(p.ctx)
	run := ScheduleRun{Due: slot, Slot: slot, Started: now.Unix(), Results: []ScheduleResult{}}
	// Before anything is done, so that a crash does not make it start over.
	if err := c.keepRun(ctx, x.ID, run); err != nil {
		cancel(nil)
		return err
	}
	at := &progress{cancel: cancel}
	p.runs[x.ID] = at
	p.all.Go(func() {
		defer cancel(nil)
		list, err := c.members(ctx, &x)
		if err != nil {
			run.Error = err.Error()
		}
		p.mu.Lock()
		at.total = len(list)
		p.mu.Unlock()
		changed(schedulesKey)
		run.Results = make([]ScheduleResult, len(list))
		pass := func(which []int, keep func(i int, r ScheduleResult)) {
			var each sync.WaitGroup
			for _, i := range which {
				each.Go(func() {
					keep(i, c.takeAlone(ctx, list[i]))
					p.mu.Lock()
					at.done++
					p.mu.Unlock()
					changed(schedulesKey)
				})
			}
			each.Wait()
		}
		all := make([]int, len(list))
		for i := range all {
			all[i] = i
		}
		pass(all, func(i int, r ScheduleResult) { run.Results[i] = r })
		for range x.Tries {
			var left []int
			for i, r := range run.Results {
				if r.Away {
					left = append(left, i)
				}
			}
			if len(left) == 0 || ctx.Err() != nil {
				break
			}
			// What is known now is kept, whatever happens while it waits.
			run.Ended = wall().Unix()
			_ = c.keepRun(ctx, x.ID, run)
			wait := time.Duration(x.Wait) * p.minute
			p.mu.Lock()
			at.partly, at.again, at.done, at.total = true, wall().Add(wait).Unix(), 0, len(left)
			p.mu.Unlock()
			changed(schedulesKey)
			ok := pause(ctx, wait)
			p.mu.Lock()
			at.again = 0
			p.mu.Unlock()
			if !ok {
				break
			}
			changed(schedulesKey)
			pass(left, func(i int, r ScheduleResult) {
				if ctx.Err() == nil || r.State != "failed" { // stopped: the first answer is the better one
					run.Results[i] = r
				}
			})
		}
		p.mu.Lock()
		closing := p.shut
		p.mu.Unlock()
		if !closing { // then it was not finished
			run.Ended = wall().Unix()
		}
		_ = c.keepRun(context.WithoutCancel(ctx), x.ID, run)
		p.mu.Lock()
		delete(p.runs, x.ID)
		p.mu.Unlock()
		changed(schedulesKey)
		if !closing && !c.Locked() {
			c.tellRun(x, run)
		}
	})
	return nil
}

// pause waits by the clock on the wall, which also runs while the computer
// sleeps. It reports whether to go on.
func pause(ctx context.Context, wait time.Duration) bool {
	began, until := time.Now(), wall().Add(wait)
	tick := time.NewTicker(min(lookEach, max(wait/4, time.Millisecond)))
	defer tick.Stop()
	var asleep napper
	for {
		select {
		case <-ctx.Done():
			return false
		case <-tick.C:
			// The second is for a clock that was set back.
			if now := wall(); !asleep.just(now) && (!now.Before(until) || time.Since(began) >= wait) {
				return ctx.Err() == nil
			}
		}
	}
}

// ScheduleEnd is told to the windows when a schedule has run.
type ScheduleEnd struct {
	Name    string `json:"name"`
	Changed int    `json:"changed"`
	Failed  int    `json:"failed"`
	Same    int    `json:"same"`
	Error   string `json:"error"`
}

func (c *Core) tellRun(x Schedule, run ScheduleRun) {
	e := ScheduleEnd{Name: x.Name, Error: run.Error}
	for _, r := range run.Results {
		switch r.State {
		case "failed":
			e.Failed++
		case "same":
			e.Same++
		default:
			e.Changed++
		}
	}
	if a := application.Get(); a != nil {
		a.Event.Emit("schedule", e)
	}
}

// takeAlone reads one configuration over a connection of its own.
func (c *Core) takeAlone(ctx context.Context, s sessions.Item) (out ScheduleResult) {
	out = ScheduleResult{Session: s.ID, Name: s.Name}
	err := func() (err error) {
		defer func() {
			if r := recover(); r != nil { // it must not take the terminals down
				err = fmt.Errorf("the configuration could not be read: %v", r)
			}
		}()
		if s.Protocol == sessions.ProtocolLocal || s.Protocol == sessions.ProtocolSerial {
			return errors.New("only equipment that is reached over the network can be read by the clock")
		}
		select {
		case c.plans.slots <- struct{}{}:
		case <-ctx.Done():
			return errStoppedRun
		}
		defer func() { <-c.plans.slots }()
		if c.Locked() { // no login is fetched then
			return errLockedRun
		}
		one, cancel := context.WithTimeoutCause(ctx, oneDevice, errors.New("it took too long"))
		defer cancel()
		_ = c.DB.Audit(ctx, "config.scheduled", s.Name+" "+s.Host)
		return c.Engine.Unattended(one, s.ID, func(tap *terminal.Tap) error {
			return NewConfigService(c).take(tap, func(state string) { out.State = state })
		})
	}()
	if ctx.Err() != nil && err != nil {
		if err = errStoppedRun; errors.Is(context.Cause(ctx), errLockedRun) {
			err = errLockedRun
		}
	}
	if err != nil {
		out.State, out.Error, out.Away = "failed", terminal.Printable(err.Error()), terminal.Away(err)
	}
	return out
}

var (
	errStoppedRun = errors.New("stopped")
	errLockedRun  = errors.New("GeekTerm was locked before it was done")
)

// ---- for the interface ----

func (s *ConfigService) Schedules(ctx context.Context) ([]ScheduleState, error) {
	list, err := setting[Schedule](ctx, s.c, schedulesKey)
	if err != nil {
		return nil, err
	}
	// First how far they are: a result is saved before that changes.
	s.c.plans.mu.Lock()
	far := map[string]progress{}
	for id, p := range s.c.plans.runs {
		far[id] = *p
	}
	s.c.plans.mu.Unlock()
	runs, err := s.c.readRuns(ctx)
	if err != nil {
		return nil, err
	}
	out, now := []ScheduleState{}, wall()
	for _, x := range list {
		st := ScheduleState{Schedule: x, Names: map[string]string{}, Next: x.next(now)}
		for _, id := range x.Sessions {
			if v, err := s.c.Sessions.Get(ctx, id); err == nil {
				st.Names[id] = v.Name
			}
		}
		if r, ok := runs[x.ID]; ok {
			st.Last = &r
		}
		if p, ok := far[x.ID]; ok {
			st.Running, st.Done, st.Total, st.Again = true, p.done, p.total, p.again
		}
		out = append(out, st)
	}
	return out, nil
}

// SaveSchedule saves x. before is what the user began with, so that a change
// in another window is not lost.
func (s *ConfigService) SaveSchedule(ctx context.Context, x, before Schedule) (err error) {
	if err := x.check(); err != nil {
		return err
	}
	c := s.c
	defer func() { // after the lists are unlocked: a run that starts takes them in the other order
		c.plans.mu.Lock()
		defer c.plans.mu.Unlock()
		if p := c.plans.runs[x.ID]; err == nil && p != nil && p.partly {
			p.cancel(errStoppedRun) // no new attempts at what it was before
		}
	}()
	c.desk.Lock()
	defer c.desk.Unlock()
	list, err := repair[Schedule](ctx, c, schedulesKey)
	if err != nil {
		return err
	}
	x.Since = wall().Unix() // never at once, because of a time that has passed
	i := slices.IndexFunc(list, func(y Schedule) bool { return y.ID == x.ID })
	switch {
	case x.ID == "" && len(list) >= 100:
		return errors.New("too many schedules")
	case x.ID == "":
		x.ID = uuid.NewString()
		list = append(list, x)
	case i < 0:
		return errors.New("the schedule was deleted in another window")
	case !alike(list[i], before):
		return errors.New("the schedule was changed in another window; close it and open it again")
	default:
		list[i] = x
	}
	_ = c.DB.Audit(ctx, "schedule.saved", x.Name)
	return NewSystemService(c).put(ctx, schedulesKey, list)
}

func (s *ConfigService) DeleteSchedule(ctx context.Context, id string) error {
	s.StopSchedule(id)
	s.c.desk.Lock()
	defer s.c.desk.Unlock()
	list, err := repair[Schedule](ctx, s.c, schedulesKey)
	if err != nil {
		return err
	}
	if err := s.c.changeRuns(ctx, func(all map[string]ScheduleRun) { delete(all, id) }); err != nil {
		return err
	}
	return NewSystemService(s.c).put(ctx, schedulesKey, slices.DeleteFunc(list, func(x Schedule) bool { return x.ID == id }))
}

// RunSchedule starts one now.
func (s *ConfigService) RunSchedule(ctx context.Context, id string) error {
	if s.c.Locked() {
		return errors.New("GeekTerm is locked")
	}
	list, err := setting[Schedule](ctx, s.c, schedulesKey)
	if err != nil {
		return err
	}
	for _, x := range list {
		if x.ID == id {
			return s.c.runSchedule(x, 0, wall())
		}
	}
	return errors.New("the schedule was deleted in another window")
}

func (s *ConfigService) StopSchedule(id string) {
	s.c.plans.mu.Lock()
	defer s.c.plans.mu.Unlock()
	if p := s.c.plans.runs[id]; p != nil {
		p.cancel(errStoppedRun)
	}
}

// alike compares what is saved with what a window has.
func alike[T any](a, b T) bool {
	x, err := json.Marshal(a)
	y, err2 := json.Marshal(b)
	return err == nil && err2 == nil && bytes.Equal(x, y)
}
