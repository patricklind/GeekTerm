// Package files moves files over the SSH connections of open terminals, by SFTP
// or SCP.
// It never opens a connection or logs in by itself.
package files

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"path"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

const (
	maxEntries  = 5000   // shown of one folder
	maxFiles    = 100000 // in one transfer
	maxDepth    = 64
	keptPerTerm = 50
)

// Entry is one file on the server.
type Entry struct {
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	Mode     string `json:"mode"`     // as ls shows it
	Perm     string `json:"perm"`     // octal
	Modified int64  `json:"modified"` // milliseconds, 0 if unknown
	Dir      bool   `json:"dir"`
	Link     bool   `json:"link"`
}

type Listing struct {
	Path    string  `json:"path"`
	Entries []Entry `json:"entries"`
	Total   int     `json:"total"`
}

// Manager keeps one SFTP channel for each terminal that uses it.
type Manager struct {
	Client func(term string) (*ssh.Client, error)
	Emit   func(Transfer)
	Audit  func(kind, detail string)
	// Allowed tells, just before a transfer starts, whether it still may.
	Allowed func() error
	Limit   time.Duration // for an answer; 30 seconds if not set
	// Place names what a terminal is connected to, so that a transfer can go on
	// in a new terminal. It is "" when nobody knows.
	Place func(term string) string
	// Left is what uploads that were given up have left on servers. It is set
	// before the first use. Keep saves it, for the next time the program runs.
	Left []Leftover
	Keep func([]Leftover)
	// SaveResumes synchronously saves resumable download metadata. An empty
	// slice clears the saved state. Resolved credentials are never included.
	SaveResumes func([]ResumeRecord) error

	mu        sync.Mutex
	resumeMu  sync.Mutex
	workers   sync.WaitGroup
	closing   bool
	closeDone chan struct{}
	late      context.Context // see leaving
	leave     context.CancelFunc
	open      map[string]*channel
	jobs      []*job
	picks     map[string][]string
	lines     map[string]chan struct{} // closed when the last transfer in line for a terminal has ended
	now       map[string]string        // the terminal that shows the transfers of a place
	sweeps    map[string]*sync.RWMutex // see sweep
	names     sync.Map                 // *sftp.Client to its *nameMeter
}

type channel struct {
	once sync.Once
	c    *sftp.Client
	err  error
}

func (m *Manager) limit() time.Duration {
	if m.Limit > 0 {
		return m.Limit
	}
	return 30 * time.Second
}

var (
	errSilent = errors.New("the server does not answer")
	errLost   = errors.New("the connection was lost")
	errShort  = errors.New("the file ended before the size that the server gave; it may have been changed meanwhile")
	errShrunk = errors.New("the file became shorter while it was sent")
	errOther  = errors.New("the file changed while it was sent; send it again")
)

// wait runs something that takes no context. What is left behind ends with
// the connection.
func wait[T any](ctx context.Context, limit time.Duration, do func() (T, error)) (T, error) {
	type result struct {
		v   T
		err error
	}
	ch := make(chan result, 1)
	go func() { v, err := do(); ch <- result{v, err} }()
	late := time.NewTimer(limit)
	defer late.Stop()
	var none T
	select {
	case r := <-ch:
		return r.v, r.err
	case <-ctx.Done():
		return none, ctx.Err()
	case <-late.C:
		return none, errSilent
	}
}

func (m *Manager) channel(term string) (*channel, error) {
	m.mu.Lock()
	if m.closing {
		m.mu.Unlock()
		return nil, errors.New("file transfer manager is closing")
	}
	m.mu.Unlock()
	cl, err := m.Client(term)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	if m.closing {
		m.mu.Unlock()
		return nil, errors.New("file transfer manager is closing")
	}
	if m.open == nil {
		m.open = map[string]*channel{}
	}
	ch := m.open[term]
	if ch == nil {
		ch = &channel{}
		m.open[term] = ch
	}
	m.mu.Unlock()
	first := false
	ch.once.Do(func() {
		var sess *ssh.Session
		late := false
		n := &nameMeter{}
		ch.c, ch.err = wait(context.Background(), m.limit(), func() (*sftp.Client, error) {
			s, err := cl.NewSession()
			if err != nil {
				return nil, err
			}
			m.mu.Lock()
			sess = s
			gone := late
			m.mu.Unlock()
			if gone { // nobody waits for it now
				s.Close()
				return nil, errSilent
			}
			return start(s, n)
		})
		if ch.err == nil {
			m.names.Store(ch.c, n)
			go func() { ch.c.Wait(); m.drop(term, ch); m.names.Delete(ch.c) }()
			first = true
			return
		}
		m.drop(term, ch) // the next attempt starts over
		m.mu.Lock()
		if late = true; sess != nil {
			go sess.Close()
		}
		m.mu.Unlock()
		if !errors.Is(ch.err, errSilent) {
			ch.err = fmt.Errorf("the server does not offer file transfer (SFTP): %w", ch.err)
		}
	})
	if first {
		ctx, cancel := context.WithTimeout(context.Background(), min(m.limit(), 5*time.Second))
		defer cancel()
		m.tidy(ctx, term, ch.c)
	}
	return ch, ch.err
}

