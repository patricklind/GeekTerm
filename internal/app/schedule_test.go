package app

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/sessions"
	"github.com/zalando/go-keyring"
)

func writeFile(path string, b []byte) error { return os.WriteFile(path, b, 0o600) }

func TestScheduleTimes(t *testing.T) {
	cph, err := time.LoadLocation("Europe/Copenhagen")
	if err != nil {
		t.Skip(err)
	}
	at := func(s string) time.Time {
		x, err := time.ParseInLocation("2006-01-02 15:04", s, cph)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	x := Schedule{On: true, At: "02:30", Days: []int{1, 3}} // Monday and Wednesday
	for _, c := range []struct{ now, latest, next string }{
		{"2027-01-04 02:29", "2026-12-30 02:30", "2027-01-04 02:30"},
		{"2027-01-04 02:30", "2027-01-04 02:30", "2027-01-06 02:30"},
		{"2027-01-05 12:00", "2027-01-04 02:30", "2027-01-06 02:30"},
		{"2027-01-10 23:59", "2027-01-06 02:30", "2027-01-11 02:30"},
	} {
		l, ok := x.latest(at(c.now))
		if n := x.next(at(c.now)); !ok || !l.Equal(at(c.latest)) || n != at(c.next).Unix() {
			t.Errorf("%s: %v %v", c.now, l, time.Unix(n, 0).In(cph))
		}
	}
	// Once a week, also a minute before.
	x.Days = []int{1}
	if l, _ := x.latest(at("2027-01-11 02:29")); !l.Equal(at("2027-01-04 02:30")) {
		t.Error(l)
	}
	// The night when 02:30 does not exist, and the one when it does twice.
	x.Days = []int{0}
	for _, day := range []string{"2027-03-28", "2027-10-31"} {
		if l, ok := x.latest(at(day + " 12:00")); !ok || l.Format("2006-01-02") != day {
			t.Error(day, l, ok)
		}
	}
	x.Since = at("2027-01-05 12:00").Unix()
	if _, ok := x.latest(at("2027-01-05 13:00")); ok {
		t.Error("a time before it was made counts")
	}
	for _, bad := range []Schedule{{Name: "", At: "02:30", Days: []int{1}, Whole: true}, {Name: "x", At: "24:00", Days: []int{1}, Whole: true}, {Name: "x", At: "2:30", Days: []int{1}, Whole: true}, {Name: "x", At: "02:30", Whole: true}, {Name: "x", At: "02:30", Days: []int{7}, Whole: true}, {Name: "x", At: "02:30", Days: []int{1}}} {
		if bad.check() == nil {
			t.Errorf("%+v", bad)
		}
	}
}

// fakeSwitch asks for a password with login steps, and gives a configuration.
type fakeSwitch struct {
	port int
	mu   sync.Mutex
	sent []string
	live int
	most int
}

func newSwitch(t *testing.T, name string, login bool, slow time.Duration) *fakeSwitch {
	return newSwitchAt(t, name, login, slow, 0)
}

func newSwitchAt(t *testing.T, name string, login bool, slow time.Duration, port int) *fakeSwitch {
	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	x := &fakeSwitch{port: l.Addr().(*net.TCPAddr).Port}
	go func() {
		for {
			n, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer n.Close()
				r := bufio.NewReader(n)
				read := func() (string, bool) {
					s, err := r.ReadString('\r')
					s = strings.TrimSpace(s)
					x.mu.Lock()
					x.sent = append(x.sent, s)
					x.mu.Unlock()
					return s, err == nil
				}
				if login {
					fmt.Fprint(n, "\r\nUsername: ")
					if _, ok := read(); !ok {
						return
					}
				}
				fmt.Fprint(n, "\r\n"+name+"#")
				for {
					cmd, ok := read()
					if !ok {
						return
					}
					// Those that wait for an answer: a closed connection may be
					// noticed here only after the next one has come.
					x.mu.Lock()
					x.live++
					x.most = max(x.most, x.live)
					x.mu.Unlock()
					time.Sleep(slow)
					x.mu.Lock()
					x.live--
					x.mu.Unlock()
					fmt.Fprint(n, cmd+"\r\n")
					if cmd == "show running-config" {
						fmt.Fprintf(n, "Building configuration...\r\n\r\nhostname %s\r\ninterface Gi1\r\n shutdown\r\nend\r\n\r\n", name)
					}
					fmt.Fprint(n, name+"#")
				}
			}()
		}
	}()
	return x
}

