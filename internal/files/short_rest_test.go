package files

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pkg/sftp"
)

// shelf is a server with a few files. Reading one that is held waits.
type shelf struct {
	files map[string]partly
	held  map[string]chan struct{}
}

func (s shelf) Fileread(r *sftp.Request) (io.ReaderAt, error) {
	n := path.Base(r.Filepath)
	return heldFile{s.files[n], s.held[n]}, nil
}

func (s shelf) Filelist(r *sftp.Request) (sftp.ListerAt, error) {
	x, ok := s.files[path.Base(r.Filepath)]
	if !ok {
		return nil, os.ErrNotExist
	}
	return x, nil
}

type heldFile struct {
	partly
	held chan struct{}
}

func (f heldFile) ReadAt(b []byte, at int64) (int, error) {
	if f.held != nil {
		<-f.held
	}
	return f.partly.ReadAt(b, at)
}

func (s shelf) handlers() sftp.Handlers { return sftp.Handlers{FileGet: s, FileList: s} }

func whole(s string) partly { return partly{[]byte(s), int64(len(s)), 32 << 10} }

// Files that end early do not keep the others back, and are named.
func TestDownloadGoesOnAfterAShortFile(t *testing.T) {
	s := shelf{files: map[string]partly{"a": whole("first"), "b": {[]byte("sh"), 4096, 32 << 10}, "c": whole("third"), "d": {nil, 4096, 32 << 10}, "e": whole("last")}}
	m, to := piped(t, s.handlers()), t.TempDir()
	if err := m.Download("t", "/sys", []string{"a", "b", "c", "d", "e"}, to); err != nil {
		t.Fatal(err)
	}
	x := finished(t, m)
	if !slices.Equal(names(to), []string{"a", "c", "e"}) || read(t, to, "e") != "last" {
		t.Error("here are", names(to))
	}
	if x.State != "failed" || x.Resume || x.Files != 3 || x.Done != x.Total || x.Total != 14 || x.Error != "the rest was fetched, but these files ended before the size that the server gave: /sys/b, /sys/d" {
		t.Errorf("%+v", x)
	}
}

func TestManyShortFilesAreCounted(t *testing.T) {
	s, all := shelf{files: map[string]partly{}}, []string{}
	for i := range 14 {
		n := fmt.Sprintf("f%02d", i)
		s.files[n], all = partly{nil, 1, 1}, append(all, n)
	}
	m := piped(t, s.handlers())
	if err := m.Download("t", "/", all, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if x := finished(t, m); x.State != "failed" || !strings.HasSuffix(x.Error, "/f08, /f09 + 4") {
		t.Errorf("%+v", x)
	}
}

// That a file was short is still known when the transfer goes on after a
// restart, so that it does not end as if everything had come.
func TestShortFileIsRememberedOverARestart(t *testing.T) {
	last := bytes.Repeat([]byte("x"), 100)
	s := shelf{
		files: map[string]partly{"a": whole("first"), "b": {[]byte("sh"), 4096, 32 << 10}, "c": whole(string(last))},
		held:  map[string]chan struct{}{"c": make(chan struct{})},
	}
	m, to := piped(t, s.handlers()), t.TempDir()
	var saved []byte
	m.SaveResumes = func(l []ResumeRecord) error {
		if len(l) > 0 {
			saved, _ = json.Marshal(l)
		}
		return nil
	}
	if err := m.Download("t", "/", []string{"a", "b", "c"}, to); err != nil {
		t.Fatal(err)
	}
	for l := m.Transfers("t"); !ended(l[0].State) && l[0].Files < 1; l = m.Transfers("t") {
	}
	for !fileThere(to, "c.part") && !ended(m.Transfers("t")[0].State) {
	}
	m.Close()
	close(s.held["c"])
	var records []ResumeRecord
	if err := json.Unmarshal(saved, &records); err != nil || len(records) != 1 {
		t.Fatalf("%v %s", err, saved)
	}
	// An older version would not know of the short file, and must refuse it.
	if records[0].Version != 2 {
		t.Error("version", records[0].Version)
	}
	m = piped(t, s.handlers())
	m.RestoreResumes(records)
	l := m.Transfers("t")
	if len(l) != 1 {
		t.Fatal("not offered")
	}
	if err := m.Resume("t", l[0].ID); err != nil {
		t.Fatal(err)
	}
	x := finished(t, m)
	if x.State != "failed" || !strings.HasSuffix(x.Error, ": /b") || read(t, to, "c") != string(last) || x.Done != x.Total {
		t.Errorf("%+v %v", x, names(to))
	}
}

func fileThere(parts ...string) bool {
	_, err := os.Lstat(filepath.Join(parts...))
	return err == nil
}

func TestOnlyAShortFileNeedsTheNewVersion(t *testing.T) {
	record, _, _ := savedFixture(t)
	if record.Version != 1 {
		t.Error("version", record.Version)
	}
}

// The program is killed when the last file has come, but before that is saved.
// It is told until somebody has seen it, that one of them was short.
func TestKilledAfterAShortFile(t *testing.T) {
	to, when := t.TempDir(), partlyInfo(0).ModTime()
	for _, n := range []string{"a", "c"} {
		if err := os.Chtimes(write(t, []byte("text"), to, n), when, when); err != nil {
			t.Fatal(err)
		}
	}
	saved := []ResumeRecord{{
		Version: 2, Place: "here", To: to, At: 2, Got: 2, Half: "c.part", PartialProof: strings.Repeat("0", 64),
		Transfer: Transfer{ID: "x", Name: "a + 2", State: "failed", Error: errLost.Error(), Resume: true, Total: 8, Done: 6, Files: 1},
		Items:    []ResumeItem{{From: "/a", To: "a", Size: 4, ModTime: when}, {From: "/b", To: "b", ModTime: when, Short: true}, {From: "/c", To: "c", Size: 4, ModTime: when}},
	}}
	start := func() *Manager {
		b, err := json.Marshal(saved)
		if err != nil {
			t.Fatal(err)
		}
		var l []ResumeRecord
		if err := json.Unmarshal(b, &l); err != nil {
			t.Fatal(err)
		}
		m := piped(t, shelf{}.handlers())
		m.SaveResumes = func(l []ResumeRecord) error { saved = l; return nil }
		m.RestoreResumes(l)
		return m
	}
	// Nobody opens that server at first, and then the files are moved away.
	start().Close()
	for _, n := range []string{"a", "c"} {
		if err := os.Remove(filepath.Join(to, n)); err != nil {
			t.Fatal(err)
		}
	}
	start().Close()
	m := start()
	l := m.Transfers("t")
	if len(l) != 1 || l[0].State != "failed" || l[0].Resume || !strings.HasSuffix(l[0].Error, ": /b") || l[0].Files != 2 || l[0].Done != 8 {
		t.Fatalf("%+v", l)
	}
	if m.Resume("t", "x") == nil {
		t.Error("it went on with nothing")
	}
	m.Close()
	if len(saved) != 0 {
		t.Errorf("told again: %+v", saved)
	}
}
