package files

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/pkg/sftp"
)

// Transfer is what the interface shows of one job.
type Transfer struct {
	ID      string `json:"id"`
	Term    string `json:"term"`
	Name    string `json:"name"`
	Up      bool   `json:"up"`
	State   string `json:"state"` // waiting, running, done, failed, cancelled
	Error   string `json:"error"`
	Total   int64  `json:"total"`
	Done    int64  `json:"done"`
	Files   int    `json:"files"`   // finished
	Skipped int    `json:"skipped"` // links and special files
	To      string `json:"to"`
	Resume  bool   `json:"resume"` // it can go on from where it stopped
}

// ResumeRecord contains only local metadata needed to offer an interrupted
// SFTP download after a restart. It contains no credentials or file contents.
type ResumeRecord struct {
	Version      int          `json:"version"`
	Transfer     Transfer     `json:"transfer"`
	Place        string       `json:"place"`
	To           string       `json:"to"` // local destination root
	Items        []ResumeItem `json:"items"`
	At           int          `json:"at"`
	Got          int64        `json:"got"`
	Half         string       `json:"half"` // relative to To
	PartialProof string       `json:"partialProof,omitempty"`
	// WholeProof covers every byte of the partial file. Records from before
	// 0.13 do not have it. It is checked before the download goes on, as a
	// large file takes too long to read when the program starts.
	WholeProof string `json:"wholeProof,omitempty"`
}

// ResumeItem is a checked remote source and relative local destination.
type ResumeItem struct {
	From    string    `json:"from"`
	To      string    `json:"to"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"modTime"`
	Dir     bool      `json:"dir"`
	Held    bool      `json:"held,omitempty"`  // something empty holds its local name
	Short   bool      `json:"short,omitempty"` // it ended too early, and is not here
}

// Version 1 knows nothing of short files, and would end as if they had come.
// So a list with one has version 2, which older programs do not offer, and
// leave out when they save the lists again.
const (
	resumeRecordVersion = 1
	resumeShortVersion  = 2
)

func recordVersion(items []ResumeItem) int {
	if slices.ContainsFunc(items, func(x ResumeItem) bool { return x.Short }) {
		return resumeShortVersion
	}
	return resumeRecordVersion
}

type job struct {
	t      Transfer // guarded by Manager.mu, as is all but run and rest
	ctx    context.Context
	cancel context.CancelCauseFunc
	sent   time.Time
	place  string
	to     string // as it is, where t.To is for showing
	gone   bool   // its terminal is
	saved  bool   // its resumable download and partial are in durable storage

	// For a program that is killed: the files of a running download, and a
	// recent place that it can go on from.
	noted []ResumeItem
	last  *ResumeRecord
	made  time.Time // when last was, while it runs

	run  func(*job, *sftp.Client) error
	rest *rest // nil when it cannot go on after a stop
}

// rest is how far a job has come.
type rest struct {
	list   []item
	listed bool
	at     int    // in list
	got    int64  // of that one
	ours   bool   // the file on the server was made by us
	beside string // what is written before it takes the place of the file
	direct bool   // that cannot be done, so the file itself is written

	mu    sync.Mutex // for what follows, and held in list
	half  string     // the local file that holds this much
	proof string     // sampled proof of the partial file when it was saved
	whole string     // proof of all of it, or "" when only the samples are known
}

// stopped keeps what is needed to go on, if the connection is to blame.
func (r *rest) stopped(j *job, err error) bool {
	switch why := context.Cause(j.ctx); {
	case why == nil && errors.Is(err, errSilent):
		return true
	case why == nil && errors.Is(plain(err), errLost), errors.Is(why, errLost):
		return j.place != "" // or no other terminal can take over
	}
	return false
}

func (r *rest) done() int64 {
	n := r.got
	for _, x := range r.list[:min(r.at, len(r.list))] {
		if !x.dir {
			n += x.size
		}
	}
	return n
}

// local is an error from this computer. It hides what it wraps, so that it is
// not explained as something the server said.
type local struct{ text string }

func (l local) Error() string { return l.text }

func here(err error) error {
	if err == nil {
		return nil
	}
	return local{err.Error()}
}

var errCancelled = errors.New("cancelled")

// Transfers lists the jobs of a terminal, oldest first. It takes over those
// that a lost connection to the same place stopped.
func (m *Manager) Transfers(term string) []Transfer {
	place := m.place(term)
	m.mu.Lock()
	defer m.mu.Unlock()
	if place != "" {
		if m.now == nil {
			m.now = map[string]string{}
		}
		m.now[place] = term
	}
	out := []Transfer{}
	for _, j := range m.jobs {
		if j.gone && place != "" && j.place == place && ended(j.t.State) {
			j.t.Term, j.gone = term, false
		}
		if j.t.Term == term {
			out = append(out, j.t)
		}
	}
	return out
}

func (m *Manager) place(term string) string {
	if m.Place == nil {
		return ""
	}
	return m.Place(term)
}

// Folder is where a download that is done was saved on this computer.
func (m *Manager) Folder(id string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, j := range m.jobs {
		if j.t.ID == id && !j.t.Up && j.t.State == "done" {
			return j.to, nil
		}
	}
	return "", ErrNoFolder
}

// ErrNoFolder is for a transfer that has been cleared.
var ErrNoFolder = errors.New("the transfer is not in the list any more")

func (m *Manager) Cancel(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, j := range m.jobs {
		if j.t.ID == id {
			j.cancel(errCancelled)
		}
	}
}

// Busy tells whether a transfer is running or waiting.
func (m *Manager) Busy() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.ContainsFunc(m.jobs, func(j *job) bool { return !ended(j.t.State) })
}