func (x *fakeSwitch) all() string {
	x.mu.Lock()
	defer x.mu.Unlock()
	return strings.Join(slices.DeleteFunc(slices.Clone(x.sent), func(s string) bool { return s == "" }), "|") // "" is the end
}

func TestSchedule(t *testing.T) {
	keyring.MockInit()
	ctx := context.Background()
	c, err := NewCore(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	s := NewConfigService(c)
	kind := "ios"
	add := func(name string, port int, more func(*sessions.Settings)) string {
		x := &sessions.Session{Name: name, Protocol: sessions.ProtocolTCP, Host: "127.0.0.1", Settings: sessions.Settings{Port: &port, AllowPlaintext: true, DeviceKind: &kind}}
		if more != nil {
			more(&x.Settings)
		}
		if err := c.Sessions.Save(ctx, x); err != nil {
			t.Fatal(err)
		}
		return x.ID
	}
	plain, steps := newSwitch(t, "sw1", false, 0), newSwitch(t, "sw2", true, 0)
	good := add("sw1", plain.port, nil)
	logs := add("sw2", steps.port, func(x *sessions.Settings) {
		x.LoginSteps = []sessions.LoginStep{{Wait: "Username:", Send: "text", Text: `lab\r`}}
	})
	asks := add("sw3", steps.port, func(x *sessions.Settings) {
		x.LoginSteps = []sessions.LoginStep{{Wait: "Username:", Send: "password"}} // which is not saved
	})
	shut := add("sw4", 1, nil)
	gone := add("sw5", plain.port, nil)
	if err := c.Sessions.Delete(ctx, []string{gone}); err != nil {
		t.Fatal(err)
	}

	now := wall()
	x := Schedule{Name: "Night", On: true, At: now.Add(-time.Minute).Format("15:04"), Days: []int{0, 1, 2, 3, 4, 5, 6}, Sessions: []string{good, logs, asks, shut, gone}}
	if err := s.SaveSchedule(ctx, x, Schedule{}); err != nil {
		t.Fatal(err)
	}
	state := func() ScheduleState {
		t.Helper()
		l, err := s.Schedules(ctx)
		if err != nil || len(l) != 1 {
			t.Fatal(l, err)
		}
		return l[0]
	}
	done := func() ScheduleState {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			if st := state(); !st.Running && st.Last != nil && st.Last.Ended != 0 {
				return st
			}
		}
		t.Fatal("it did not end")
		return ScheduleState{}
	}
	other := state().Schedule // in another window
	mine := other
	mine.Name = "Late"
	if err := s.SaveSchedule(ctx, mine, other); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveSchedule(ctx, other, other); err == nil || state().Name != "Late" {
		t.Error("a change in another window was lost")
	}
	c.lookAtSchedules(now)
	if st := state(); st.Last != nil || st.Running || st.Next <= now.Unix() || st.Names[gone] != "" || st.Names[good] != "sw1" {
		t.Fatalf("a time before it was made was used: %+v", st)
	}

	// As if it had been made yesterday.
	back := func(late bool) {
		list, _ := setting[Schedule](ctx, c, schedulesKey)
		list[0].Since, list[0].Late = now.Unix()-86400, late
		if err := NewSystemService(c).put(ctx, schedulesKey, list); err != nil {
			t.Fatal(err)
		}
	}
	back(false)
	c.guard.locked = true
	c.lookAtSchedules(now)
	if err := s.RunSchedule(ctx, state().ID); err == nil || state().Last != nil {
		t.Fatal("it ran while GeekTerm was locked")
	}
	c.guard.locked = false
	c.lookAtSchedules(now)
	if s.RunSchedule(ctx, state().ID) == nil {
		t.Error("it ran twice at once")
	}
	st := done()
	want := map[string]string{"sw1": "first", "sw2": "first", "sw3": "failed", "sw4": "failed"}
	for _, r := range st.Last.Results {
		if want[r.Name] != r.State {
			t.Errorf("%+v", r)
		}
		if r.Name == "sw3" && r.Error != "it asks for a login that is not saved, or does not accept the one that is" {
			t.Error(r.Error)
		}
		delete(want, r.Name)
	}
	if len(want) > 0 || st.Last.Due == 0 {
		t.Errorf("%v %+v", want, st.Last)
	}
	if got := plain.all(); got != "show running-config" {
		t.Errorf("sent %q", got)
	}
	if got := steps.all(); got != "lab|show running-config" {
		t.Errorf("sent %q", got)
	}
	if tree, _ := c.Sessions.Recent(ctx); len(tree) != 0 {
		t.Error("it is in the list of what the user opened")
	}
	started := st.Last.Started
	c.lookAtSchedules(now.Add(time.Minute))
	if st := state(); st.Running || st.Last.Started != started {
		t.Error("it ran again")
	}

	// The next day: missed when the time is long past, or done late if wanted.
	later := now.Add(27 * time.Hour)
	c.lookAtSchedules(later)
	if st := state(); st.Running || !st.Last.Missed {
		t.Errorf("%+v", st.Last)
	}
	back(true)
	c.lookAtSchedules(later.Add(24 * time.Hour))
	if st = done(); st.Last.Missed || len(st.Last.Results) != 4 {
		t.Errorf("%+v", st.Last)
	}

	// By hand it does not use up the next time.
	slot := st.Last.Slot
	if err := s.RunSchedule(ctx, st.ID); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if st = done(); st.Last.Due != 0 || st.Last.Slot != slot {
		t.Errorf("%+v", st.Last)
	}

	if err := s.DeleteSchedule(ctx, st.ID); err != nil {
		t.Fatal(err)
	}
	if r, _ := c.readRuns(ctx); len(r) != 0 {
		t.Error(r)
	}
}

