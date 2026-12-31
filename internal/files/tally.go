package files

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"hash"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// tally sums every byte of a download as it is written, so that nothing has to
// be read again when it stops. A copy that was given up may still be writing.
type tally struct {
	mu sync.Mutex
	h  hash.Hash
	n  int64
}

func newTally() *tally { return &tally{h: sha256.New()} }

func (t *tally) add(b []byte) {
	t.mu.Lock()
	defer t.mu.Unlock()
	_, _ = t.h.Write(b)
	t.n += int64(len(b))
}

// proof is the sum so far, and of how many bytes.
func (t *tally) proof() (int64, string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.n, hex.EncodeToString(t.h.Sum(nil))
}

// start adds the first bytes of a file, which may be longer.
func (t *tally) start(ctx context.Context, root *os.Root, name string, size int64) error {
	i, err := root.Lstat(name)
	if err != nil {
		return err
	}
	if !i.Mode().IsRegular() || i.Size() < size {
		return errors.New("the partial file has changed")
	}
	f, err := root.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := t.read(ctx, io.LimitReader(f, size)); err != nil {
		return err
	}
	if n, _ := t.proof(); n != size {
		return errors.New("the partial file has changed")
	}
	return nil
}

// read adds all that a file on this computer still has.
func (t *tally) read(ctx context.Context, from io.Reader) error {
	b := make([]byte, 1<<20)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := from.Read(b)
		t.add(b[:n])
		if err == io.EOF {
			return nil
		} else if err != nil {
			return here(err)
		}
	}
}

// intact tells whether the partial file is what this program left.
func (r *rest) intact(ctx context.Context, root *os.Root) bool {
	if r.whole == "" {
		proof, err := localProof(root, r.half, r.got)
		return err == nil && proof == r.proof
	}
	t := newTally()
	if i, err := root.Lstat(r.half); err != nil || i.Size() != r.got || t.start(ctx, root, r.half, r.got) != nil {
		return false
	}
	_, now := t.proof()
	return now == r.whole
}

var errNotOurs = errors.New("the partial file has changed")

// tail writes at the end of a file. The last bytes that are there already are
// only compared, as nobody has noted that they are ours.
type tail struct {
	f        *os.File
	at, left int64
}

func (t *tail) Write(b []byte) (int, error) {
	n := int(min(t.left, int64(len(b))))
	if n > 0 {
		was := make([]byte, n)
		if _, err := t.f.ReadAt(was, t.at); err != nil || !bytes.Equal(was, b[:n]) {
			return 0, errNotOurs
		}
		t.at, t.left = t.at+int64(n), t.left-int64(n)
		if n == len(b) {
			return n, nil
		}
	}
	k, err := t.f.Write(b[n:])
	return n + k, err
}

// ---- a program that is killed ----

// How often a running download is noted. A long list takes long to write, so
// one with more items is not.
var checkpointEvery = 15 * time.Second

const checkpointItems = 5000

func (x item) kept() ResumeItem {
	return ResumeItem{From: x.from, To: x.to, Size: x.size, ModTime: x.time, Dir: x.dir, Held: x.held, Short: x.short}
}

// note keeps what a checkpoint needs to know of the files, as only the
// transfer itself may look in its list.
func (m *Manager) note(j *job) {
	r := j.rest
	if m.SaveResumes == nil || j.place == "" || len(r.list) > checkpointItems || r.at >= len(r.list) {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(j.noted) != len(r.list) {
		j.noted = make([]ResumeItem, len(r.list))
		for i, x := range r.list {
			j.noted[i] = x.kept()
		}
	}
	j.noted[r.at] = r.list[r.at].kept()
}

// checkpoint notes how far a download is, for the case that the program never
// gets to say that it stopped. Only what is already handed to the operating
// system counts, so the file is at least that long.
func (m *Manager) checkpoint(x *meter) {
	j := x.j
	if m.SaveResumes == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closing || x.ctx.Err() != nil || ended(j.t.State) || x.index >= len(j.noted) || time.Since(j.made) < checkpointEvery {
		return
	}
	j.made = time.Now()
	r, ok := j.halfway(x)
	if !ok {
		return
	}
	j.last = &r
	m.workers.Add(1)
	go func() { // the database must not hold up the line
		defer m.workers.Done()
		m.persistResumes()
	}()
}

// halfway is a record of a download that runs. It is called with the lock held.
func (j *job) halfway(x *meter) (ResumeRecord, bool) {
	got, whole := x.sum.proof()
	items := slices.Clone(j.noted)
	if got <= 0 || !localRelative(x.at) || items[x.index].Dir || got > items[x.index].Size || !filepath.IsAbs(j.to) || len(j.to) > 4096 ||
		slices.ContainsFunc(items, func(x ResumeItem) bool { return check(x.From) != nil || !localRelative(x.To) || x.Size < 0 }) {
		return ResumeRecord{}, false
	}
	root, err := os.OpenRoot(j.to)
	if err != nil {
		return ResumeRecord{}, false
	}
	defer root.Close()
	proof, err := prefixProof(root, x.at, got)
	if err != nil {
		return ResumeRecord{}, false
	}
	t := j.t
	t.State, t.Resume, t.Error, t.Done = "failed", true, errLost.Error(), got
	for _, x := range items[:x.index] {
		if !x.Dir {
			t.Done += x.Size
		}
	}
	return ResumeRecord{Version: recordVersion(items), Transfer: t, Place: j.place, To: j.to, Items: items, At: x.index, Got: got, Half: x.at, PartialProof: proof, WholeProof: whole}, true
}

// mend makes a record fit what a killed program left, which can be further
// than was noted. It only looks, as nobody has asked for anything yet. It
// reports false when there is nothing to go on with. If all had come by then,
// At is after the last item.
func mend(root *os.Root, r *ResumeRecord) bool {
	if _, err := root.Lstat(r.Half); err == nil {
		proof, err := prefixProof(root, r.Half, r.Got)
		i, err2 := root.Lstat(r.Half)
		return err == nil && err2 == nil && proof == r.PartialProof && i.Size() <= r.Items[r.At].Size
	} else if !errors.Is(err, fs.ErrNotExist) {
		return false
	}
	// It has got its own name, or somebody removed it. Whole files have the
	// size and the time of those on the server.
	r.Transfer.Done -= r.Got
	r.Got, r.Half, r.PartialProof, r.WholeProof = 0, "", "", ""
	for ; r.At < len(r.Items); r.At++ {
		x := r.Items[r.At]
		if x.Dir {
			continue
		}
		i, err := root.Lstat(x.To)
		if err != nil || !i.Mode().IsRegular() || i.Size() != x.Size || !i.ModTime().Equal(x.ModTime) {
			return true
		}
		r.Transfer.Files++
		r.Transfer.Done += x.Size
	}
	return false // it had just ended
}
