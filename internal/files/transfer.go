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
}

type job struct {
	t      Transfer // guarded by Manager.mu
	ctx    context.Context
	cancel context.CancelFunc
	sent   time.Time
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

// Transfers lists the jobs of a terminal, oldest first.
func (m *Manager) Transfers(term string) []Transfer {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Transfer{}
	for _, j := range m.jobs {
		if j.t.Term == term {
			out = append(out, j.t)
		}
	}
	return out
}

func (m *Manager) Cancel(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, j := range m.jobs {
		if j.t.ID == id {
			j.cancel()
		}
	}
}

func ended(s string) bool { return s != "waiting" && s != "running" }

// Clear forgets the finished jobs of a terminal.
func (m *Manager) Clear(term string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.jobs = slices.DeleteFunc(m.jobs, func(j *job) bool { return j.t.Term == term && ended(j.t.State) })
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

// begin queues a job. The terminal's jobs run one after the other.
func (m *Manager) begin(how, term, name, to string, up bool, run func(*job) error) error {
	if _, err := m.Client(term); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	j := &job{t: Transfer{ID: newID(), Term: term, Name: clean(name), To: clean(to), Up: up, State: "waiting"}, ctx: ctx, cancel: cancel}
	m.mu.Lock()
	old := 0
	for _, x := range m.jobs {
		if x.t.Term == term && ended(x.t.State) {
			old++
		}
	}
	m.jobs = slices.DeleteFunc(m.jobs, func(x *job) bool {
		if x.t.Term == term && ended(x.t.State) && old >= keptPerTerm {
			old--
			return true
		}
		return false
	})
	m.jobs = append(m.jobs, j)
	if m.lines == nil {
		m.lines = map[string]*sync.Mutex{}
	}
	line := m.lines[term]
	if line == nil {
		line = &sync.Mutex{}
		m.lines[term] = line
	}
	m.mu.Unlock()
	kind := how + "-download"
	if up {
		kind = how + "-upload"
	}
	m.audit(kind, name+" -> "+to)
	m.update(j, true, func(*Transfer) {})
	go func() {
		defer cancel()
		line.Lock()
		defer line.Unlock()
		err := ctx.Err()
		if err == nil {
			m.update(j, true, func(t *Transfer) { t.State = "running" })
			err = run(j)
		}
		m.update(j, true, func(t *Transfer) {
			switch {
			case err == nil:
				t.State = "done"
			case ctx.Err() != nil:
				t.State = "cancelled"
			default:
				t.State, t.Error = "failed", clean(plain(err).Error())
			}
		})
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
	c := ch.c
	return m.begin("sftp", term, title(names), to, false, func(j *job) error {
		// The root keeps everything inside the folder, whatever the names are.
		root, err := os.OpenRoot(to)
		if err != nil {
			return here(err)
		}
		defer root.Close()
		var list []item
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
			if err := m.collect(j, c, path.Join(dir, n), local, i, 0, &list); err != nil {
				return err
			}
			// Taken now, so that two selected names cannot become one.
			if i.IsDir() {
				err = root.Mkdir(local, 0o755)
			} else {
				err = touch(root, local)
			}
			if err != nil {
				return here(err)
			}
		}
		for at, x := range list {
			if err := j.ctx.Err(); err != nil {
				m.unused(root, list[at:])
				return err
			}
			if x.dir {
				if err := root.MkdirAll(x.to, 0o755); err != nil {
					return here(err)
				}
				continue
			}
			if err := m.get(j, c, root, x); err != nil {
				m.unused(root, list[at:])
				return fmt.Errorf("%s: %w", path.Base(x.from), plain(err))
			}
			m.update(j, false, func(t *Transfer) { t.Files++ })
		}
		return nil
	})
}

// unused removes the empty files that were made to hold a name.
func (m *Manager) unused(root *os.Root, list []item) {
	for _, x := range list {
		if i, err := root.Lstat(x.to); err == nil && !x.dir && i.Mode().IsRegular() && i.Size() == 0 {
			_ = root.Remove(x.to)
		}
	}
}

func touch(root *os.Root, name string) error {
	f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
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
	in, err := wait(j.ctx, m.limit(), func() ([]fs.FileInfo, error) { return c.ReadDir(from) })
	if err != nil {
		return fmt.Errorf("%s: %w", path.Base(from), plain(err))
	}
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

func (m *Manager) get(j *job, c *sftp.Client, root *os.Root, x item) error {
	src, err := wait(j.ctx, m.limit(), func() (*sftp.File, error) { return c.Open(x.from) })
	if err != nil {
		return err
	}
	defer func() { go src.Close() }() // it asks the server, which may be silent
	dst, err := root.OpenFile(x.to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return here(err)
	}
	_, err = m.copy(j, func(w *meter) (int64, error) { return src.WriteTo(w) }, &meter{m: m, j: j, w: dst})
	if err2 := dst.Close(); err == nil {
		err = here(err2)
	}
	if err != nil {
		_ = root.Remove(x.to)
		return err
	}
	if x.time.Unix() > 0 {
		_ = root.Chtimes(x.to, x.time, x.time)
	}
	return nil
}

// copy runs until it is done, cancelled, or nothing has moved for a while.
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
		return 0, context.Cause(ctx)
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
		return 0, errCancelled
	}
	n, err := x.w.Write(b)
	return x.count(n, here(err))
}

func (x *meter) Read(b []byte) (int, error) {
	if x.ctx.Err() != nil {
		return 0, errCancelled
	}
	n, err := x.r.Read(b)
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
	if err := check(dir); err != nil {
		return err
	}
	paths, err := m.picked(id)
	if err != nil {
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
	c := ch.c
	err = m.begin("sftp", term, title(names), dir, true, func(j *job) error {
		var list []item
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
				list = append(list, item{from: at, to: path.Join(dir, names[n], filepath.ToSlash(rel)), size: i.Size(), dir: e.IsDir()})
				if !e.IsDir() {
					m.update(j, false, func(t *Transfer) { t.Total += i.Size() })
				}
				return nil
			})
			if err != nil {
				return err
			}
		}
		for _, x := range list {
			if err := j.ctx.Err(); err != nil {
				return err
			}
			if err := m.put(j, c, x, replace); err != nil {
				return fmt.Errorf("%s: %w", path.Base(x.to), plain(err))
			}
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

func (m *Manager) put(j *job, c *sftp.Client, x item, replace bool) error {
	was, err := wait(j.ctx, m.limit(), func() (fs.FileInfo, error) { return c.Stat(x.to) })
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if x.dir {
		if err == nil && was.IsDir() {
			return nil
		}
		_, err = wait(j.ctx, m.limit(), func() (none, error) { return none{}, c.Mkdir(x.to) })
		return err
	}
	isNew := err != nil
	if !isNew && (!replace || !was.Mode().IsRegular()) {
		return fs.ErrExist
	}
	src, err := os.Open(x.from)
	if err != nil {
		return here(err)
	}
	defer src.Close()
	dst, err := wait(j.ctx, m.limit(), func() (*sftp.File, error) {
		return c.OpenFile(x.to, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
	})
	if err != nil {
		return err
	}
	_, err = m.copy(j, func(r *meter) (int64, error) { return dst.ReadFromWithConcurrency(r, 0) }, &meter{m: m, j: j, r: src})
	_, end := wait(context.Background(), m.limit(), func() (none, error) {
		end := dst.Close()
		if err != nil && isNew {
			_ = c.Remove(x.to)
		}
		return none{}, end
	})
	if err == nil {
		err = end
	}
	if err != nil && !isNew {
		return fmt.Errorf("the file on the server is incomplete now: %w", plain(err))
	}
	return err
}