func ended(s string) bool { return s != "waiting" && s != "running" }

// Clear forgets the finished jobs of a terminal, and removes the local files
// that are not whole, here and on the server.
func (m *Manager) Clear(term string) {
	m.mu.Lock()
	var old []*job
	m.jobs = slices.DeleteFunc(m.jobs, func(j *job) bool {
		if j.t.Term != term || !ended(j.t.State) {
			return false
		}
		j.saved = false
		old = append(old, j)
		return true
	})
	ch := m.open[term]
	m.mu.Unlock()
	m.forget(old)
	m.persistResumes()
	if ch != nil && ch.c != nil {
		ctx, cancel := context.WithTimeout(context.Background(), min(m.limit(), 5*time.Second))
		defer cancel()
		m.tidy(ctx, term, ch.c)
	}
}

// forget removes what ended downloads have kept on this computer: beginnings
// of files, and empty ones that hold a name. What uploads have left on a
// server is noted for tidy.
func (m *Manager) forget(old []*job) {
	for _, j := range old {
		m.mu.Lock()
		savedDownload := j.saved && !j.t.Up
		m.mu.Unlock()
		if savedDownload {
			continue
		}
		if l := j.leftover(); l != nil {
			m.remember(l)
		}
		if j.rest == nil || j.t.Up {
			continue
		}
		if root, err := os.OpenRoot(j.to); err == nil {
			j.rest.release(root)
			root.Close()
		}
	}
}

func (r *rest) release(root *os.Root) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.half != "" {
		// Without a proof it was made by this run of the program. One from an
		// earlier run may have been changed since by somebody else.
		if r.whole == "" && r.proof == "" || r.intact(context.Background(), root) {
			_ = root.Remove(r.half)
		}
		r.half, r.got = "", 0
	}
	for i := range r.list {
		x := &r.list[i]
		if !x.held {
			continue
		}
		x.held = false
		if x.dir {
			_ = root.Remove(x.to) // only an empty one goes
		} else if empty(root, x.to) {
			_ = root.Remove(x.to)
		}
	}
}

func empty(root *os.Root, name string) bool {
	i, err := root.Lstat(name)
	return err == nil && i.Mode().IsRegular() && i.Size() == 0
}

func (m *Manager) update(j *job, now bool, do func(*Transfer)) {
	m.mu.Lock()
	do(&j.t)
	t, tell := j.t, now || time.Since(j.sent) > 200*time.Millisecond
	if tell {
		j.sent = time.Now()
	}
	m.mu.Unlock()
	if tell && m.Emit != nil {
		m.Emit(t)
	}
}

// begin queues a job. The terminal's jobs run one after the other,
// in the order they came.
func (m *Manager) begin(how, term, name, to string, up bool, r *rest, c *sftp.Client, run func(*job, *sftp.Client) error) error {
	if _, err := m.Client(term); err != nil {
		return err
	}
	ctx, cancel := context.WithCancelCause(context.Background())
	j := &job{run: run, rest: r, place: m.place(term), to: to, t: Transfer{ID: newID(), Term: term, Name: clean(name), To: clean(to), Up: up, State: "waiting"}, ctx: ctx, cancel: cancel}
	m.mu.Lock()
	if m.closing {
		m.mu.Unlock()
		cancel(errCancelled)
		return errors.New("file transfer manager is closing")
	}
	m.workers.Add(1)
	old, dropped := 0, []*job(nil)
	for _, x := range m.jobs {
		if x.t.Term == term && ended(x.t.State) {
			old++
		}
	}
	m.jobs = slices.DeleteFunc(m.jobs, func(x *job) bool {
		if x.t.Term == term && ended(x.t.State) && old >= keptPerTerm {
			old--
			x.saved = false
			dropped = append(dropped, x)
			return true
		}
		return false
	})
	m.jobs = append(m.jobs, j)
	before, after := m.turn(term)
	m.mu.Unlock()
	m.forget(dropped)
	m.persistResumes()
	kind := how + "-download"
	if up {
		kind = how + "-upload"
	}
	m.audit(kind, name+" -> "+to)
	m.update(j, true, func(*Transfer) {})
	go func() {
		defer m.workers.Done()
		m.work(j, before, after, c)
	}()
	return nil
}

// turn puts a transfer last in the line of its terminal. It may start when
// before is closed, and closes after when it has ended. Called with the lock
// held, so that the order is that of the list.
func (m *Manager) turn(term string) (before <-chan struct{}, after chan struct{}) {
	if m.lines == nil {
		m.lines = map[string]chan struct{}{}
	}
	before, after = m.lines[term], make(chan struct{})
	if before == nil {
		free := make(chan struct{})
		close(free)
		before = free
	}
	m.lines[term] = after
	return before, after
}

