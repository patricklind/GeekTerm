package files

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// notSampled is a place in a file of this size that no sample looks at.
func notSampled(t *testing.T, size int64) int64 {
	t.Helper()
	l := sampleOffsets(size)
	for i := range l[:len(l)-1] {
		if at := l[i] + 32<<10; at < l[i+1] {
			return at
		}
	}
	t.Fatal("the samples cover everything")
	return 0
}

// A change between the samples of the local part is found, the changed file is
// left alone, and the download is whole all the same.
func TestChangeBetweenSamples(t *testing.T) {
	data := make([]byte, 96<<20)
	rand.Read(data)
	b, all := places(t)
	write(t, data, b.far, "big.bin")
	if err := b.Download("t", b.dir, []string{"big.bin"}, b.near); err != nil {
		t.Fatal(err)
	}
	b.cut(t, all["t"], "t", 8<<20)
	x := b.ends(t, "t2")
	half := filepath.Join(b.near, "big.bin.part")
	was, err := os.ReadFile(half)
	if err != nil {
		t.Fatal(err)
	}
	was[notSampled(t, int64(len(was)))] ^= 0xff
	if err := os.WriteFile(half, was, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := b.Resume("t2", x.ID); err != nil {
		t.Fatal(err)
	}
	if x = b.ends(t, "t2"); x.State != "done" {
		t.Fatalf("%+v", x)
	}
	if got, _ := os.ReadFile(filepath.Join(b.near, "big.bin")); !bytes.Equal(got, data) {
		t.Error("the download is not what the server has")
	}
	if got, _ := os.ReadFile(half); !bytes.Equal(got, was) {
		t.Error("the file that was changed by somebody is gone")
	}
}

// killed starts a download and gives the last record that was saved while it
// ran, with the files as they were then, as a killed program leaves them.
func killed(t *testing.T, data []byte) (ResumeRecord, string, *bench) {
	t.Helper()
	was := checkpointEvery
	checkpointEvery = time.Millisecond
	t.Cleanup(func() { checkpointEvery = was })
	b, _ := places(t)
	write(t, []byte("small"), b.far, "tree", "a")
	write(t, data, b.far, "tree", "b.bin")
	write(t, []byte("last"), b.far, "tree", "c")
	left := t.TempDir()
	var mu sync.Mutex
	var saved *ResumeRecord
	b.SaveResumes = func(l []ResumeRecord) error {
		mu.Lock()
		defer mu.Unlock()
		if saved != nil || len(l) != 1 || l[0].Got < 4<<20 || l[0].Transfer.State != "failed" || l[0].Items[l[0].At].Size != int64(len(data)) {
			return nil
		}
		text, err := json.Marshal(l[0])
		if err != nil {
			return err
		}
		saved = &ResumeRecord{}
		if err := json.Unmarshal(text, saved); err != nil {
			return err
		}
		return os.CopyFS(left, os.DirFS(b.near))
	}
	if err := b.Download("t", b.dir, []string{"tree"}, b.near); err != nil {
		t.Fatal(err)
	}
	if x := b.ends(t, "t"); x.State != "done" {
		t.Fatalf("%+v", x)
	}
	mu.Lock()
	defer mu.Unlock()
	if saved == nil {
		t.Fatal("nothing was saved while it ran")
	}
	saved.To = left
	return *saved, left, b
}

func TestGoOnAfterBeingKilled(t *testing.T) {
	data := make([]byte, 64<<20)
	rand.Read(data)
	r, left, b := killed(t, data)
	if i, err := os.Stat(filepath.Join(left, r.Half)); err != nil || i.Size() < r.Got {
		t.Fatalf("less on the disk than was noted: %v %v", i, err)
	}
	m := &Manager{Client: b.Client, Place: b.Place}
	defer m.Close()
	m.RestoreResumes([]ResumeRecord{r})
	l := m.Transfers("t2")
	if len(l) != 1 || !l[0].Resume || l[0].Done < r.Got {
		t.Fatalf("%+v", l)
	}
	if err := m.Resume("t2", l[0].ID); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(20 * time.Second); !ended(m.Transfers("t2")[0].State) && time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
	}
	x := m.Transfers("t2")[0]
	if x.State != "done" || x.Files != 3 || x.Done != x.Total {
		t.Errorf("%+v", x)
	}
	for n, want := range map[string]string{"a": "small", "b.bin": string(data), "c": "last"} {
		if got, err := os.ReadFile(filepath.Join(left, "tree", n)); err != nil || string(got) != want {
			t.Errorf("%s is not what the server has: %v", n, err)
		}
	}
	if l := names(filepath.Join(left, "tree")); len(l) != 3 {
		t.Error(l)
	}
}

