package files

import (
	"bytes"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// partly is a server with one file that ends elsewhere than its size says.
type partly struct {
	data []byte
	size int64
	most int // bytes in one answer
}

func (s partly) Fileread(*sftp.Request) (io.ReaderAt, error) { return s, nil }

func (s partly) ReadAt(b []byte, at int64) (int, error) {
	if at >= int64(len(s.data)) {
		return 0, io.EOF
	}
	return copy(b[:min(len(b), s.most)], s.data[at:]), nil
}

func (s partly) Filelist(*sftp.Request) (sftp.ListerAt, error) { return s, nil }

func (s partly) ListAt(l []os.FileInfo, at int64) (int, error) {
	if at > 0 {
		return 0, io.EOF
	}
	l[0] = partlyInfo(s.size)
	return 1, io.EOF
}

type partlyInfo int64

func (i partlyInfo) Name() string     { return "fw.bin" }
func (i partlyInfo) Size() int64      { return int64(i) }
func (partlyInfo) Mode() os.FileMode  { return 0o644 }
func (partlyInfo) ModTime() time.Time { return time.Unix(1700000000, 0) }
func (partlyInfo) IsDir() bool        { return false }
func (partlyInfo) Sys() any           { return nil }

// A file that is not whole is never reported as done, and never gets its name.
func TestDownloadThatEndsEarly(t *testing.T) {
	data := make([]byte, 1<<20)
	rand.Read(data)
	for name, x := range map[string]struct {
		s     partly
		state string
	}{
		"whole":         {partly{data, int64(len(data)), 32 << 10}, "done"},
		"grown":         {partly{data, int64(len(data)) - 100, 32 << 10}, "done"},
		"ends early":    {partly{data[:len(data)/4], int64(len(data)), 32 << 10}, "failed"},
		"short answers": {partly{data, int64(len(data)), 10_000}, "done"},
		"empty":         {partly{nil, 0, 32 << 10}, "done"},
		"no size":       {partly{data, 0, 32 << 10}, "done"},
	} {
		t.Run(name, func(t *testing.T) {
			a, z := net.Pipe()
			defer a.Close()
			defer z.Close()
			go sftp.NewRequestServer(z, sftp.Handlers{FileGet: x.s, FileList: x.s}).Serve()
			c, err := sftp.NewClientPipe(a, a)
			if err != nil {
				t.Fatal(err)
			}
			ch := &channel{c: c}
			ch.once.Do(func() {})
			m := &Manager{Client: func(string) (*ssh.Client, error) { return nil, nil }, open: map[string]*channel{"t": ch}}
			to := t.TempDir()
			if err := m.Download("t", "/", []string{"fw.bin"}, to); err != nil {
				t.Fatal(err)
			}
			var got Transfer
			for end := time.Now().Add(15 * time.Second); got.State == "" || !ended(got.State); time.Sleep(2 * time.Millisecond) {
				if time.Now().After(end) {
					t.Fatal("not finished")
				}
				if l := m.Transfers("t"); len(l) > 0 {
					got = l[len(l)-1]
				}
			}
			b, _ := os.ReadFile(filepath.Join(to, "fw.bin"))
			if got.State != x.state {
				t.Errorf("%s: %s", got.State, got.Error)
			}
			if got.State == "done" && !bytes.Equal(b, x.s.data) {
				t.Errorf("done with %d of %d bytes", len(b), len(x.s.data))
			}
			if got.State == "failed" && len(names(to)) != 0 {
				t.Error("something is left", names(to))
			}
		})
	}
}

// growing is a log that gets longer right after its end was met.
type growing struct {
	data []byte
	mu   sync.Mutex
	end  int
}

func (g *growing) ReadAt(b []byte, at int64) (int, error) {
	time.Sleep(time.Duration(at/pullSize%7) * time.Millisecond / 4) // out of order
	g.mu.Lock()
	defer g.mu.Unlock()
	n := 0
	for n < len(b) { // as sftp.File does
		if int(at)+n >= g.end {
			return n, io.EOF
		}
		k := copy(b[n:], g.data[int(at)+n:g.end])
		if n += k; n < len(b) {
			g.end = len(g.data)
		}
	}
	return n, nil
}

func TestPullLeavesNoHole(t *testing.T) {
	data := make([]byte, 3<<20+123)
	rand.Read(data)
	for _, end := range []int{len(data), 200_100, 2 << 20, 0} {
		for _, at := range []int{0, 1, 100_000} {
			if at > end {
				continue
			}
			var got bytes.Buffer
			n, err := pull(&got, &growing{data: data, end: end}, int64(at), int64(end))
			if err != nil || n != int64(got.Len()) || got.Len() < end-at || !bytes.HasPrefix(data[at:], got.Bytes()) {
				t.Errorf("from %d of %d: %d bytes, %v", at, end, n, err)
			}
		}
	}
	full := errors.New("full")
	if n, err := pull(failing{full}, bytes.NewReader(data), 0, int64(len(data))); n != 0 || err != full {
		t.Error(n, err)
	}
}

type failing struct{ err error }

func (f failing) Write([]byte) (int, error) { return 0, f.err }
