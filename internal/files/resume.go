package files

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/pkg/sftp"
)

const (
	maxResumeRecords = 100
	maxResumeBytes   = 8 << 20
)

// RestoreResumes validates records loaded from local storage and offers the
// matching downloads to a future terminal with the same verified Place.
func (m *Manager) RestoreResumes(records []ResumeRecord) {
	if len(records) > maxResumeRecords {
		records = records[len(records)-maxResumeRecords:]
	}
	seen := make(map[string]bool)
	var jobs []*job
	for _, record := range records {
		j, ok := m.restore(record)
		if !ok || seen[j.t.ID] {
			continue
		}
		seen[j.t.ID] = true
		jobs = append(jobs, j)
	}
	m.mu.Lock()
	if !m.closing {
		for _, j := range jobs {
			if slices.ContainsFunc(m.jobs, func(x *job) bool { return x.t.ID == j.t.ID }) {
				continue
			}
			m.jobs = append(m.jobs, j)
		}
	}
	m.mu.Unlock()
	m.persistResumes()
}

func (m *Manager) restore(record ResumeRecord) (*job, bool) {
	t := record.Transfer
	// It had come to its end, and only waits to tell that some were short.
	over := record.At == len(record.Items) && record.Half == "" && recordVersion(record.Items) == resumeShortVersion
	if record.Version != resumeRecordVersion && record.Version != resumeShortVersion || record.Place == "" || len(record.Place) > 8192 || clean(record.Place) != record.Place ||
		!filepath.IsAbs(record.To) || len(record.To) > 4096 || check(record.To) != nil ||
		t.ID == "" || len(t.ID) > 256 || !t.Resume && !over || t.Up || t.State != "failed" ||
		len(record.Items) == 0 || len(record.Items) > maxFiles || record.At < 0 || record.At >= len(record.Items) && !over ||
		record.Got < 0 || t.Done < 0 || t.Total < 0 || t.Files < 0 || t.Skipped < 0 {
		return nil, false
	}
	items := make([]item, len(record.Items))
	for at, source := range record.Items {
		if check(source.From) != nil || !localRelative(source.To) || source.Size < 0 {
			return nil, false
		}
		items[at] = item{from: source.From, to: source.To, size: source.Size, time: source.ModTime, dir: source.Dir, short: source.Short}
	}
	if over {
		return ending(record, items)
	}
	current := items[record.At]
	if current.dir || record.Got > current.size {
		return nil, false
	}
	if record.Half != "" {
		if !localRelative(record.Half) || record.Got <= 0 || len(record.PartialProof) != sha256.Size*2 {
			return nil, false
		}
		if _, err := hex.DecodeString(record.PartialProof); err != nil {
			return nil, false
		}
		if b, err := hex.DecodeString(record.WholeProof); err != nil || len(b) != 0 && len(b) != sha256.Size {
			return nil, false
		}
	} else if record.Got != 0 || record.PartialProof != "" || record.WholeProof != "" {
		return nil, false
	}

	root, err := os.OpenRoot(record.To)
	if err != nil {
		return nil, false
	}
	defer root.Close()
	if record.Half != "" {
		if !mend(root, &record) {
			if record.At == len(items) {
				return ending(record, items)
			}
			return nil, false // leave an unverified local file untouched
		}
		current = items[record.At]
	}
	for at, source := range record.Items {
		if i, err := root.Lstat(source.To); source.Held && err == nil {
			items[at].held = source.Dir && i.IsDir() || !source.Dir && i.Mode().IsRegular() && i.Size() == 0
		}
	}
	// An empty reservation belongs to this transfer only if it is still a
	// regular empty file. Never treat a changed destination as ours.
	if currentInfo, err := root.Lstat(current.to); err == nil && currentInfo.Mode().IsRegular() && currentInfo.Size() == 0 && record.Half == "" {
		items[record.At].held = true
	}

	t = record.Transfer // mend may have counted more files
	r := &rest{list: items, listed: true, at: record.At, got: record.Got, half: record.Half, proof: record.PartialProof, whole: record.WholeProof}
	t.Term = ""
	t.To = clean(record.To)
	if t.Error == "" {
		t.Error = errLost.Error()
	}
	j := &job{t: t, place: record.Place, to: record.To, rest: r, gone: true, saved: true}
	j.ctx, j.cancel = context.WithCancelCause(context.Background())
	j.run = func(j *job, c *sftp.Client) error { return m.runDownload(j, c) }
	return j, true
}

// ending is a download that a killed program had come to the end of. It is only
// worth to tell of when some files were short.
func ending(record ResumeRecord, items []item) (*job, bool) {
	why := tooShort(items)
	if why == nil {
		return nil, false
	}
	record.Transfer.Term, record.Transfer.To = "", clean(record.To)
	record.Transfer.Error, record.Transfer.Resume = clean(why.Error()), false
	j := &job{t: record.Transfer, place: record.Place, to: record.To, gone: true, saved: true, last: &record}
	j.ctx, j.cancel = context.WithCancelCause(context.Background())
	return j, true
}

func localRelative(name string) bool {
	return name != "" && filepath.IsLocal(name) && filepath.Clean(name) == name && check(name) == nil
}

func (m *Manager) runDownload(j *job, c *sftp.Client) error {
	root, err := os.OpenRoot(j.to)
	if err != nil {
		return here(err)
	}
	defer root.Close()
	for _, x := range j.rest.list[:j.rest.at] { // mend may have stepped over some
		if x.dir {
			if err := root.MkdirAll(x.to, 0o700); err != nil {
				return here(err)
			}
		}
	}
	return m.fetch(j, c, root)
}