func start(s *ssh.Session, n *nameMeter) (*sftp.Client, error) {
	in, err := s.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := s.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := s.RequestSubsystem("sftp"); err != nil {
		return nil, err
	}
	n.r = out
	return sftp.NewClientPipe(n, in, sftp.UseConcurrentWrites(true))
}

func (m *Manager) drop(term string, ch *channel) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.open[term] == ch {
		delete(m.open, term)
	}
}

// End forgets a terminal that is gone. What the lost connection stopped goes to
// the terminal that shows the same place now, or waits for a new one.
func (m *Manager) End(term string) {
	m.mu.Lock()
	delete(m.open, term)
	delete(m.lines, term)
	for place, x := range m.now {
		if x == term {
			delete(m.now, place)
		}
	}
	var old []*job
	out := func(j *job) bool {
		if ended(j.t.State) { // one that still runs cleans up after itself
			old = append(old, j)
		}
		return true
	}
	var moved []Transfer
	over := -keptPerTerm
	m.jobs = slices.DeleteFunc(m.jobs, func(j *job) bool {
		if j.t.Term == term {
			j.cancel(errLost)
			j.gone = true
			if j.place == "" || j.rest == nil || ended(j.t.State) && !j.t.Resume {
				return out(j)
			}
			if to := m.now[j.place]; to != "" && ended(j.t.State) {
				j.t.Term, j.gone = to, false // as in work, when it ends after this
				moved = append(moved, j.t)
			}
		}
		if j.gone {
			over++
		}
		return false
	})
	m.jobs = slices.DeleteFunc(m.jobs, func(j *job) bool {
		if !j.gone || over <= 0 {
			return false
		}
		over--
		return out(j)
	})
	m.mu.Unlock()
	if m.Emit != nil {
		for _, t := range moved {
			m.Emit(t)
		}
	}
	m.forget(old)
}

// leaving is for what is still asked of a server when a transfer has ended. It
// is over when the program quits and cannot wait any longer.
func (m *Manager) leaving() context.Context {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.late == nil {
		m.late, m.leave = context.WithCancel(context.Background())
	}
	return m.late
}

// Close stops transfers. It ends in a few seconds, also when the network is
// silent, as nothing here waits for a server without a limit. Download parts are kept only when their resumable
// state can be saved; upload cleanup continues through the existing path.
func (m *Manager) Close() {
	m.mu.Lock()
	if m.closing {
		done := m.closeDone
		m.mu.Unlock()
		if done != nil {
			<-done
		}
		return
	}
	m.closing = true
	m.closeDone = make(chan struct{})
	done := m.closeDone
	all := slices.Clone(m.jobs)
	for _, j := range all {
		cause := errCancelled
		if m.SaveResumes != nil && j.rest != nil && !j.t.Up && j.place != "" {
			cause = errLost
		}
		j.cancel(cause)
	}
	open := map[string]*sftp.Client{}
	for term, ch := range m.open {
		if ch.c != nil {
			open[term] = ch.c
		}
	}
	m.mu.Unlock()
	defer close(done)
	m.leaving()
	defer m.leave()
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		m.mu.Lock()
		busy := slices.ContainsFunc(all, func(j *job) bool { return !ended(j.t.State) })
		m.mu.Unlock()
		if !busy {
			break
		}
	}
	m.mu.Lock()
	busy := slices.ContainsFunc(all, func(j *job) bool { return !ended(j.t.State) })
	m.mu.Unlock()
	// An interrupted upload may already be a resumable, ended job, so it has
	// no worker left to remember its server-side partial during Close. Record
	// finished jobs before sweeping the still-open SFTP connections.
	m.mu.Lock()
	finished := slices.Clone(m.jobs)
	finished = slices.DeleteFunc(finished, func(j *job) bool {
		return !ended(j.t.State) || j.t.Resume && !j.t.Up && m.SaveResumes != nil
	})
	m.mu.Unlock()
	m.forget(finished)
	forgotten := make(map[*job]bool, len(finished))
	for _, j := range finished {
		forgotten[j] = true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	var tidy sync.WaitGroup
	for term, c := range open {
		tidy.Go(func() { m.tidy(ctx, term, c) })
	}
	tidy.Wait()
	cancel()
	var shut sync.WaitGroup
	hangUp := func() {
		for _, c := range open {
			// It waits until the other end has hung up too, which a silent
			// one never does.
			shut.Go(func() { _ = c.Close() })
		}
	}
	if busy {
		m.leave()
		hangUp() // unblock any transfer still inside an SFTP operation
	}
	m.workers.Wait() // for the state that is saved below
	if !busy {
		// A cancelled upload can record its remote leftover after the first
		// tidy attempt. Sweep again now that every worker has finished.
		ctx, cancel = context.WithTimeout(context.Background(), 2*time.Second)
		for term, c := range open {
			m.tidy(ctx, term, c)
		}
		cancel()
		hangUp()
	}
	m.persistResumes()
	m.mu.Lock()
	all = slices.DeleteFunc(slices.Clone(m.jobs), func(j *job) bool { return !ended(j.t.State) || forgotten[j] })
	m.jobs = nil
	m.open = nil
	m.mu.Unlock()
	m.forget(all)
	ctx, cancel = context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	go func() { shut.Wait(); cancel() }()
	<-ctx.Done()
}

