package files

import (
	"bytes"
	"crypto/rand"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/testssh"
	"github.com/pkg/sftp"
)

// atFirst calls do when the first piece of a file arrives. The sender is then
// only a little ahead, as nothing is answered before do has returned.
type atFirst struct {
	sftp.FileWriter
	do func()
}

func (s atFirst) Filewrite(r *sftp.Request) (io.WriterAt, error) {
	w, err := s.FileWriter.Filewrite(r)
	return atFirstFile{w, s.do}, err
}

type atFirstFile struct {
	io.WriterAt
	do func()
}

func (f atFirstFile) WriteAt(b []byte, at int64) (int, error) {
	f.do()
	return f.WriterAt.WriteAt(b, at)
}

// What is reported as sent is what the file was, and nothing else takes the
// place of the one on the server.
func TestUploadOfAFileThatChanges(t *testing.T) {
	data := make([]byte, 6<<20)
	rand.Read(data)
	more := []byte("and one more line")
	for name, x := range map[string]struct {
		change func(name string) error
		why    string // "" when it is sent
		want   []byte
	}{
		"shorter": {func(n string) error { return os.Truncate(n, 3<<20) }, "the file became shorter while it was sent", nil},
		"emptied": {func(n string) error { return os.Truncate(n, 0) }, "the file became shorter while it was sent", nil},
		"other content": {func(n string) error {
			f, err := os.OpenFile(n, os.O_RDWR, 0)
			if err != nil {
				return err
			}
			defer f.Close()
			_, err = f.WriteAt([]byte("changed"), 10) // of the piece that has just been sent
			return err
		}, "the file changed while it was sent; send it again", nil},
		"longer": {func(n string) error {
			f, err := os.OpenFile(n, os.O_WRONLY|os.O_APPEND, 0)
			if err != nil {
				return err
			}
			defer f.Close()
			_, err = f.Write(more)
			return err
		}, "", append(bytes.Clone(data), more...)},
		"only touched": {func(string) error { return nil }, "", data},
	} {
		for _, replace := range []bool{false, true} {
			t.Run(name+map[bool]string{true: " replacing"}[replace], func(t *testing.T) {
				from := write(t, data, t.TempDir(), "f")
				h := sftp.InMemHandler()
				var once sync.Once
				put := h.FilePut
				h.FilePut = atFirst{put, func() {
					once.Do(func() {
						if err := x.change(from); err != nil {
							t.Error(err)
						}
						later := time.Now().Add(time.Hour)
						_ = os.Chtimes(from, later, later)
					})
				}}
				m := piped(t, h)
				c := m.open["t"].c
				if replace {
					f, err := c.Create("/f")
					if err != nil {
						t.Fatal(err)
					}
					// Not through the hook, which is for the upload.
					w, err := put.Filewrite(&sftp.Request{Method: "Put", Filepath: "/f", Flags: 2})
					if err != nil {
						t.Fatal(err)
					}
					if _, err := w.WriteAt([]byte("old"), 0); err != nil {
						t.Fatal(err)
					}
					f.Close()
				}
				if err := m.Upload("t", "/", m.Pick([]string{from}), replace); err != nil {
					t.Fatal(err)
				}
				got := finished(t, m)
				var there []string
				l, _ := c.ReadDir("/")
				for _, i := range l {
					there = append(there, i.Name())
				}
				var body []byte
				if f, err := c.Open("/f"); err == nil {
					body, _ = io.ReadAll(f)
					f.Close()
				}
				if x.why == "" {
					if got.State != "done" || !bytes.Equal(body, x.want) || len(there) != 1 {
						t.Errorf("%s: %s; %d bytes, %v", got.State, got.Error, len(body), there)
					}
					return
				}
				if got.State != "failed" || got.Resume || !strings.HasSuffix(got.Error, x.why) {
					t.Errorf("%+v", got)
				}
				if replace && (string(body) != "old" || len(there) != 1) || !replace && len(there) != 0 {
					t.Errorf("the server has %v, %d bytes", there, len(body))
				}
			})
		}
	}
}

// Where the file itself must be written, the reason says what is left of it.
func TestUploadThatShrinksIntoALink(t *testing.T) {
	b := start2(t, testssh.Options{})
	write(t, []byte("old"), b.far, "real")
	if err := os.Symlink("real", filepath.Join(b.far, "f")); err != nil {
		t.Skip(err)
	}
	from := write(t, make([]byte, 64<<20), b.near, "f")
	if err := b.Upload("t", b.dir, b.Pick([]string{from}), true); err != nil {
		t.Fatal(err)
	}
	for {
		i, err := os.Stat(filepath.Join(b.far, "real"))
		if err == nil && i.Size() > 3 {
			break
		}
	}
	if err := os.Truncate(from, 0); err != nil {
		t.Fatal(err)
	}
	if x := b.last(t); x.State != "failed" || !strings.Contains(x.Error, "the file on the server is incomplete now: the file ") {
		t.Errorf("%+v", x)
	}
}

// sending uploads a new file, and calls change when its first piece arrives.
func sending(t *testing.T, from string, change func()) (Transfer, []byte) {
	t.Helper()
	h := sftp.InMemHandler()
	var once sync.Once
	h.FilePut = atFirst{h.FilePut, func() { once.Do(change) }}
	m := piped(t, h)
	c := m.open["t"].c
	if err := m.Upload("t", "/", m.Pick([]string{from}), false); err != nil {
		t.Fatal(err)
	}
	x := finished(t, m)
	f, err := c.Open("/f")
	if err != nil {
		return x, nil
	}
	defer f.Close()
	body, _ := io.ReadAll(f)
	return x, body
}

// Some disks keep times of two seconds, so a file that has just been written
// can change without a new time.
func TestUploadOfAFileWhoseTimeStands(t *testing.T) {
	data := make([]byte, 6<<20)
	rand.Read(data)
	from := write(t, data, t.TempDir(), "f")
	was := time.Now().Truncate(2 * time.Second)
	if err := os.Chtimes(from, was, was); err != nil {
		t.Fatal(err)
	}
	x, body := sending(t, from, func() {
		f, err := os.OpenFile(from, os.O_RDWR, 0)
		if err != nil {
			t.Error(err)
			return
		}
		defer f.Close()
		_, _ = f.WriteAt([]byte("changed"), 10)
		_, _ = f.WriteAt([]byte("changed"), 5<<20)
		_ = os.Chtimes(from, was, was)
	})
	if x.State != "failed" || !strings.HasSuffix(x.Error, errOther.Error()) || body != nil {
		t.Errorf("%+v, %d bytes", x, len(body))
	}
}

// A program that saves by a rename leaves the file that is being sent as it
// was. What arrives is all of one version, the one from the start.
func TestUploadOfAFileThatIsReplaced(t *testing.T) {
	data := make([]byte, 6<<20)
	rand.Read(data)
	from := write(t, data, t.TempDir(), "f")
	var not error
	x, body := sending(t, from, func() {
		not = errors.Join(os.WriteFile(from+".new", []byte("another version"), 0o644), os.Rename(from+".new", from))
	})
	if not != nil {
		t.Skip("an open file cannot be replaced here:", not)
	}
	if x.State != "done" || !bytes.Equal(body, data) {
		t.Errorf("%+v, %d bytes", x, len(body))
	}
}