func (m *Manager) work(j *job, before <-chan struct{}, after chan<- struct{}, c *sftp.Client) {
	m.mu.Lock()
	ctx, cancel, term := j.ctx, j.cancel, j.t.Term // Resume makes new ones
	m.mu.Unlock()
	<-before
	defer close(after)
	err := ctx.Err()
	if err == nil && m.Allowed != nil {
		err = m.Allowed()
	}
	if err == nil {
		var sweep *sync.RWMutex
		if j.t.Up && j.place != "" {
			sweep = m.sweep(j.place)
			err = enter(ctx, sweep)
		}
		if err == nil {
			m.update(j, true, func(t *Transfer) { t.State = "running" })
			err = j.run(j, c)
			if sweep != nil {
				sweep.RUnlock()
			}
		}
	}
	resume := false
	if err != nil && !errors.Is(context.Cause(ctx), errCancelled) && j.rest != nil {
		if ctx.Err() != nil {
			err = errLost
		}
		resume = j.rest.stopped(j, err)
	}
	// Do not publish a terminal state while local parts or abandoned server
	// uploads still need cleanup. Readers that see done/cancelled/failed may
	// safely act on the completed file list.
	m.mu.Lock()
	keep := resume && slices.Contains(m.jobs, j)
	m.mu.Unlock()
	if !keep {
		m.forget([]*job{j})
	}
	if c != nil && j.t.Up && context.Cause(ctx) != errLost {
		late, stop := context.WithTimeout(m.leaving(), min(m.limit(), 5*time.Second))
		m.tidy(late, term, c)
		stop()
	}
	m.update(j, true, func(t *Transfer) {
		switch {
		case err == nil:
			t.State, t.Resume = "done", false
		case errors.Is(context.Cause(ctx), errCancelled):
			t.State, t.Resume = "cancelled", false
		default:
			t.State, t.Error, t.Resume = "failed", clean(plain(err).Error()), resume
			if resume {
				t.Done = j.rest.done()
			}
		}
		if !j.gone {
			return
		}
		if to := m.now[j.place]; to != "" && t.Resume {
			t.Term, j.gone = to, false // it has come back already
		} else if !t.Resume {
			m.jobs = slices.DeleteFunc(m.jobs, func(x *job) bool { return x == j })
		}
	})
	cancel(nil)
	m.persistResumes()
}

// Resume goes on with a job that a lost connection stopped.
func (m *Manager) Resume(term, id string) error {
	ch, err := m.channel(term)
	if err != nil {
		return err
	}
	m.mu.Lock()
	if m.closing {
		m.mu.Unlock()
		return errors.New("file transfer manager is closing")
	}
	i := slices.IndexFunc(m.jobs, func(j *job) bool { return j.t.ID == id && j.t.Term == term && j.t.Resume })
	if i < 0 {
		m.mu.Unlock()
		return errors.New("this transfer cannot go on; start it again")
	}
	j := m.jobs[i]
	m.workers.Add(1)
	j.saved = false
	j.ctx, j.cancel = context.WithCancelCause(context.Background())
	j.t.State, j.t.Error, j.t.Resume = "waiting", "", false
	before, after := m.turn(term)
	m.mu.Unlock()
	m.audit("sftp-resumed", j.t.Name+" -> "+j.t.To)
	m.update(j, true, func(*Transfer) {})
	m.persistResumes()
	go func() {
		defer m.workers.Done()
		m.work(j, before, after, ch.c)
	}()
	return nil
}

func title(names []string) string {
	if len(names) == 1 {
		return names[0]
	}
	return fmt.Sprintf("%s + %d", names[0], len(names)-1)
}

// ---- download ----

type item struct {
	from, to string
	size     int64
	dir      bool
	time     time.Time
	held     bool // the name was taken on this computer, by something empty
	short    bool // it ended too early, and is not here; its size is then 0
}

// Download copies to a folder on this computer. Nothing there is replaced; a
// name in use gets a number.
func (m *Manager) Download(term, dir string, names []string, to string) error {
	if err := check(dir); err != nil {
		return err
	}
	if len(names) == 0 {
		return errors.New("nothing is selected")
	}
	for _, n := range names {
		if err := checkName(n); err != nil {
			return err
		}
	}
	ch, err := m.channel(term)
	if err != nil {
		return err
	}
	r := &rest{}
	return m.begin("sftp", term, title(names), to, false, r, ch.c, func(j *job, c *sftp.Client) error {
		// The root keeps everything inside the folder, whatever the names are.
		root, err := os.OpenRoot(to)
		if err != nil {
			return here(err)
		}
		defer root.Close()
		if !r.listed {
			if err := m.list(j, c, root, dir, names); err != nil {
				r.release(root)
				r.list = nil
				m.update(j, false, func(t *Transfer) { t.Total, t.Skipped = 0, 0 })
				return err
			}
			r.listed = true
		}
		return m.fetch(j, c, root)
	})
}

func (m *Manager) fetch(j *job, c *sftp.Client, root *os.Root) error {
	r := j.rest
	for ; r.at < len(r.list); r.at++ {
		x := &r.list[r.at]
		err := j.ctx.Err()
		if err == nil && x.dir {
			if err := root.MkdirAll(x.to, 0o700); err != nil {
				return here(err)
			}
			continue
		}
		var before int64
		if err == nil {
			m.mu.Lock()
			before = j.t.Done - r.got
			m.mu.Unlock()
			err = m.get(j, c, root, x)
		}
		if errors.Is(err, errShort) && j.ctx.Err() == nil && len(r.list) > 1 {
			// It says nothing of the others. In the count it is left out.
			size := x.size
			x.size, x.short = 0, true
			m.update(j, false, func(t *Transfer) { t.Total -= size; t.Done = before })
			m.note(j)
			continue
		}
		if err != nil {
			// The names stay taken as long as it can go on: see forget.
			return fmt.Errorf("%s: %w", path.Base(x.from), plain(err))
		}
		m.update(j, false, func(t *Transfer) { t.Files++ })
	}
	return tooShort(r.list)
}

// tooShort tells which files ended too early. It is nil when none did.
func tooShort(list []item) error {
	var all []string
	for _, x := range list {
		if x.short {
			all = append(all, x.from)
		}
	}
	const most = 10
	more := ""
	if n := len(all) - most; n > 0 {
		all, more = all[:most], fmt.Sprintf(" + %d", n)
	}
	if len(all) == 0 {
		return nil
	}
	return fmt.Errorf("the rest was fetched, but these files ended before the size that the server gave: %s%s", strings.Join(all, ", "), more)
}