// on runs one short operation on the server.
func on[T any](ctx context.Context, m *Manager, term string, do func(*sftp.Client) (T, error)) (T, error) {
	var none T
	ch, err := m.channel(term)
	if err != nil {
		return none, err
	}
	v, err := wait(ctx, m.limit(), func() (T, error) { return do(ch.c) })
	return v, plain(err)
}

// plain drops the library's wording where the reason is a common one.
func plain(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, fs.ErrNotExist):
		return errors.New("the file or folder does not exist")
	case errors.Is(err, fs.ErrPermission):
		return errors.New("the server refuses access; your user may not do this here")
	case errors.Is(err, fs.ErrExist):
		return errors.New("the name is in use")
	case errors.Is(err, sftp.ErrSSHFxConnectionLost), errors.Is(err, io.ErrClosedPipe), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, io.EOF):
		return errLost
	}
	if s := (*sftp.StatusError)(nil); errors.As(err, &s) {
		switch s.FxCode() {
		case sftp.ErrSSHFxFailure:
			return errors.New("the server could not do it, and does not say why; the disk may be full, or the name in use")
		case sftp.ErrSSHFxOpUnsupported:
			return errors.New("the server cannot do this")
		}
	}
	// When it is seen while sending, it comes as the network has it.
	if n := (*net.OpError)(nil); errors.As(err, &n) || errors.Is(err, net.ErrClosed) {
		return errLost
	}
	return err
}

func check(p string) error {
	if p == "" || len(p) > 4096 || strings.ContainsRune(p, 0) {
		return errors.New("the path is not valid")
	}
	return nil
}

func checkName(n string) error {
	if n == "" || n == "." || n == ".." || strings.ContainsAny(n, "/\x00") || len(n) > 255 {
		return errors.New("the name is not valid")
	}
	return nil
}

func entry(i fs.FileInfo) Entry {
	e := Entry{Name: i.Name(), Size: i.Size(), Mode: i.Mode().String(), Perm: fmt.Sprintf("%03o", i.Mode().Perm()), Dir: i.IsDir(), Link: i.Mode()&fs.ModeSymlink != 0}
	if t := i.ModTime(); t.Unix() > 0 {
		e.Modified = t.UnixMilli()
	}
	return e
}

// Look is which files of a folder to show, and in what order. Both count before
// the list is cut, so that the newest of very many are among those shown.
type Look struct {
	Order string // new or large first, else by name
	Find  string // a part of the name
}

func (l Look) compare(a, b Entry) int {
	if a.Dir != b.Dir {
		if a.Dir {
			return -1
		}
		return 1
	}
	first := 0
	switch {
	case l.Order == "new":
		first = cmp.Compare(b.Modified, a.Modified)
	case l.Order == "large" && !a.Dir:
		first = cmp.Compare(b.Size, a.Size)
	}
	return cmp.Or(first, strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)))
}

// List shows a folder by name. An empty path is where the server starts.
func (m *Manager) List(ctx context.Context, term, dir string) (*Listing, error) {
	return m.ListBy(ctx, term, dir, Look{})
}