// More was done than was noted: one file is whole and has its name, and so has
// the next, and the last is begun. Nothing is fetched twice, and no beginning
// is left under the name of a file.
func TestKilledFurtherThanNoted(t *testing.T) {
	data := make([]byte, 32<<20)
	rand.Read(data)
	r, left, b := killed(t, data)
	at := func(n string) string { return filepath.Join(left, "tree", n) }
	if filepath.Base(r.Half) != "b.bin.part" {
		t.Fatal(r.Half)
	}
	whole := func(i int, text []byte) {
		if err := os.WriteFile(filepath.Join(left, r.Items[i].To), text, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(filepath.Join(left, r.Items[i].To), r.Items[i].ModTime, r.Items[i].ModTime); err != nil {
			t.Fatal(err)
		}
	}
	os.Remove(filepath.Join(left, r.Half))
	whole(r.At, data)
	m := &Manager{Client: b.Client, Place: b.Place}
	defer m.Close()
	m.RestoreResumes([]ResumeRecord{r})
	l := m.Transfers("t2")
	if len(l) != 1 || l[0].Files != r.Transfer.Files+1 || l[0].Done != l[0].Total-4 {
		t.Fatalf("%+v", l)
	}
	if err := m.Resume("t2", l[0].ID); err != nil {
		t.Fatal(err)
	}
	if x := over(m); x.State != "done" || x.Files != 3 || x.Done != x.Total {
		t.Errorf("%+v", x)
	}
	if l := names(filepath.Join(left, "tree")); len(l) != 3 {
		t.Error(l)
	}
	if got, _ := os.ReadFile(at("c")); string(got) != "last" {
		t.Errorf("%q", got)
	}
	// When all of them are there, it had ended.
	m2 := &Manager{Client: b.Client, Place: b.Place}
	defer m2.Close()
	whole(3, []byte("last"))
	m2.RestoreResumes([]ResumeRecord{r})
	if l := m2.Transfers("t2"); len(l) != 0 {
		t.Errorf("%+v", l)
	}
}

func over(m *Manager) Transfer {
	for end := time.Now().Add(20 * time.Second); !ended(m.Transfers("t2")[0].State) && time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
	}
	return m.Transfers("t2")[0]
}

// Somebody wrote in the part that nobody had noted. That file is never cut,
// changed or removed, and the download is whole all the same.
func TestKilledAndEdited(t *testing.T) {
	data := make([]byte, 32<<20)
	rand.Read(data)
	r, left, b := killed(t, data)
	half := filepath.Join(left, r.Half)
	mine := append(bytes.Clone(data[:r.Got+100]), "my note"...)
	if err := os.WriteFile(half, mine, 0o600); err != nil {
		t.Fatal(err)
	}
	kept := func() {
		t.Helper()
		if got, _ := os.ReadFile(half); !bytes.Equal(got, mine) {
			t.Error("the file was changed")
		}
	}
	m := &Manager{Client: b.Client, Place: b.Place}
	defer m.Close()
	m.RestoreResumes([]ResumeRecord{r})
	l := m.Transfers("t2")
	if len(l) != 1 {
		t.Fatalf("%+v", l)
	}
	kept()
	if err := m.Resume("t2", l[0].ID); err != nil {
		t.Fatal(err)
	}
	if x := over(m); x.State != "done" || x.Done != x.Total {
		t.Errorf("%+v", x)
	}
	kept()
	if got, _ := os.ReadFile(filepath.Join(left, "tree", "b.bin")); !bytes.Equal(got, data) {
		t.Error("the download is not what the server has")
	}
	m = &Manager{Place: func(string) string { return "here" }}
	defer m.Close()
	m.RestoreResumes([]ResumeRecord{r})
	m.Transfers("t2")
	m.Clear("t2")
	kept()
}

