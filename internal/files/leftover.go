package files

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/pkg/sftp"
)

const maxLeft = 200

// Leftover is the first part of an upload that nobody goes on with. It is on a
// server that could not be reached when the upload was given up.
type Leftover struct {
	Place string    `json:"place"`
	Path  string    `json:"path"`
	Own   bool      `json:"own"` // the name is one that only we use
	Got   int64     `json:"got"` // that much arrived for certain
	From  string    `json:"from"`
	Size  int64     `json:"size"` // of From, as is Time
	Time  time.Time `json:"time"`
}

// leftover tells what a job that is forgotten leaves on the server. It is nil
// for a file that was there before us.
func (j *job) leftover() *Leftover {
	r := j.rest
	if r == nil || !j.t.Up || !r.ours || j.place == "" || r.at >= len(r.list) || r.list[r.at].dir {
		return nil
	}
	x := r.list[r.at]
	l := &Leftover{Place: j.place, Path: x.to, Got: r.got, From: x.from, Size: x.size, Time: x.time}
	if r.beside != "" {
		l.Path, l.Own = r.beside, true
	}
	return l
}

func (m *Manager) remember(l *Leftover) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Left = slices.DeleteFunc(m.Left, func(x Leftover) bool { return x.Place == l.Place && x.Path == l.Path })
	m.Left = append(m.Left, *l)
	m.Left = m.Left[max(0, len(m.Left)-maxLeft):]
	m.kept()
}

// kept is called with the lock held, so that the last word is the newest.
func (m *Manager) kept() {
	if m.Keep != nil {
		m.Keep(slices.Clone(m.Left))
	}
}

// sweep is held for reading by each upload to a place, and for writing while
// leftovers there are removed: a file must not be sent in between.
func (m *Manager) sweep(place string) *sync.RWMutex {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.sweeps == nil {
		m.sweeps = map[string]*sync.RWMutex{}
	}
	if m.sweeps[place] == nil {
		m.sweeps[place] = &sync.RWMutex{}
	}
	return m.sweeps[place]
}

// enter locks for reading, unless the context ends first. A server that has
// fallen silent can keep the lock for as long as its connection stays.
func enter(ctx context.Context, lock *sync.RWMutex) error {
	for !lock.TryRLock() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
	return nil
}

// tidy removes the leftovers at the place of a terminal. During an upload to
// the same place it does nothing; it is called again when that has ended.
func (m *Manager) tidy(ctx context.Context, term string, c *sftp.Client) {
	place := m.place(term)
	if place == "" {
		return
	}
	at := func(x Leftover) bool { return x.Place == place }
	m.mu.Lock()
	some := slices.ContainsFunc(m.Left, at)
	m.mu.Unlock()
	if !some {
		return
	}
	lock := m.sweep(place)
	if !lock.TryLock() {
		return
	}
	done := make(chan struct{})
	go func() { // a server that does not answer keeps the lock until it does
		defer close(done)
		defer lock.Unlock()
		m.mu.Lock()
		all := slices.DeleteFunc(slices.Clone(m.Left), func(x Leftover) bool { return !at(x) })
		m.mu.Unlock()
		for _, l := range all {
			if ctx.Err() != nil {
				return
			}
			gone, err := l.remove(c)
			if err != nil {
				continue // it is tried again with the next connection
			}
			if gone {
				m.audit("sftp-leftover-removed", l.Path)
			}
			m.mu.Lock()
			m.Left = slices.DeleteFunc(m.Left, func(x Leftover) bool { return x == l })
			m.kept()
			m.mu.Unlock()
		}
	}()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

// remove deletes the file if it is still the part that we sent. When that
// cannot be seen it stays, as it may be somebody else's by now.
func (l Leftover) remove(c *sftp.Client) (bool, error) {
	i, err := c.Lstat(l.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	if !i.Mode().IsRegular() {
		return false, nil
	}
	if !l.Own {
		if i.Size() < l.Got || i.Size() > l.Size {
			return false, nil
		}
		src, err := os.Open(l.From)
		if err != nil {
			return false, nil
		}
		defer src.Close()
		now, err := src.Stat()
		if err != nil || now.Size() != l.Size || !now.ModTime().Equal(l.Time) {
			return false, nil
		}
		// What we know arrived must be whole. After it pieces may be missing.
		for _, x := range []struct {
			to    int64
			holes bool
		}{{l.Got, false}, {i.Size(), true}} {
			if same, err := compare(c, src, l.Path, x.to, x.holes); err != nil || !same {
				return false, err
			}
		}
		if i.Size() == l.Size { // sent by other means, unless there are holes
			if same, err := compare(c, src, l.Path, l.Size, false); err != nil || same {
				return false, err
			}
		}
	}
	if err := c.Remove(l.Path); err != nil {
		return false, err
	}
	return true, nil
}
