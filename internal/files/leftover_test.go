package files

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// givenUp is an upload of f that lost its connection. The next terminal is t2.
func givenUp(t *testing.T, replace bool) (*bench, Transfer) {
	t.Helper()
	b, all := places(t)
	body := make([]byte, 64<<20)
	rand.Read(body)
	if replace {
		write(t, []byte("old"), b.far, "f")
	}
	if err := b.Upload("t", b.dir, b.Pick([]string{write(t, body, b.near, "f")}), replace); err != nil {
		t.Fatal(err)
	}
	b.cut(t, all["t"], "t", 4<<20)
	x := b.ends(t, "t2")
	b.released(t)
	if !x.Resume || len(names(b.far)) == 0 {
		t.Fatalf("%+v %v", x, names(b.far))
	}
	return b, x
}

// released waits until the server has closed the files of the connection that was
// lost. Windows neither moves nor removes one that is open.
func (b *bench) released(t *testing.T) {
	t.Helper()
	for _, n := range names(b.far) {
		p, err := filepath.Join(b.far, n), error(nil)
		for end := time.Now().Add(time.Minute); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			if err = os.Rename(p, p+".moved"); err == nil {
				err = os.Rename(p+".moved", p)
				break
			}
		}
		if err != nil {
			t.Fatal(err)
		}
	}
}

func (b *bench) list(t *testing.T, term string) []string {
	t.Helper()
	l, err := b.List(context.Background(), term, b.dir)
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, e := range l.Entries {
		out = append(out, e.Name)
	}
	return out
}

func TestGivenUpUploadIsRemoved(t *testing.T) {
	for _, replace := range []bool{false, true} {
		want := []string(nil)
		if replace {
			want = []string{"f"}
		}
		check := func(b *bench, when string) {
			t.Helper()
			if n := names(b.far); !slices.Equal(n, want) || replace && read(t, b.far, "f") != "old" {
				t.Errorf("replace %v, %s: %v", replace, when, n)
			}
			if len(b.Left) != 0 {
				t.Errorf("replace %v, %s: still remembered %+v", replace, when, b.Left)
			}
		}
		b, _ := givenUp(t, replace)
		b.list(t, "t2")
		if n := names(b.far); slices.Equal(n, want) {
			t.Error("removed while it could go on")
		}
		b.Clear("t2")
		check(b, "cleared")

		b, _ = givenUp(t, replace)
		b.list(t, "t2")
		b.Close()
		check(b, "quit with a connection")

		// Without one it is remembered until the program runs again.
		b, _ = givenUp(t, replace)
		var saved []byte
		b.Keep = func(l []Leftover) { saved, _ = json.Marshal(l) }
		b.Close()
		if n := names(b.far); slices.Equal(n, want) {
			t.Error("how?")
		}
		next := &bench{far: b.far, near: b.near, dir: b.dir, Manager: &Manager{Client: b.Client, Place: b.Place, Keep: b.Keep}}
		if err := json.Unmarshal(saved, &next.Left); err != nil || len(next.Left) != 1 {
			t.Fatalf("%v %s", err, saved)
		}
		if n := next.list(t, "t2"); len(n) != len(want) {
			t.Error("shown", n)
		}
		check(next, "next time")
		if string(saved) != "[]" {
			t.Errorf("%s", saved)
		}
	}
}

func TestLeftoverElsewhereStays(t *testing.T) {
	b, _ := givenUp(t, false)
	place := b.Place
	b.Place = func(string) string { return "another" }
	b.Clear("t2")
	b.list(t, "t3")
	if len(names(b.far)) != 1 || len(b.Left) != 1 {
		t.Error("removed through another server", names(b.far), b.Left)
	}
	b.Place = place
}

// What is there now may be somebody else's, or whole.
func TestOnlyOurPartIsRemoved(t *testing.T) {
	for how, change := range map[string]func(b *bench, far, near string){
		"other content": func(b *bench, far, near string) { write(t, make([]byte, 8<<20), far) },
		"shorter": func(b *bench, far, near string) {
			os.Truncate(far, 1<<20)
		},
		"longer": func(b *bench, far, near string) { os.Truncate(far, 65<<20) },
		"whole":  func(b *bench, far, near string) { write(t, []byte(read(t, near)), far) },
		"our file has changed": func(b *bench, far, near string) {
			later := time.Now().Add(time.Hour)
			os.Chtimes(near, later, later)
		},
		"our file is gone": func(b *bench, far, near string) { os.Remove(near) },
		"a folder":         func(b *bench, far, near string) { os.Remove(far); os.Mkdir(far, 0o755) },
		"a link":           func(b *bench, far, near string) { os.Rename(far, far+"2"); os.Symlink(far+"2", far) },
	} {
		b, _ := givenUp(t, false)
		change(b, filepath.Join(b.far, "f"), filepath.Join(b.near, "f"))
		if _, err := os.Lstat(filepath.Join(b.far, "f")); err != nil {
			t.Log(how, "cannot be made here:", err)
			continue
		}
		b.list(t, "t2")
		b.Clear("t2")
		if !slices.Contains(names(b.far), "f") {
			t.Error(how, "was removed")
		}
		if len(b.Left) != 0 {
			t.Error(how, "is still remembered")
		}
	}
	// Pieces of the end that never arrived do not make it another file.
	b, _ := givenUp(t, false)
	f, _ := os.OpenFile(filepath.Join(b.far, "f"), os.O_RDWR, 0)
	i, _ := f.Stat()
	f.Truncate(i.Size() + 100<<10)
	f.Close()
	b.list(t, "t2")
	b.Clear("t2")
	if n := names(b.far); len(n) != 0 {
		t.Error("with holes", n)
	}
}

// A file that is being sent must not be taken for a leftover.
func TestLeftoverWaitsForUploads(t *testing.T) {
	b, _ := givenUp(t, false)
	b.list(t, "t2")
	b.list(t, "t3")
	if err := b.Upload("t3", b.dir, b.Pick([]string{write(t, make([]byte, 128<<20), b.near, "g")}), false); err != nil {
		t.Fatal(err)
	}
	for l := b.Transfers("t3"); l[len(l)-1].Done == 0; l = b.Transfers("t3") {
	}
	b.Clear("t2")
	busy := !ended(b.Transfers("t3")[0].State)
	if n := names(b.far); busy && !slices.Contains(n, "f") {
		t.Error("removed during an upload")
	}
	if x := b.ends(t, "t3"); x.State != "done" {
		t.Fatalf("%+v", x)
	}
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end) && slices.Contains(names(b.far), "f"); time.Sleep(5 * time.Millisecond) {
	}
	if n := names(b.far); strings.Join(n, " ") != "g" {
		t.Error("afterwards", n)
	}
}