// A record from before every byte was summed: a changed file is not removed.
func TestClearLeavesAChangedPartial(t *testing.T) {
	data := make([]byte, 32<<20)
	r, left, _ := killed(t, data)
	r.WholeProof = ""
	half := filepath.Join(left, r.Half)
	if err := os.Truncate(half, r.Got); err != nil {
		t.Fatal(err)
	}
	m := &Manager{Place: func(string) string { return "here" }}
	defer m.Close()
	m.RestoreResumes([]ResumeRecord{r})
	if l := m.Transfers("t2"); len(l) != 1 {
		t.Fatalf("%+v", l)
	}
	mine := bytes.Repeat([]byte("mine"), int(r.Got)/4)
	if err := os.WriteFile(half, mine, 0o600); err != nil {
		t.Fatal(err)
	}
	m.Clear("t2")
	if got, _ := os.ReadFile(half); !bytes.Equal(got, mine) {
		t.Error("the file of somebody else was removed")
	}
}

// Once it is noted, a transfer is in every list that is saved until it ends.
func TestNotedUntilItEnds(t *testing.T) {
	was := checkpointEvery
	checkpointEvery = time.Millisecond
	t.Cleanup(func() { checkpointEvery = was })
	b, all := places(t)
	for i := range 60 { // each of them is noted many times, which a slow computer must keep up with
		write(t, bytes.Repeat([]byte{byte(i)}, 2000), b.far, "many", fmt.Sprint("f", i))
	}
	big := make([]byte, 64<<20)
	rand.Read(big)
	write(t, big, b.far, "many", "z")
	var mu sync.Mutex
	noted, lost := 0, 0
	b.SaveResumes = func(l []ResumeRecord) error {
		mu.Lock()
		defer mu.Unlock()
		if len(l) == 1 {
			noted++
		} else if l := append(b.Transfers("t"), b.Transfers("t2")...); noted > 0 && len(l) == 1 && !ended(l[0].State) {
			lost++
		}
		return nil
	}
	if err := b.Download("t", b.dir, []string{"many"}, b.near); err != nil {
		t.Fatal(err)
	}
	b.cut(t, all["t"], "t", 8<<20)
	x := b.ends(t, "t2")
	mu.Lock()
	if !x.Resume || noted < 2 || lost > 0 {
		t.Errorf("%d times noted, %d times not: %+v", noted, lost, x)
	}
	mu.Unlock()
	if err := b.Resume("t2", x.ID); err != nil {
		t.Fatal(err)
	}
	if x = b.ends(t, "t2"); x.State != "done" || x.Files != 61 {
		t.Errorf("%+v", x)
	}
	mu.Lock()
	defer mu.Unlock()
	if lost > 0 {
		t.Error("it was forgotten while it ran", lost)
	}
}

// A file that somebody else put there is neither cut nor offered.
func TestKilledAndReplaced(t *testing.T) {
	data := make([]byte, 32<<20)
	r, left, _ := killed(t, data)
	other := strings.Repeat("other ", 2<<20)
	if err := os.WriteFile(filepath.Join(left, r.Half), []byte(other), 0o600); err != nil {
		t.Fatal(err)
	}
	m := &Manager{Place: func(string) string { return "here" }}
	defer m.Close()
	m.RestoreResumes([]ResumeRecord{r})
	if l := m.Transfers("t2"); len(l) != 0 {
		t.Errorf("%+v", l)
	}
	if got, _ := os.ReadFile(filepath.Join(left, r.Half)); string(got) != other {
		t.Error("the file of somebody else was changed")
	}
}
