package cloud

import (
	"context"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

func TestPlaces(t *testing.T) {
	home := t.TempDir()
	mk := func(p ...string) string {
		d := filepath.Join(append([]string{home}, p...)...)
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
		return d
	}
	kinds := func(l []Place) (out []string) {
		for _, p := range l {
			out = append(out, p.Kind)
		}
		return
	}
	none := func(string) string { return "" }
	if l := places("darwin", home, none); len(l) != 0 {
		t.Fatal(l)
	}
	icloud := mk("Library", "Mobile Documents", "com~apple~CloudDocs")
	one := mk("Library", "CloudStorage", "OneDrive-Firm")
	mk("Library", "CloudStorage", "GoogleDrive-a@example.com", "Mit drev")
	mk("Library", "CloudStorage", "Box")
	if k := kinds(places("darwin", home, none)); !slices.Equal(k, []string{"icloud", "google", "onedrive"}) {
		t.Fatal(k)
	}
	where := func(p string) string { return in("darwin", home, p, none) }
	if where(filepath.Join(one, "not", "made")) == "" || where(filepath.Join(home, "Library", "CloudStorage", "Box", "x")) == "" {
		t.Fatal("not seen")
	}
	if where(filepath.Join(home, "Library", "Application Support")) != "" || where(filepath.Join(home, "Documents", "x")) != "" {
		t.Fatal("seen for nothing")
	}
	mk("Library", "Mobile Documents", "com~apple~CloudDocs", "Documents")
	if where(filepath.Join(home, "Documents", "x")) != "iCloud Drive" || where(icloud) == "" {
		t.Fatal("Documents in iCloud not seen")
	}
	w := t.TempDir()
	env := func(k string) string {
		return map[string]string{"OneDrive": filepath.Join(w, "OneDrive"), "OneDriveConsumer": filepath.Join(w, "OneDrive")}[k]
	}
	os.MkdirAll(filepath.Join(w, "OneDrive"), 0o700)
	os.MkdirAll(filepath.Join(w, "iCloudDrive"), 0o700)
	if k := kinds(places("windows", w, env)); !slices.Equal(k, []string{"onedrive", "icloud"}) {
		t.Fatal(k)
	}
}

// Many computers change things at random, with clocks that are wrong, and end
// up alike.
func TestMergeSettles(t *testing.T)                { settles(t, 500) }
func TestMergeSettlesWithWrongClocks(t *testing.T) { settles(t, 100*ahead) }

func settles(t *testing.T, apart int64) {
	type box struct {
		known map[string]Entry
		local map[string]json.RawMessage
		clock int64
	}
	for seed := range uint64(300) {
		r := rand.New(rand.NewPCG(seed, 1))
		var all []*box
		for i := range 4 {
			all = append(all, &box{map[string]Entry{}, map[string]json.RawMessage{}, 1000 + int64(i)*r.Int64N(apart)})
		}
		names := []string{"a", "b", "c", "d"}
		files := make([][]Record, 4)
		pass := func(i int) {
			b := all[i]
			var others []Record
			for _, f := range files {
				others = append(others, f...)
			}
			b.clock++
			for _, x := range Merge(b.known, b.local, others, names[i], b.clock, false, func(string, json.RawMessage, json.RawMessage) json.RawMessage { return nil }) {
				if x.Gone {
					delete(b.local, x.Key)
				} else {
					b.local[x.Key] = x.Value
				}
			}
			files[i] = nil
			for k, e := range b.known {
				e.Seen = b.local[k]
				b.known[k] = e
				files[i] = append(files[i], e.Record)
			}
		}
		for range 60 {
			i := r.IntN(4)
			key := names[r.IntN(4)]
			switch r.IntN(3) {
			case 0:
				b, _ := json.Marshal(r.IntN(1000))
				all[i].local[key] = b
			case 1:
				delete(all[i].local, key)
			default:
				pass(i)
			}
		}
		for range 3 {
			for i := range all {
				pass(i)
			}
		}
		for _, b := range all[1:] {
			x, _ := json.Marshal(all[0].local)
			y, _ := json.Marshal(b.local)
			if string(x) != string(y) {
				t.Fatal(seed, string(x), string(y))
			}
		}
	}
}

func TestFolder(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	const pw = "a long test password"
	if _, err := Join(ctx, dir, pw); !errors.Is(err, ErrNone) {
		t.Fatal(err)
	}
	f, err := Create(ctx, dir, pw)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Create(ctx, dir, pw); err == nil {
		t.Fatal("made twice")
	}
	if runtime.GOOS != "windows" {
		if st, _ := os.Stat(filepath.Join(f.Dir, KeyFile)); st.Mode().Perm() != 0o600 {
			t.Fatal(st.Mode())
		}
	}
	if err := f.Write(ctx, &File{Device: "a", Records: []Record{{Key: "k", Value: json.RawMessage("1"), At: 1, By: "a"}}}); err != nil {
		t.Fatal(err)
	}
	g, err := Join(ctx, f.Dir, pw) // the folder itself may be chosen too
	if err != nil {
		t.Fatal(err)
	}
	if l, news, err := g.Read(ctx); err != nil || !news || len(l) != 1 {
		t.Fatal(l, news, err)
	}
	if _, news, _ := g.Read(ctx); news {
		t.Fatal("nothing is new")
	}
	// Any change to the file is seen.
	p := filepath.Join(f.Dir, "a"+ext)
	whole, _ := os.ReadFile(p)
	for _, i := range []int{0, 10, 45, len(whole) / 2, len(whole) - 1} {
		x := slices.Clone(whole)
		x[i] ^= 1
		if _, err := f.open(x); err == nil {
			t.Fatal("accepted a change at", i)
		}
	}
	// Someone else starts again in the same folder.
	os.Remove(filepath.Join(f.Dir, KeyFile))
	if err := f.Write(ctx, &File{Device: "a"}); !errors.Is(err, ErrNone) {
		t.Fatal(err)
	}
	h, err := Create(ctx, dir, pw)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Check(ctx); !errors.Is(err, ErrAnother) {
		t.Fatal(err)
	}
	if _, _, err := h.Read(ctx); !errors.Is(err, ErrAnother) {
		t.Fatal(err)
	}
	// Only what belongs to it is removed.
	mine := filepath.Join(h.Dir, "holiday.jpg")
	os.WriteFile(mine, nil, 0o600)
	if err := h.Remove(ctx); err != nil {
		t.Fatal(err)
	}
	if l, _ := os.ReadDir(h.Dir); len(l) != 1 {
		t.Fatal(l)
	}
	// A file that is only in the cloud so far.
	os.WriteFile(filepath.Join(h.Dir, "."+KeyFile+".icloud"), nil, 0o600)
	if _, err := Join(ctx, dir, pw); !errors.Is(err, ErrFetch) {
		t.Fatal(err)
	}
	if _, err := Create(ctx, dir, pw); !errors.Is(err, ErrFetch) {
		t.Fatal(err)
	}
}

// A time that cannot be right does not win over a change here that is not sent.
func TestMergeWithAClockThatIsWrong(t *testing.T) {
	const now, year = int64(1_800_000_000_000), int64(365 * 24 * 3600 * 1000)
	none := func(string, json.RawMessage, json.RawMessage) json.RawMessage { return nil }
	js := func(s string) json.RawMessage { return json.RawMessage(s) }
	for _, c := range []struct {
		at   int64
		here string // "" is deleted
		want string
	}{
		{now + year, "2", "2"},
		{now + 60_000, "2", "3"}, // clocks are never quite alike
		{now + year, "", "3"},    // nothing is deleted for it
	} {
		known := map[string]Entry{"k": {Record{Key: "k", Value: js("1"), At: now - 1000, By: "a"}, js("1")}}
		local := map[string]json.RawMessage{}
		if c.here != "" {
			local["k"] = js(c.here)
		}
		theirs := Record{Key: "k", Value: js("3"), At: c.at, By: "a"}
		Merge(known, local, []Record{theirs}, "b", now, false, none)
		if e := known["k"]; string(e.Value) != c.want || e.At < c.at {
			t.Errorf("%+v: %+v", c, e)
		}
		// It does not win for ever: the next change does, on any computer.
		e := known["k"]
		e.Seen = e.Value
		known["k"] = e
		Merge(known, map[string]json.RawMessage{"k": js("4")}, []Record{theirs}, "b", now+1, false, none)
		if e := known["k"]; string(e.Value) != "4" || !e.newer(theirs) {
			t.Errorf("%+v: %+v", c, e)
		}
	}
}

// The password is lost. A new one can begin, and the old one can come back.
func TestSetAside(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	const pw = "a long test password"
	f, err := Create(ctx, dir, pw)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Write(ctx, &File{Device: "a", Name: "A"}); err != nil {
		t.Fatal(err)
	}
	mine := filepath.Join(f.Dir, "holiday.jpg")
	os.WriteFile(mine, []byte("x"), 0o600)
	damaged := "a" + aside + "20260102-150405.000"
	os.WriteFile(filepath.Join(f.Dir, damaged), []byte("x"), 0o600)
	to, err := SetAside(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{KeyFile, "a" + ext, damaged} {
		if _, err := os.Stat(filepath.Join(to, n)); err != nil {
			t.Error(err)
		}
	}
	if _, err := os.Stat(mine); err != nil {
		t.Error("something else was moved")
	}
	if err := f.Write(ctx, &File{Device: "a"}); !errors.Is(err, ErrNone) {
		t.Error(err)
	}
	if _, err := SetAside(ctx, dir); !errors.Is(err, ErrNone) {
		t.Error(err)
	}
	g, err := Create(ctx, dir, "another long password")
	if err != nil {
		t.Fatal(err)
	}
	if l, _, err := g.Read(ctx); err != nil || len(l) != 0 {
		t.Error(l, err)
	}
	if err := f.Check(ctx); !errors.Is(err, ErrAnother) {
		t.Error(err)
	}
	if old, err := Join(ctx, to, pw); err != nil {
		t.Error("the old one cannot be opened", err)
	} else if l, _, err := old.Read(ctx); err != nil || len(l) != 1 {
		t.Error(l, err)
	}
}

// Only what has been read, and is still that, is removed.
func TestForgetOnlyWhatWasRead(t *testing.T) {
	ctx := context.Background()
	f, err := Create(ctx, t.TempDir(), "a long test password")
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(f.Dir, "d.gtsync")
	write := func(name string) {
		if err := f.Write(ctx, &File{Device: "d", Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	write("one")
	if f.Forget("d") == nil {
		t.Error("removed without having been read")
	}
	f.Read(ctx)
	write("another")
	if f.Forget("d") == nil {
		t.Error("removed what came after")
	}
	f.Read(ctx)
	if err := f.Forget("d"); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(p); err == nil {
		t.Error("still there")
	}
}