// ListBy shows a folder as it is asked for. Total counts all that would be shown.
func (m *Manager) ListBy(ctx context.Context, term, dir string, look Look) (*Listing, error) {
	if dir == "" {
		dir = "."
	}
	if err := check(dir); err != nil {
		return nil, err
	}
	return on(ctx, m, term, func(c *sftp.Client) (*Listing, error) {
		full, err := c.RealPath(dir)
		if err != nil {
			return nil, err
		}
		all, err := m.readDir(ctx, c, full)
		if err != nil {
			return nil, err
		}
		l, find := &Listing{Path: full, Total: len(all), Entries: []Entry{}}, strings.ToLower(look.Find)
		for _, i := range all {
			// A name with a slash is not one that a server can have.
			if checkName(i.Name()) == nil && strings.Contains(strings.ToLower(i.Name()), find) {
				l.Entries = append(l.Entries, entry(i))
			}
		}
		if find != "" {
			l.Total = len(l.Entries)
		}
		slices.SortFunc(l.Entries, look.compare)
		l.Entries = l.Entries[:min(len(l.Entries), maxEntries)]
		links := 0
		for i := range l.Entries {
			if e := &l.Entries[i]; e.Link && links < 200 { // one question each
				links++
				if to, err := c.Stat(path.Join(full, e.Name)); err == nil {
					e.Dir = to.IsDir()
				}
			}
		}
		return l, nil
	})
}

func (m *Manager) audit(kind, detail string) {
	if m.Audit != nil {
		m.Audit(kind, detail)
	}
}

type none = struct{}

func (m *Manager) Mkdir(ctx context.Context, term, dir, name string) error {
	if err := errors.Join(check(dir), checkName(name)); err != nil {
		return err
	}
	_, err := on(ctx, m, term, func(c *sftp.Client) (none, error) {
		// Servers do not say that this is why.
		if _, err := c.Lstat(path.Join(dir, name)); err == nil {
			return none{}, fs.ErrExist
		}
		return none{}, c.Mkdir(path.Join(dir, name))
	})
	return err
}

// Rename never replaces a file.
func (m *Manager) Rename(ctx context.Context, term, dir, from, to string) error {
	if err := errors.Join(check(dir), checkName(from), checkName(to)); err != nil {
		return err
	}
	_, err := on(ctx, m, term, func(c *sftp.Client) (none, error) {
		if _, err := c.Lstat(path.Join(dir, to)); err == nil {
			return none{}, fs.ErrExist
		}
		return none{}, c.Rename(path.Join(dir, from), path.Join(dir, to))
	})
	return err
}

func (m *Manager) Chmod(ctx context.Context, term, dir, name string, mode uint32) error {
	if err := errors.Join(check(dir), checkName(name)); err != nil {
		return err
	}
	if mode > 0o777 {
		return errors.New("the permissions must be three digits from 0 to 7")
	}
	_, err := on(ctx, m, term, func(c *sftp.Client) (none, error) {
		return none{}, c.Chmod(path.Join(dir, name), fs.FileMode(mode))
	})
	return err
}

// Delete removes files and folders with everything in them. Links are removed,
// never followed.
func (m *Manager) Delete(ctx context.Context, term, dir string, names []string) error {
	if err := check(dir); err != nil {
		return err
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
	m.audit("sftp-delete", fmt.Sprintf("%d from %s", len(names), dir))
	var remove func(p string, depth int) error
	step := func(do func() (none, error)) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		_, err := wait(ctx, m.limit(), do)
		return plain(err)
	}
	remove = func(p string, depth int) error {
		if depth > maxDepth {
			return errors.New("the folders are too deep")
		}
		var i fs.FileInfo
		var in []fs.FileInfo
		err := step(func() (_ none, err error) {
			if i, err = ch.c.Lstat(p); err == nil && i.IsDir() {
				in, err = m.readDir(ctx, ch.c, p)
			}
			return
		})
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		if !i.IsDir() {
			err = step(func() (none, error) { return none{}, ch.c.Remove(p) })
		} else {
			for _, x := range in {
				if checkName(x.Name()) != nil {
					continue
				}
				if err := remove(path.Join(p, x.Name()), depth+1); err != nil {
					return err
				}
			}
			err = step(func() (none, error) { return none{}, ch.c.RemoveDirectory(p) })
		}
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		return nil
	}
	for _, n := range names {
		if err := remove(path.Join(dir, n), 0); err != nil {
			return err
		}
	}
	return nil
}

func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			return '�'
		}
		return r
	}, s)
}

func newID() string { return rand.Text() }