func (m *Manager) persistResumes() {
	if m.SaveResumes == nil {
		return
	}
	m.resumeMu.Lock()
	defer m.resumeMu.Unlock()

	m.mu.Lock()
	var records []ResumeRecord
	var jobs []*job
	var running []bool // these still clean up after themselves
	for _, j := range m.jobs {
		if record, ok := m.resumeRecord(j); ok {
			records = append(records, record)
			jobs = append(jobs, j)
			running = append(running, !ended(j.t.State))
		}
	}
	m.mu.Unlock()

	for len(records) > maxResumeRecords || resumeSize(records) > maxResumeBytes {
		records = records[1:]
		jobs, running = jobs[1:], running[1:]
	}
	if err := m.SaveResumes(records); err != nil {
		m.mu.Lock()
		for _, j := range m.jobs {
			j.saved = false
		}
		m.mu.Unlock()
		return
	}
	m.mu.Lock()
	for _, j := range m.jobs {
		j.saved = false
	}
	for i, j := range jobs {
		j.saved = !running[i]
	}
	m.mu.Unlock()
}

func resumeSize(records []ResumeRecord) int {
	b, err := json.Marshal(records)
	if err != nil {
		return maxResumeBytes + 1
	}
	return len(b)
}

func (m *Manager) resumeRecord(j *job) (ResumeRecord, bool) {
	if !ended(j.t.State) {
		// The last known place is good until the transfer ends: see mend.
		if j.last == nil {
			return ResumeRecord{}, false
		}
		return *j.last, true
	}
	if j.rest == nil && j.gone && j.last != nil { // see ending; nobody has seen it yet
		return *j.last, true
	}
	if j.rest == nil || j.t.Up || !j.t.Resume || !ended(j.t.State) || j.place == "" ||
		!j.rest.listed || j.rest.at < 0 || j.rest.at >= len(j.rest.list) || !filepath.IsAbs(j.to) || len(j.to) > 4096 {
		return ResumeRecord{}, false
	}
	items := make([]ResumeItem, len(j.rest.list))
	for i, source := range j.rest.list {
		if check(source.from) != nil || !localRelative(source.to) || source.size < 0 {
			return ResumeRecord{}, false
		}
		items[i] = source.kept()
	}
	r := ResumeRecord{Version: recordVersion(items), Transfer: j.t, Place: j.place, To: j.to, Items: items, At: j.rest.at, Got: j.rest.got, Half: j.rest.half}
	if r.At >= len(items) || items[r.At].Dir || r.Got < 0 || r.Got > items[r.At].Size {
		return ResumeRecord{}, false
	}
	if r.Half != "" {
		root, err := os.OpenRoot(j.to)
		if err != nil {
			return ResumeRecord{}, false
		}
		proof, err := prefixProof(root, r.Half, r.Got)
		root.Close()
		if err != nil {
			return ResumeRecord{}, false
		}
		r.PartialProof = proof
		r.WholeProof = j.rest.whole
		j.rest.proof = proof
	} else if r.Got != 0 {
		return ResumeRecord{}, false
	}
	j.last = &r
	return r, true
}

func localProof(root *os.Root, name string, size int64) (string, error) {
	if i, err := root.Lstat(name); err != nil || i.Size() != size {
		return "", errors.New("the partial file has changed")
	}
	return prefixProof(root, name, size)
}

// prefixProof samples the first bytes of a file that may be longer.
func prefixProof(root *os.Root, name string, size int64) (string, error) {
	if !localRelative(name) || size <= 0 {
		return "", errors.New("the partial file path or size is not valid")
	}
	i, err := root.Lstat(name)
	if err != nil || !i.Mode().IsRegular() || i.Size() < size {
		return "", errors.New("the partial file has changed")
	}
	f, err := root.Open(name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	var encodedSize [8]byte
	binary.LittleEndian.PutUint64(encodedSize[:], uint64(size))
	_, _ = h.Write(encodedSize[:])
	for _, at := range sampleOffsets(size) {
		n := min(int64(32<<10), size-at)
		buf := make([]byte, n)
		if _, err := f.ReadAt(buf, at); err != nil {
			return "", err
		}
		_, _ = h.Write(buf)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func sampleOffsets(size int64) []int64 {
	const count = 32
	last := max(int64(0), size-(32<<10))
	out := make([]int64, 0, count)
	var before int64 = -1
	for i := int64(0); i < count; i++ {
		at := last / (count - 1) * i
		if i == count-1 {
			at = last
		}
		if at != before {
			out = append(out, at)
			before = at
		}
	}
	return out
}

// equalSamples compares a file on the server with one that is here. The error
// is of a server that did not tell.
func equalSamples(a, b io.ReaderAt, size int64) (bool, error) {
	for _, at := range sampleOffsets(size) {
		n := min(int64(32<<10), size-at)
		x, y := make([]byte, n), make([]byte, n)
		if n, err := a.ReadAt(x, at); err != nil && err != io.EOF {
			return false, err
		} else if n != len(x) {
			return false, nil
		}
		if n, err := b.ReadAt(y, at); err != nil || n != len(y) || !bytes.Equal(x, y) {
			return false, nil
		}
	}
	return true, nil
}
