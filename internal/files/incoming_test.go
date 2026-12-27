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
		delete(want, e.Name())
	}
	if len(want) > 0 || len(x.Saved) != 6 {
		t.Error("missing", want, x.Saved)
	}
	if up, _ := os.ReadDir(filepath.Dir(dir)); len(up) != 1 {
		t.Error("written outside the folder")
	}
}