// list finds what to fetch, and takes the names on this computer.
func (m *Manager) list(j *job, c *sftp.Client, root *os.Root, dir string, names []string) error {
	list := &j.rest.list
	for _, n := range names {
		i, err := wait(j.ctx, m.limit(), func() (fs.FileInfo, error) { return c.Stat(path.Join(dir, n)) })
		if err != nil {
			return fmt.Errorf("%s: %w", n, plain(err))
		}
		if !i.IsDir() && !i.Mode().IsRegular() {
			return fmt.Errorf("%s: %w", n, errors.New("this is not a file or a folder"))
		}
		local, err := free(root, localName(n))
		if err != nil {
			return here(err)
		}
		at := len(*list)
		if err := m.collect(j, c, path.Join(dir, n), local, i, 0, list); err != nil {
			return err
		}
		// Taken now, so that two selected names cannot become one.
		if i.IsDir() {
			err = root.Mkdir(local, 0o700)
		} else {
			err = touch(root, local)
		}
		if err != nil {
			return here(err)
		}
		(*list)[at].held = true
	}
	return nil
}

func touch(root *os.Root, name string) error {
	f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	return f.Close()
}

func (m *Manager) collect(j *job, c *sftp.Client, from, to string, i fs.FileInfo, depth int, list *[]item) error {
	if err := j.ctx.Err(); err != nil {
		return err
	}
	if len(*list) >= maxFiles || depth > maxDepth {
		return errors.New("there are too many files for one transfer")
	}
	*list = append(*list, item{from: from, to: to, size: i.Size(), dir: i.IsDir(), time: i.ModTime()})
	if !i.IsDir() {
		m.update(j, false, func(t *Transfer) { t.Total += i.Size() })
		return nil
	}
	in, err := wait(j.ctx, m.limit(), func() ([]fs.FileInfo, error) { return m.readDir(j.ctx, c, from) })
	if err != nil {
		return fmt.Errorf("%s: %w", path.Base(from), plain(err))
	}
	// Servers list files in any order. The same one each time also gives the
	// same numbers to names that are alike.
	slices.SortFunc(in, func(a, b fs.FileInfo) int { return strings.Compare(a.Name(), b.Name()) })
	used := map[string]bool{}
	for _, x := range in {
		// Links could lead out of the folder, or around in a circle.
		if checkName(x.Name()) != nil || !x.IsDir() && !x.Mode().IsRegular() {
			m.update(j, false, func(t *Transfer) { t.Skipped++ })
			continue
		}
		name := localName(x.Name())
		// Names can differ in case only, or become the same when cleaned.
		for n := 2; used[strings.ToLower(name)]; n++ {
			name = numbered(localName(x.Name()), n)
		}
		used[strings.ToLower(name)] = true
		if err := m.collect(j, c, path.Join(from, x.Name()), filepath.Join(to, name), x, depth+1, list); err != nil {
			return err
		}
	}
	return nil
}

// get fetches one file. After a lost connection the part that came is kept
// under another name, and the next call goes on from there.
func (m *Manager) get(j *job, c *sftp.Client, root *os.Root, x *item) error {
	r := j.rest
	type source struct {
		f *sftp.File
		i fs.FileInfo
	}
	src, err := wait(j.ctx, m.limit(), func() (source, error) {
		f, err := c.Open(x.from)
		if err != nil {
			return source{}, err
		}
		i, err := f.Stat()
		return source{f, i}, err
	})
	if err != nil {
		if src.f != nil {
			go src.f.Close()
		}
		return err
	}
	defer func() { go src.f.Close() }() // it asks the server, which may be silent
	at, how, more, sum := "", 0, int64(0), newTally()
	if r.half != "" {
		i, err := root.Lstat(r.half)
		got := r.got
		// A killed program can leave more than it noted. That part is compared
		// with what comes: see tail.
		same := err == nil && i.Mode().IsRegular() && i.Size() >= r.got && i.Size() <= x.size && src.i.Size() == x.size && src.i.ModTime().Equal(x.time)
		if same {
			var partial *os.File
			partial, err = root.Open(r.half)
			if err != nil {
				same = false
			} else {
				// A server that does not answer says nothing of the file.
				same, err = wait(j.ctx, 10*m.limit(), func() (bool, error) {
					defer partial.Close()
					return equalSamples(src.f, partial, got)
				})
				if err != nil {
					return err
				}
			}
		}
		if same {
			// Every byte that is here goes into the sum, also those that no
			// sample looks at. The sum then goes on with what comes.
			if err := sum.start(j.ctx, root, r.half, r.got); err != nil {
				if j.ctx.Err() != nil {
					return context.Cause(j.ctx)
				}
				same = false
			} else if _, now := sum.proof(); r.whole != "" && now != r.whole {
				same = false
			}
		}
		if same {
			at, how, more = r.half, os.O_RDWR|os.O_APPEND, i.Size()-r.got
		} else {
			// One of them changed. Remove the partial only if it still matches
			// the proof saved when this transfer stopped; preserve user edits.
			if r.proof != "" && r.intact(j.ctx, root) {
				_ = root.Remove(r.half)
			}
			if err := j.ctx.Err(); err != nil {
				return context.Cause(j.ctx)
			}
			sum = newTally()
			m.update(j, false, func(t *Transfer) { t.Done -= r.got; t.Total += src.i.Size() - x.size })
			r.half, r.got, r.proof, r.whole = "", 0, "", ""
			x.size, x.time = src.i.Size(), src.i.ModTime()
		}
	}
	if at == "" {
		// It gets its own name when it is whole, so that no beginning can be
		// taken for the file.
		if at, err = free(root, x.to+".part"); err != nil {
			return here(err)
		}
		if how = os.O_WRONLY; x.held && empty(root, x.to) {
			if err := root.Rename(x.to, at); err != nil {
				return here(err)
			}
		} else {
			how |= os.O_CREATE | os.O_EXCL
		}
	}
	dst, err := root.OpenFile(at, how, 0o600)
	if err != nil {
		return here(err)
	}
	if runtime.GOOS != "windows" {
		_ = dst.Chmod(0o600) // a part from an older version; some disks have no such thing
	}
	x.held = false
	m.note(j)
	from := r.got // one that is given up may look at it late
	_, err = m.copy(j, func(w *meter) (int64, error) { return pull(w, src.f, from, src.i.Size()) }, &meter{m: m, j: j, w: &tail{f: dst, at: from, left: more}, sum: sum, at: at, index: r.at})
	if err2 := dst.Close(); err == nil {
		err = here(err2)
	}
	if errors.Is(err, errNotOurs) {
		// Somebody has written in it. It stays, and the file is fetched anew.
		n, _ := sum.proof()
		m.update(j, false, func(t *Transfer) { t.Done -= n })
		r.half, r.got, r.proof, r.whole = "", 0, "", ""
		return m.get(j, c, root, x)
	}
	// It can end too early. One that grows meanwhile is fine.
	if n, _ := sum.proof(); err == nil && n < src.i.Size() {
		err = errShort
	}
	if err != nil {
		m.keep(j, root, at, sum, err)
		return err
	}
	if x.time.Unix() > 0 { // first, as mend knows a whole file by it
		_ = root.Chtimes(at, x.time, x.time)
	}
	// Somebody may have used the name in the meantime.
	if x.to, err = free(root, x.to); err == nil {
		err = root.Rename(at, x.to)
	}
	if err != nil {
		return here(err)
	}
	r.half, r.got, r.proof, r.whole = "", 0, "", ""
	m.note(j) // it may have got another name
	return nil
}

