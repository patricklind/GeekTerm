package files

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/modem"
)

func TestIncoming(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "in")
	os.Mkdir(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "a.cfg"), []byte("mine"), 0o600)
	x, err := NewIncoming(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer x.Close()
	take := func(name string, done bool) {
		s, err := x.Create(modem.Offer{Name: name, Time: time.Unix(1000, 0)})
		if err != nil {
			t.Fatal(name, err)
		}
		s.Write([]byte("new"))
		if err := s.Close(done); err != nil {
			t.Fatal(err)
		}
	}
	take("a.cfg", true)
	take(`../../up/b.txt`, true)
	take(`C:\flash\c.bin`, true)
	take("..", true)
	take("con", true)
	take(".zshenv", true)
	take("half.bin", false)
	want := map[string]string{"a.cfg": "mine", "a (2).cfg": "new", "b.txt": "new", "c.bin": "new", "_": "new", "_con": "new", "_.zshenv": "new"}
	list, _ := os.ReadDir(dir)
	for _, e := range list {
		b, _ := os.ReadFile(filepath.Join(dir, e.Name()))
		if w, ok := want[e.Name()]; !ok || w != string(b) {
			t.Errorf("%s: %q", e.Name(), b)
		}
		private(t, dir, e.Name())
		delete(want, e.Name())
	}
	if len(want) > 0 || len(x.Saved) != 6 {
		t.Error("missing", want, x.Saved)
	}
	if up, _ := os.ReadDir(filepath.Dir(dir)); len(up) != 1 {
		t.Error("written outside the folder")
	}
}

func TestIncomingStopsTooMuch(t *testing.T) {
	x, err := NewIncoming(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer x.Close()
	free := int64(-1)
	x.room = func(string) int64 { return free }
	block := make([]byte, 1<<20)
	send := func(size int64, blocks int) (int, error) {
		s, err := x.Create(modem.Offer{Name: "a.bin", Size: size})
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close(false)
		for n := range blocks {
			if _, err := s.Write(block); err != nil {
				return n, err
			}
		}
		return blocks, nil
	}
	if n, err := send(100, 5); err == nil || n > 1 {
		t.Errorf("a sender that said 100 bytes sent %d MB: %v", n, err)
	}
	if _, err := send(40<<20, 44); err != nil {
		t.Errorf("a file that grew a little was refused: %v", err)
	}
	if _, err := send(-1, 40); err != nil {
		t.Errorf("without a size and with nobody knowing the disk: %v", err)
	}
	free = keepFree - 1
	if n, err := send(-1, 40); err == nil || n != 0 {
		t.Errorf("a full disk took %d MB: %v", n, err)
	}
	if l := names(x.dir); len(l) != 0 {
		t.Error("something was left", l)
	}
	if room(t.TempDir()) <= 0 {
		t.Error("the room on this disk is not known")
	}
}
