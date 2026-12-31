package files

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/geekterm/geekterm/internal/testssh"
	"github.com/pkg/sftp"
)

// endless answers every question for more of a folder with more of it.
func endless(c io.ReadWriteCloser, closes bool) {
	str := func(s string) []byte { return append(binary.BigEndian.AppendUint32(nil, uint32(len(s))), s...) }
	send := func(kind byte, body ...[]byte) {
		b := append([]byte{kind}, bytes.Join(body, nil)...)
		c.Write(append(binary.BigEndian.AppendUint32(nil, uint32(len(b))), b...))
	}
	var names []byte
	for range 500 {
		names = append(append(append(names, str("file")...), str("-rw-r--r-- file")...), 0, 0, 0, 0)
	}
	for {
		head := make([]byte, 4)
		if _, err := io.ReadFull(c, head); err != nil {
			return
		}
		b := make([]byte, binary.BigEndian.Uint32(head))
		if _, err := io.ReadFull(c, b); err != nil {
			return
		}
		switch b[0] {
		case 1:
			send(2, []byte{0, 0, 0, 3})
		case 11:
			send(102, b[1:5], str("h"))
		case 12:
			send(packetName, b[1:5], []byte{0, 0, 1, 244}, names)
		case 4:
			if !closes {
				continue
			}
			fallthrough
		default:
			send(101, b[1:5], []byte{0, 0, 0, 0}, str(""), str(""))
		}
	}
}

func TestEndlessFolder(t *testing.T) {
	was := maxNames
	maxNames = 1 << 20
	defer func() { maxNames = was }()
	for _, closes := range []bool{true, false} {
		a, b := net.Pipe()
		go endless(b, closes)
		n := &nameMeter{r: a}
		c, err := sftp.NewClientPipe(n, a)
		if err != nil {
			t.Fatal(err)
		}
		m := &Manager{Limit: 300 * time.Millisecond}
		m.names.Store(c, n)
		if l, err := m.readDir(context.Background(), c, "/x"); !errors.Is(err, errManyNames) || l != nil {
			t.Fatal(closes, len(l), err)
		}
		n.mu.Lock()
		if len(n.limit) != 0 {
			t.Error(closes, "it still takes a share")
		}
		n.mu.Unlock()
		gone := make(chan bool)
		go func() { c.Wait(); close(gone) }()
		select {
		case <-gone:
			if closes {
				t.Error("a server that answers was given up")
			}
		case <-time.After(time.Second):
			if !closes {
				t.Error("what has come is still held")
			}
		}
		for end := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
			n.mu.Lock()
			left := len(n.limit)
			n.mu.Unlock()
			if left == 0 {
				break
			}
			if time.Now().After(end) {
				t.Fatal(closes, "it is still being read")
			}
		}
		a.Close()
	}
}

// Both ways to list a folder go through the limit.
func TestFolderWithTooMany(t *testing.T) {
	b := start2(t, testssh.Options{})
	for i := range 200 {
		write(t, nil, b.far, "many", fmt.Sprint(i))
	}
	was := maxNames
	maxNames = 10_000
	defer func() { maxNames = was }()
	if _, err := b.List(context.Background(), "t", b.dir+"/many"); !errors.Is(err, errManyNames) {
		t.Error(err)
	}
	b.Download("t", b.dir, []string{"many"}, b.near)
	if x := b.last(t); x.State != "failed" || !strings.Contains(x.Error, errManyNames.Error()) {
		t.Errorf("%+v", x)
	}
	if _, err := b.List(context.Background(), "t", b.dir); err != nil {
		t.Error("the connection was given up:", err)
	}
	if err := b.Delete(context.Background(), "t", b.dir, []string{"many"}); !errors.Is(err, errManyNames) {
		t.Error(err)
	}
	b.client.Close()
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		n := 0
		b.names.Range(func(any, any) bool { n++; return true })
		if n == 0 {
			break
		}
		if time.Now().After(end) {
			t.Fatal(n, "are kept")
		}
	}
}

// Packets may be split anywhere, and only lists count.
func TestNamesAreCounted(t *testing.T) {
	list := append([]byte{0, 0, 0, 37, packetName, 0, 0, 0, 9, 0, 0, 0, 2}, make([]byte, 28)...) // two files
	lies := []byte{0, 0, 0, 10, packetName, 0, 0, 0, 9, 255, 255, 255, 255, 7}
	short := []byte{0, 0, 0, 3, packetName, 1, 2, 0, 0, 0, 0, 0, 0, 0, 1, 103}
	in := slices.Concat([]byte{0, 0, 0, 3, 103, 9, 9}, list, lies, short, []byte{0, 0, 0, 2, 105, 7})
	want := int64(2*costOfName + costOfByte*(28+1+2))
	for name, r := range map[string]io.Reader{"whole": bytes.NewReader(in), "split": iotest.OneByteReader(bytes.NewReader(in))} {
		x := &budget{left: 1000, stop: func(error) { t.Error("stopped") }}
		n := &nameMeter{r: r, limit: map[*budget]bool{x: true}}
		if out, err := io.ReadAll(n); err != nil || !bytes.Equal(out, in) || 1000-x.left != want {
			t.Error(name, len(out), err, 1000-x.left, want)
		}
	}
	x, y := &budget{left: 100}, &budget{left: 100}
	(&nameMeter{limit: map[*budget]bool{x: true, y: true}}).charge(100)
	if x.left != 50 || y.left != 50 {
		t.Error("two lists do not share:", x.left, y.left)
	}
}

// What is fetched may hold secrets, such as the configuration of a switch.
func TestDownloadsArePrivate(t *testing.T) {
	b := start2(t, testssh.Options{})
	write(t, []byte("x"), b.far, "d", "f")
	b.Download("t", b.dir, []string{"d"}, b.near)
	b.last(t)
	private(t, b.near, "d")
	private(t, b.near, "d", "f")
}

// private checks that others on the computer cannot open what was received.
func private(t *testing.T, parts ...string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		return // permissions follow the folder there
	}
	if i, err := os.Stat(filepath.Join(parts...)); err != nil || i.Mode().Perm()&0o077 != 0 {
		t.Error(filepath.Join(parts...), i, err)
	}
}