func TestScheduleOfAFolder(t *testing.T) {
	keyring.MockInit()
	ctx := context.Background()
	c, err := NewCore(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	s, kind := NewConfigService(c), "ios"
	sw := newSwitch(t, "sw", false, 150*time.Millisecond)
	top, _ := c.Sessions.SaveFolder(ctx, sessions.Folder{Name: "Site"})
	sub, _ := c.Sessions.SaveFolder(ctx, sessions.Folder{Name: "Floor", ParentID: top.ID})
	for i := range 12 {
		in := []string{top.ID, sub.ID, ""}[i%3]
		if err := c.Sessions.Save(ctx, &sessions.Session{Name: fmt.Sprint("sw", i), FolderID: in, Protocol: sessions.ProtocolTCP, Host: "127.0.0.1", Settings: sessions.Settings{Port: &sw.port, AllowPlaintext: true, DeviceKind: &kind}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.Sessions.Save(ctx, &sessions.Session{Name: "here", FolderID: top.ID, Protocol: sessions.ProtocolLocal}); err != nil {
		t.Fatal(err)
	}
	x := Schedule{Name: "Site", At: "02:00", Days: []int{1}, Whole: true, Folder: top.ID}
	if l, err := c.members(ctx, &x); err != nil || len(l) != 8 {
		t.Fatal(len(l), err)
	}
	if err := s.SaveSchedule(ctx, x, Schedule{}); err != nil {
		t.Fatal(err)
	}
	id := func() ScheduleState { l, _ := s.Schedules(ctx); return l[0] }
	if err := s.RunSchedule(ctx, id().ID); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(20 * time.Second); id().Last.Ended == 0 && time.Now().Before(end); {
		time.Sleep(20 * time.Millisecond)
	}
	for _, r := range id().Last.Results {
		if r.State != "first" {
			t.Errorf("%+v", r)
		}
	}
	if len(id().Last.Results) != 8 || sw.most > atOnce {
		t.Errorf("%d results, %d at once", len(id().Last.Results), sw.most)
	}

	// Locking ends it, and nothing new is begun.
	if err := s.RunSchedule(ctx, id().ID); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	c.guard.saved = &savedLock{}
	if err := c.LockApp(); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(5 * time.Second); id().Running && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
	locked := 0
	for _, r := range id().Last.Results {
		if r.Error == errLockedRun.Error() {
			locked++
		}
	}
	if id().Running || locked < 4 {
		t.Errorf("%d ended by the lock: %+v", locked, id().Last)
	}
	if r := c.takeAlone(ctx, sessions.Item{ID: "x", Protocol: sessions.ProtocolSSH}); r.Error != errLockedRun.Error() {
		t.Error(r)
	}
	c.guard.locked, c.guard.saved = false, nil

	// It is overdue to lock after a sleep: that comes first.
	c.guard.saved, c.guard.used = &savedLock{Minutes: 5}, wall().Add(-8*time.Hour)
	c.lookAtSchedules(wall())
	if !c.Locked() {
		t.Error("it did not lock before the schedules")
	}
	c.guard.locked, c.guard.saved = false, nil

	// Stopping it leaves nothing running.
	if err := s.RunSchedule(ctx, id().ID); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	s.StopSchedule(id().ID)
	for end := time.Now().Add(5 * time.Second); id().Running && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
	st, stopped := id(), 0
	for _, r := range st.Last.Results {
		if r.Error == "stopped" {
			stopped++
		}
	}
	if st.Running || stopped == 0 {
		t.Errorf("%+v", st)
	}

	// Never everything because the folder is gone.
	x.Folder = "gone"
	if l, err := c.members(ctx, &x); err == nil {
		t.Error(l)
	}
}

func TestScheduleWaitsForTheNetwork(t *testing.T) {
	now := time.Date(2027, 1, 4, 2, 0, 0, 0, time.UTC)
	var n napper
	for _, x := range []struct {
		after time.Duration
		wait  bool
	}{{0, false}, {lookEach, false}, {8 * time.Hour, true}, {lookEach, true}, {lookEach, true}, {lookEach, true}, {lookEach, false}, {8 * time.Hour, true}, {-5 * time.Hour, false}} {
		if now = now.Add(x.after); n.just(now) != x.wait {
			t.Error(now, !x.wait)
		}
	}
}

// What did not answer is tried again, and nothing else is.
func TestScheduleTriesAgain(t *testing.T) {
	keyring.MockInit()
	ctx := context.Background()
	c, err := NewCore(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.plans.minute = 300 * time.Millisecond
	s := NewConfigService(c)
	kind := "ios"
	add := func(name string, port int, steps ...sessions.LoginStep) string {
		x := &sessions.Session{Name: name, Protocol: sessions.ProtocolTCP, Host: "127.0.0.1", Settings: sessions.Settings{Port: &port, AllowPlaintext: true, DeviceKind: &kind, LoginSteps: steps}}
		if err := c.Sessions.Save(ctx, x); err != nil {
			t.Fatal(err)
		}
		return x.ID
	}
	there, asks := newSwitch(t, "sw1", false, 0), newSwitch(t, "sw2", true, 0)
	later, err := net.Listen("tcp", "127.0.0.1:0") // a port that nobody listens on yet
	if err != nil {
		t.Fatal(err)
	}
	port := later.Addr().(*net.TCPAddr).Port
	later.Close()
	ids := []string{add("sw1", there.port), add("sw2", asks.port, sessions.LoginStep{Wait: "Username:", Send: "password"}), add("sw3", port), add("sw4", 1)}
	x := Schedule{Name: "Night", At: "02:00", Days: []int{1}, Sessions: ids, Tries: 2, Wait: 1}
	if err := s.SaveSchedule(ctx, Schedule{Name: "x", At: "02:00", Days: []int{1}, Sessions: ids, Tries: 6, Wait: 1}, Schedule{}); err == nil {
		t.Error("it may try for ever")
	}
	if err := s.SaveSchedule(ctx, x, Schedule{}); err != nil {
		t.Fatal(err)
	}
	until := func(what string, ok func(ScheduleState) bool) ScheduleState {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			if l, err := s.Schedules(ctx); err == nil && ok(l[0]) {
				return l[0]
			}
		}
		t.Fatal(what)
		return ScheduleState{}
	}
	waits := func(x ScheduleState) bool { return x.Again != 0 }
	ended := func(x ScheduleState) bool { return !x.Running && x.Last != nil }
	states := func(x ScheduleState) (out string) {
		for _, r := range x.Last.Results {
			out += r.State + " "
		}
		return out
	}

	if err := s.RunSchedule(ctx, until("saved", func(ScheduleState) bool { return true }).ID); err != nil {
		t.Fatal(err)
	}
	st := until("it does not wait", waits)
	if st.Total != 2 || st.Last.Ended == 0 || states(st) != "first failed failed failed " || st.Last.Results[1].Away || !st.Last.Results[2].Away {
		t.Fatalf("%+v %+v", st, st.Last)
	}
	awake := newSwitchAt(t, "sw3", false, 0, port)
	st = until("it does not end", ended)
	if states(st) != "first failed first failed " || awake.all() != "show running-config" || there.all() != "show running-config" {
		t.Errorf("%s %q %q", states(st), awake.all(), there.all())
	}
	if n := len(asks.all()); n != 0 {
		t.Error("a login was tried", asks.all())
	}

	// Stopped, or locked, while it waits: what was found out is kept.
	c.plans.minute = time.Hour
	for _, why := range []error{errStoppedRun, errLockedRun} {
		if err := s.RunSchedule(ctx, st.ID); err != nil {
			t.Fatal(err)
		}
		until("it does not wait", waits)
		c.plans.halt(why)
		if st = until("it does not stop", ended); states(st) != "same failed same failed " || !st.Last.Results[3].Away || st.Last.Ended == 0 {
			t.Errorf("%s %+v", states(st), st.Last)
		}
	}
	// Changed while it waits: no new attempts at what it was before.
	if err := s.RunSchedule(ctx, st.ID); err != nil {
		t.Fatal(err)
	}
	until("it does not wait", waits)
	was := until("", func(ScheduleState) bool { return true }).Schedule
	new := was
	new.Sessions = ids[:1]
	if err := s.SaveSchedule(ctx, new, was); err != nil {
		t.Fatal(err)
	}
	until("it still waits", ended)
	if err := s.SaveSchedule(ctx, was, until("", func(ScheduleState) bool { return true }).Schedule); err != nil {
		t.Fatal(err)
	}
	// Its own time takes over from one that waits.
	list, _ := setting[Schedule](ctx, c, schedulesKey)
	now := wall()
	list[0].On, list[0].Since, list[0].At, list[0].Days = true, 1, now.Add(-time.Minute).Format("15:04"), []int{0, 1, 2, 3, 4, 5, 6}
	if err := NewSystemService(c).put(ctx, schedulesKey, list); err != nil {
		t.Fatal(err)
	}
	if err := s.RunSchedule(ctx, st.ID); err != nil {
		t.Fatal(err)
	}
	until("it does not wait", waits)
	c.lookAtSchedules(now)
	until("it still waits", ended)
	c.lookAtSchedules(now)
	if st = until("it was not started", waits); st.Last.Due == 0 {
		t.Errorf("%+v", st.Last)
	}
}

// While a run tries some of them once more, the fixed time takes over; if that
// is too late to run, the attempts go on and what is known stays.
func TestScheduleTimeDuringNewAttempts(t *testing.T) {
	keyring.MockInit()
	for _, late := range []bool{true, false} {
		ctx := t.Context()
		c, err := NewCore(ctx, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		c.plans.minute = 200 * time.Millisecond
		s, kind := NewConfigService(c), "ios"
		add := func(name string, port int) string {
			x := &sessions.Session{Name: name, Protocol: sessions.ProtocolTCP, Host: "127.0.0.1", Settings: sessions.Settings{Port: &port, AllowPlaintext: true, DeviceKind: &kind}}
			if err := c.Sessions.Save(ctx, x); err != nil {
				t.Fatal(err)
			}
			return x.ID
		}
		free, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port := free.Addr().(*net.TCPAddr).Port
		free.Close()
		good, now := newSwitch(t, "sw1", false, 0), time.Date(2026, 6, 10, 12, 0, 0, 0, time.Local)
		x := Schedule{ID: "n", Name: "N", On: true, At: "11:30", Days: []int{0, 1, 2, 3, 4, 5, 6}, Late: late, Sessions: []string{add("sw1", good.port), add("sw2", port)}, Tries: 1, Wait: 1, Since: 1}
		if err := NewSystemService(c).put(ctx, schedulesKey, []Schedule{x}); err != nil {
			t.Fatal(err)
		}
		until := func(what string, ok func(ScheduleState) bool) ScheduleState {
			t.Helper()
			for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
				if l, err := s.Schedules(ctx); err == nil && ok(l[0]) {
					return l[0]
				}
			}
			t.Fatal(what)
			return ScheduleState{}
		}
		if err := s.RunSchedule(ctx, "n"); err != nil {
			t.Fatal(err)
		}
		until("it does not wait", func(x ScheduleState) bool { return x.Again != 0 })
		newSwitchAt(t, "sw2", false, 700*time.Millisecond, port)
		until("it does not try again", func(x ScheduleState) bool { return x.Running && x.Again == 0 })
		c.lookAtSchedules(now)
		until("it does not end", func(x ScheduleState) bool { return !x.Running })
		c.lookAtSchedules(now)
		st := until("it is gone", func(x ScheduleState) bool { return x.Last != nil })
		if late && !st.Running || !late && (st.Running || st.Last.Missed || len(st.Last.Results) != 2) {
			t.Errorf("late %v: %+v %+v", late, st, st.Last)
		}
		s.StopSchedule("n")
		until("it does not stop", func(x ScheduleState) bool { return !x.Running })
	}
}

// Each day it runs once, also when the clock is changed at midnight.
func TestScheduleAtAMidnightThatIsMoved(t *testing.T) {
	every := []int{0, 1, 2, 3, 4, 5, 6}
	for _, c := range []struct {
		zone, day, at, want string
		days                []int
	}{
		{"America/Sao_Paulo", "2018-11-04", "00:00", "2018-11-04 01:00", every}, // a Sunday without midnight
		{"America/Sao_Paulo", "2018-11-04", "00:00", "2018-11-04 01:00", []int{0}},
		{"America/Sao_Paulo", "2018-11-04", "00:30", "2018-11-04 01:00", []int{0}},
		{"America/Sao_Paulo", "2018-11-04", "00:00", "", []int{6}},
		{"America/Sao_Paulo", "2018-02-17", "23:30", "2018-02-17 23:30", every}, // twice 23:30
		{"America/Sao_Paulo", "2018-02-18", "00:00", "2018-02-18 00:00", every},
		{"America/Havana", "2026-03-08", "00:00", "2026-03-08 01:00", every},
		{"America/Havana", "2026-11-01", "00:30", "2026-11-01 00:30", every}, // twice 00:30
		{"Pacific/Apia", "2011-12-30", "00:00", "", every},                   // there was no such day
	} {
		loc, err := time.LoadLocation(c.zone)
		if err != nil {
			t.Skip(err)
		}
		day := must(time.ParseInLocation("2006-01-02 15:04", c.day+" 12:00", loc))
		x := Schedule{On: true, At: c.at, Days: c.days}
		var last int64
		ran := map[string][]string{}
		for now := day.Add(-60 * time.Hour); now.Before(day.Add(60 * time.Hour)); now = now.Add(time.Minute) {
			slot, ok := x.latest(now)
			if ok && last != 0 && slot.Unix() > last {
				d := now.Format("2006-01-02")
				ran[d] = append(ran[d], now.Format("2006-01-02 15:04"))
			}
			if ok {
				last = max(last, slot.Unix())
			}
			if n := x.next(now); n != 0 && n <= now.Unix() {
				t.Fatal("the next time has passed", now)
			}
		}
		if got := strings.Join(ran[c.day], ","); got != c.want {
			t.Errorf("%+v: %q %v", c, got, ran)
		}
		if len(c.days) == 7 {
			for d, l := range ran {
				if len(l) != 1 {
					t.Error(c, d, l)
				}
			}
		}
	}
}