// How much is asked for in one request, and how many requests are on their way.
const (
	pullSize  = 32 << 10
	pullAhead = 64
)

// pull copies from a place in a file to its end. sftp.File.WriteTo would leave
// a hole where the server answers with less than it was asked for, as it does
// at the end of a file that grows. ReadAt asks for the rest. The size only
// tells how far it is worth to ask ahead.
func pull(w io.Writer, f io.ReaderAt, at, size int64) (done int64, err error) {
	type block struct {
		b   []byte
		err error
	}
	var ahead []chan block // in the order of the file
	free := make(chan []byte, pullAhead)
	for {
		for len(ahead) == 0 || len(ahead) < pullAhead && at < size {
			ch, from := make(chan block, 1), at // nobody may be there to take it
			ahead, at = append(ahead, ch), at+pullSize
			var b []byte
			select {
			case b = <-free:
			default:
				b = make([]byte, pullSize)
			}
			go func() {
				n, err := f.ReadAt(b, from)
				ch <- block{b[:n], err}
			}()
		}
		x := <-ahead[0]
		ahead = ahead[1:]
		if len(x.b) > 0 {
			n, err := w.Write(x.b)
			if done += int64(n); err != nil {
				return done, err
			}
		}
		if x.err == io.EOF {
			return done, nil
		} else if x.err != nil {
			return done, x.err
		}
		free <- x.b[:pullSize]
	}
}

// keep saves the beginning of a file for later, or removes it.
func (m *Manager) keep(j *job, root *os.Root, at string, sum *tally, why error) {
	r := j.rest
	r.half, r.got, r.proof, r.whole = "", 0, "", ""
	i, err := root.Lstat(at)
	n, whole := sum.proof()
	if err != nil || !r.stopped(j, why) || n == 0 || i.Size() < n {
		_ = root.Remove(at)
		return
	}
	r.half, r.got, r.whole = at, n, whole
	if proof, err := prefixProof(root, at, n); err == nil {
		r.proof = proof
	}
}

// copy runs until it is done, cancelled, or nothing has moved for a while. The
// number is -1 when nobody knows how far it came.
func (m *Manager) copy(j *job, do func(*meter) (int64, error), w *meter) (int64, error) {
	ctx, stop := context.WithCancelCause(j.ctx)
	defer stop(nil)
	w.ctx = ctx
	w.idle = time.AfterFunc(m.limit(), func() { stop(errSilent) })
	defer w.idle.Stop()
	type result struct {
		n   int64
		err error
	}
	ch := make(chan result, 1)
	go func() { n, err := do(w); ch <- result{n, err} }()
	select {
	case r := <-ch:
		if ctx.Err() != nil {
			return r.n, context.Cause(ctx)
		}
		return r.n, r.err
	case <-ctx.Done():
		if errors.Is(context.Cause(ctx), errLost) {
			select { // it ends too, and then tells how far it came
			case r := <-ch:
				return r.n, errLost
			case <-time.After(2 * time.Second):
			}
		}
		return -1, context.Cause(ctx)
	}
}

// meter counts what passes, and stops when the job does.
type meter struct {
	m    *Manager
	j    *job
	ctx  context.Context
	idle *time.Timer
	w    io.Writer
	r    io.Reader
	sum  *tally // of what passes, if somebody asks
	// For downloads: the name it is written to, and which one of the list.
	at    string
	index int
	// ended tells that r had no more, and not the server.
	ended bool
}

func (x *meter) count(n int, err error) (int, error) {
	x.idle.Reset(x.m.limit())
	x.m.update(x.j, false, func(t *Transfer) { t.Done += int64(n) })
	return n, err
}

func (x *meter) Write(b []byte) (int, error) {
	if x.ctx.Err() != nil {
		return 0, context.Cause(x.ctx)
	}
	n, err := x.w.Write(b)
	if x.sum != nil {
		x.sum.add(b[:n])
		x.m.checkpoint(x)
	}
	if !errors.Is(err, errNotOurs) {
		err = here(err)
	}
	return x.count(n, err)
}

func (x *meter) Read(b []byte) (int, error) {
	if x.ctx.Err() != nil {
		return 0, context.Cause(x.ctx)
	}
	n, err := x.r.Read(b)
	if x.sum != nil {
		x.sum.add(b[:n])
	}
	if err != io.EOF {
		err = here(err)
	} else {
		x.ended = true
	}
	return x.count(n, err)
}

var reserved = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com\d|lpt\d)(\.|$)`)

// localName makes a server's name safe on every system.
func localName(n string) string {
	n = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, strings.ToValidUTF8(n, "_"))
	if n = strings.TrimRight(n, ". "); n == "" || reserved.MatchString(n) {
		n = "_" + n
	}
	return n
}

func numbered(n string, i int) string {
	ext := path.Ext(n)
	if ext == n { // .profile
		ext = ""
	}
	return fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(n, ext), i, ext)
}

func free(root *os.Root, n string) (string, error) {
	for i := 1; i < 10000; i++ {
		name := n
		if i > 1 {
			name = numbered(n, i)
		}
		if _, err := root.Lstat(name); errors.Is(err, fs.ErrNotExist) {
			return name, nil
		} else if err != nil {
			return "", err
		}
	}
	return "", fs.ErrExist
}

// ---- upload ----

// Pick is a choice of local files. The interface gets names, not a way to
// read whatever it likes.
type Pick struct {
	ID     string   `json:"id"`
	Names  []string `json:"names"`
	InUse  []string `json:"inUse"` // of these, already in the folder
	Folder string   `json:"folder"`
	Within bool     `json:"within"` // a folder is in use, and there may be new files in it
}

// Pick remembers local paths that the user has chosen or dropped.
func (m *Manager) Pick(paths []string) string {
	id := newID()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.picks == nil || len(m.picks) > 20 {
		m.picks = map[string][]string{}
	}
	m.picks[id] = paths
	return id
}

func (m *Manager) picked(id string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if p := m.picks[id]; len(p) > 0 {
		return p, nil
	}
	return nil, errors.New("the files were not chosen; choose them again")
}

// Compare tells which names an upload would replace.
func (m *Manager) Compare(ctx context.Context, term, dir, id string) (*Pick, error) {
	paths, err := m.picked(id)
	if err != nil {
		return nil, err
	}
	p := &Pick{ID: id, Folder: dir, Names: []string{}, InUse: []string{}}
	l, err := on(ctx, m, term, func(c *sftp.Client) ([]string, error) {
		var in []string
		for _, x := range paths {
			if _, err := c.Lstat(path.Join(dir, filepath.Base(x))); err == nil {
				in = append(in, filepath.Base(x))
				p.Within = p.Within || isFolder(x)
			} else if !errors.Is(err, fs.ErrNotExist) {
				return nil, err
			}
		}
		return in, nil
	})
	if err != nil {
		return nil, err
	}
	for _, x := range paths {
		p.Names = append(p.Names, filepath.Base(x))
	}
	p.InUse = append(p.InUse, l...)
	return p, nil
}

// Upload sends a choice to a folder on the server. Existing files are only
// replaced when the user has agreed to it.
func (m *Manager) Upload(term, dir, id string, replace bool) error {
	paths, err := m.picked(id)
	if err != nil {
		return err
	}
	return m.upload(term, dir, id, paths, replace, false)
}

func isFolder(p string) bool {
	i, err := os.Stat(p)
	return err == nil && i.IsDir()
}

// UploadNew sends those of a choice that are not in the folder yet, also those
// inside a folder that is there. One that appears meanwhile is not replaced.
func (m *Manager) UploadNew(ctx context.Context, term, dir, id string) error {
	paths, err := m.picked(id)
	if err != nil {
		return err
	}
	p, err := m.Compare(ctx, term, dir, id)
	if err != nil {
		return err
	}
	paths = slices.DeleteFunc(slices.Clone(paths), func(x string) bool { return slices.Contains(p.InUse, filepath.Base(x)) && !isFolder(x) })
	if len(paths) == 0 {
		return errors.New("all of them are on the server already")
	}
	return m.upload(term, dir, id, paths, false, true)
}

func (m *Manager) upload(term, dir, id string, paths []string, replace, fresh bool) error {
	if err := check(dir); err != nil {
		return err
	}
	var names []string
	for _, p := range paths {
		names = append(names, filepath.Base(p))
		if err := checkName(filepath.Base(p)); err != nil {
			return err
		}
	}
	ch, err := m.channel(term)
	if err != nil {
		return err
	}
	r := &rest{}
	err = m.begin("sftp", term, title(names), dir, true, r, ch.c, func(j *job, c *sftp.Client) error {
		list := r.list
		if r.listed {
			paths = nil
		}
		for n, p := range paths {
			p, err := filepath.EvalSymlinks(p)
			if err != nil {
				return here(err)
			}
			err = filepath.WalkDir(p, func(at string, e fs.DirEntry, err error) error {
				if err == nil {
					err = j.ctx.Err()
				}
				if err != nil {
					return here(err)
				}
				if len(list) >= maxFiles {
					return errors.New("there are too many files for one transfer")
				}
				if !e.IsDir() && !e.Type().IsRegular() {
					m.update(j, false, func(t *Transfer) { t.Skipped++ })
					return nil
				}
				i, err := e.Info()
				if err != nil {
					return err
				}
				rel, err := filepath.Rel(p, at)
				if err != nil {
					return err
				}
				list = append(list, item{from: at, to: path.Join(dir, names[n], filepath.ToSlash(rel)), size: i.Size(), time: i.ModTime(), dir: e.IsDir()})
				if !e.IsDir() {
					m.update(j, false, func(t *Transfer) { t.Total += i.Size() })
				}
				return nil
			})
			if err != nil {
				m.update(j, false, func(t *Transfer) { t.Total, t.Skipped = 0, 0 }) // it is counted again
				return err
			}
		}
		r.list, r.listed = list, true
		for ; r.at < len(list); r.at++ {
			if err := j.ctx.Err(); err != nil {
				return err
			}
			x := &list[r.at]
			if fresh && !x.dir && !r.ours && r.got == 0 {
				_, err := wait(j.ctx, m.limit(), func() (fs.FileInfo, error) { return c.Lstat(x.to) })
				if err == nil {
					m.update(j, false, func(t *Transfer) { t.Total -= x.size })
					continue
				} else if !errors.Is(err, fs.ErrNotExist) {
					return fmt.Errorf("%s: %w", path.Base(x.to), plain(err))
				}
			}
			if err := m.put(j, c, x, replace); err != nil {
				return fmt.Errorf("%s: %w", path.Base(x.to), plain(err))
			}
			r.ours, r.got, r.beside, r.direct = false, 0, "", false
			if !x.dir {
				m.update(j, false, func(t *Transfer) { t.Files++ })
			}
		}
		return nil
	})
	if err == nil {
		m.mu.Lock()
		delete(m.picks, id)
		m.mu.Unlock()
	}
	return err
}

// put sends one file. One that is there keeps its content until all of the new
// one has arrived, if the server can do that.
func (m *Manager) put(j *job, c *sftp.Client, x *item, replace bool) error {
	r := j.rest
	if x.dir || !replace || r.direct {
		return m.write(j, c, x, x.to, replace)
	}
	if r.beside != "" { // from before the connection was lost
		_, err := wait(j.ctx, m.limit(), func() (fs.FileInfo, error) { return c.Lstat(r.beside) })
		if errors.Is(err, fs.ErrNotExist) {
			m.update(j, false, func(t *Transfer) { t.Done -= r.got })
			r.beside, r.got, r.ours = "", 0, false
		} else if err != nil {
			return err
		}
	}
	if r.beside == "" && !r.ours { // ours is a new file that was begun
		name, err := m.beside(j, c, x.to)
		if err != nil {
			return err
		}
		if name == "" {
			return m.write(j, c, x, x.to, replace)
		}
		r.beside, r.ours = name, true
	} else if r.beside == "" {
		return m.write(j, c, x, x.to, replace)
	}
	remove := func() bool {
		beside := r.beside
		_, err := wait(m.leaving(), m.limit(), func() (none, error) { return none{}, c.Remove(beside) })
		return err == nil || errors.Is(err, fs.ErrNotExist)
	}
	gone := func() { r.beside, r.got, r.ours = "", 0, false }
	err := m.write(j, c, x, r.beside, true)
	if err == nil {
		_, err = wait(j.ctx, m.limit(), func() (none, error) {
			was, err := c.Stat(x.to) // again, as somebody may have changed it
			if err == nil {
				err = c.Chmod(r.beside, was.Mode())
			} else if errors.Is(err, fs.ErrNotExist) {
				err = nil
			}
			if err != nil {
				return none{}, err
			}
			return none{}, c.PosixRename(r.beside, x.to)
		})
		if err != nil && j.ctx.Err() == nil && !r.stopped(j, err) {
			// Such as a file that is mounted by itself. It can still be written.
			remove()
			gone()
			r.direct = true
			m.update(j, false, func(t *Transfer) { t.Done -= x.size })
			return m.write(j, c, x, x.to, replace)
		}
	}
	if err != nil && !r.stopped(j, err) && remove() {
		gone() // or else it is noted for the next time: see leftover
	}
	return err
}

// beside makes an empty file next to one that is to be replaced. It is ""
// when the new one could not take over all that the old one is: a link, a file
// that others own, or one that may not be written.
func (m *Manager) beside(j *job, c *sftp.Client, to string) (string, error) {
	if _, ok := c.HasExtension("posix-rename@openssh.com"); !ok {
		return "", nil
	}
	name, err := wait(j.ctx, m.limit(), func() (string, error) {
		was, err := c.Lstat(to)
		if err != nil || !was.Mode().IsRegular() {
			return "", nil
		}
		f, err := c.OpenFile(to, os.O_WRONLY)
		if err != nil {
			return "", nil // the caller finds the same, and tells
		}
		f.Close()
		name := path.Join(path.Dir(to), ".geekterm-"+newID())
		if f, err = c.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL); err != nil {
			return "", nil
		}
		f.Close()
		// Nobody else may read it before it has the rights of the old one.
		err = c.Chmod(name, 0o600)
		is, bad := c.Lstat(name)
		if err == nil && bad == nil {
			a, _ := was.Sys().(*sftp.FileStat)
			b, _ := is.Sys().(*sftp.FileStat)
			if a != nil && b != nil && a.UID == b.UID && (a.GID == b.GID || c.Chown(name, int(a.UID), int(a.GID)) == nil) {
				return name, nil
			}
		}
		_ = c.Remove(name)
		return "", nil
	})
	return name, err
}

// write sends one file to a name. After a lost connection the next call goes
// on from what the server has.
func (m *Manager) write(j *job, c *sftp.Client, x *item, to string, replace bool) error {
	r := j.rest
	was, err := wait(j.ctx, m.limit(), func() (fs.FileInfo, error) { return c.Stat(to) })
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if x.dir {
		if err == nil && was.IsDir() {
			return nil
		}
		_, err = wait(j.ctx, m.limit(), func() (none, error) { return none{}, c.Mkdir(to) })
		return err
	}
	isNew := err != nil
	if !isNew && (!replace && !r.ours || !was.Mode().IsRegular()) {
		return fs.ErrExist
	}
	src, err := os.Open(x.from)
	if err != nil {
		return here(err)
	}
	defer src.Close()
	began := time.Now()
	i, err := src.Stat()
	if err != nil {
		return here(err)
	}
	from := r.got
	changed := i.Size() != x.size || !i.ModTime().Equal(x.time)
	fits := !isNew && was.Size() >= from && was.Size() <= i.Size() && !changed
	if fits && (from > 0 || r.ours) {
		n := from
		if n == 0 {
			n = was.Size() // nobody knows how much of it arrived
		}
		fits = m.same(j, c, src, to, n, from == 0)
	}
	if err := j.ctx.Err(); err != nil {
		return err
	}
	if r.ours && !isNew && !fits && was.Size() > 0 && !replace {
		// Ours or not, nobody agreed to replace it.
		return errors.New("the file on the server or on this computer has changed; send it again")
	}
	if from > 0 && !fits {
		m.update(j, false, func(t *Transfer) { t.Done -= from; t.Total += i.Size() - x.size })
		from, r.got, x.size, x.time = 0, 0, i.Size(), i.ModTime()
	}
	if _, err := src.Seek(from, io.SeekStart); err != nil {
		return here(err)
	}
	// Of the first n bytes as they are here. What the server has of them from
	// before a loss was only compared in samples: see same.
	sum := newTally()
	if err := sum.read(j.ctx, io.NewSectionReader(src, 0, from)); err != nil {
		return err
	}
	if isNew {
		r.ours = true // also when the answer to the next question is lost
	}
	dst, err := wait(j.ctx, m.limit(), func() (*sftp.File, error) {
		how := os.O_WRONLY | os.O_CREATE
		if from == 0 {
			how |= os.O_TRUNC
		}
		f, err := c.OpenFile(to, how)
		if err == nil {
			_, err = f.Seek(from, io.SeekStart)
		}
		return f, err
	})
	if err != nil {
		return err
	}
	n, err := m.copy(j, func(w *meter) (int64, error) {
		_, err := dst.ReadFromWithConcurrency(w, 0)
		// Pieces arrive out of order. After an error this is where the first
		// one is missing, which is not the size of the file.
		at, _ := dst.Seek(0, io.SeekCurrent)
		return at, err
	}, &meter{m: m, j: j, r: src, sum: sum})
	if err == nil {
		err = sent(j.ctx, src, i, began, n, sum)
	}
	lost := err != nil && r.stopped(j, err)
	if r.got = 0; lost {
		r.got = max(from, n)
	}
	drop := err != nil && r.ours && r.got == 0
	if lost && r.got > 0 {
		go dst.Close()
		return err
	}
	_, end := wait(m.leaving(), m.limit(), func() (none, error) {
		end := dst.Close()
		if drop {
			_ = c.Remove(to)
		}
		return none{}, end
	})
	if err == nil {
		err = end
	}
	if err != nil && !r.ours {
		return fmt.Errorf("the file on the server is incomplete now: %w", plain(err))
	}
	return err
}

// sent tells whether the first n bytes, which have been sent, are what the
// file has. It may have become longer meanwhile, as a log does. The whole of
// it is only read again when its time or size has moved, or when the time is so
// new that it need not move: some disks count in steps of two seconds.
//
// A file that was replaced by a rename is still the old one here. That is sent
// whole, as it was at the start, so it is right to call it done. A change
// through a memory map may not move the time, and is then not seen.
func sent(ctx context.Context, src *os.File, was fs.FileInfo, began time.Time, n int64, sum *tally) error {
	if n < was.Size() {
		return errShrunk
	}
	now, err := src.Stat()
	if err != nil {
		return here(err)
	}
	if now.Size() == was.Size() && now.ModTime().Equal(was.ModTime()) && began.Sub(was.ModTime()) > 3*time.Second {
		return nil
	}
	again := newTally()
	if err := again.read(ctx, io.NewSectionReader(src, 0, n)); err != nil {
		return err
	}
	a, x := sum.proof()
	if b, y := again.proof(); a != n || b != n || x != y {
		return errOther
	}
	return nil
}

// same is compare for a job. When it cannot be told, it is not the same.
func (m *Manager) same(j *job, c *sftp.Client, src io.ReaderAt, name string, to int64, holes bool) bool {
	ok, err := wait(j.ctx, m.limit(), func() (bool, error) { return compare(c, src, name, to, holes) })
	return ok && err == nil
}

// compare compares samples of our file with what the server has of it: the
// beginning, the end and places in between. Somebody else may have put another
// file there. With holes, pieces that never arrived may be zero.
func compare(c *sftp.Client, src io.ReaderAt, name string, to int64, holes bool) (bool, error) {
	const size, count = 32 << 10, 32
	if to == 0 {
		return true, nil
	}
	f, err := c.Open(name)
	if err != nil {
		return false, err
	}
	defer f.Close()
	last := max(0, to-size)
	for i, before := int64(0), int64(-1); i < count; i++ {
		at := last / (count - 1) * i
		if i == count-1 {
			at = last
		}
		if at == before {
			continue
		}
		before = at
		theirs := make([]byte, min(size, to-at))
		ours := make([]byte, len(theirs))
		if _, err := f.ReadAt(theirs, at); err != nil {
			return false, err
		}
		if _, err := src.ReadAt(ours, at); err != nil {
			return false, here(err)
		}
		for i := range theirs {
			if theirs[i] != ours[i] && !(holes && theirs[i] == 0) {
				return false, nil
			}
		}
	}
	return true, nil
}
