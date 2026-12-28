package database

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func newKey() []byte { k := make([]byte, KeySize); rand.Read(k); return k }

// holds tells whether a text is in any of the files beside the database.
func holds(t *testing.T, path, text string) (in []string) {
	t.Helper()
	list, _ := filepath.Glob(filepath.Join(filepath.Dir(path), "*"))
	for _, f := range list {
		if b, err := os.ReadFile(f); err == nil && bytes.Contains(b, []byte(text)) {
			in = append(in, filepath.Base(f))
		}
	}
	return in
}

func TestConvert(t *testing.T) {
	ctx, path, key := context.Background(), filepath.Join(t.TempDir(), "g.db"), newKey()
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("MARKER ", 5000)
	if err := db.SetSetting(ctx, "x", long); err != nil {
		t.Fatal(err)
	}
	if on, _ := IsEncrypted(path); on || db.Encrypted() || holds(t, path, "MARKER") == nil {
		t.Fatal("should be readable")
	}
	// Others go on reading and writing while it happens.
	var wg sync.WaitGroup
	stop := make(chan struct{})
	for i := range 6 {
		wg.Go(func() {
			for n := 0; ; n++ {
				select {
				case <-stop:
					return
				default:
				}
				k := fmt.Sprint("w", i)
				if err := db.SetSetting(ctx, k, fmt.Sprint(n)); err != nil {
					t.Error(err)
					return
				}
				if v, err := db.Setting(ctx, k); err != nil || v != fmt.Sprint(n) {
					t.Error(v, n, err)
					return
				}
			}
		})
	}
	time.Sleep(30 * time.Millisecond)
	for range 3 {
		if err := db.Convert(ctx, key); err != nil {
			t.Fatal(err)
		}
		if in := holds(t, path, "MARKER"); in != nil || !db.Encrypted() {
			t.Fatal("still readable in", in)
		}
		if db.Convert(ctx, key) == nil {
			t.Fatal("twice")
		}
		time.Sleep(20 * time.Millisecond)
		if err := db.Convert(ctx, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Convert(ctx, key); err != nil {
		t.Fatal(err)
	}
	close(stop)
	wg.Wait()
	if v, _ := db.Setting(ctx, "x"); v != long {
		t.Fatal("lost")
	}
	db.Close()

	if on, err := IsEncrypted(path); !on || err != nil {
		t.Fatal(on, err)
	}
	before, _ := os.ReadFile(path)
	if _, err := Open(ctx, path); err == nil {
		t.Fatal("opened without the key")
	}
	if _, err := OpenWith(ctx, path, newKey()); err == nil {
		t.Fatal("opened with another key")
	}
	if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
		t.Fatal("a wrong key changed the file")
	}
	db, err = OpenWith(ctx, path, key)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if v, _ := db.Setting(ctx, "x"); v != long {
		t.Fatal("lost")
	}
	bak := path + ".copy"
	if err := db.Backup(ctx, bak); err != nil {
		t.Fatal(err)
	}
	if in := holds(t, path, "MARKER"); in != nil {
		t.Fatal("readable in", in)
	}
	st, _ := os.Stat(path)
	if st.Mode().Perm()&0o077 != 0 {
		t.Log("mode", st.Mode()) // Windows has no such modes
	}
}

func TestConvertGivesUp(t *testing.T) {
	ctx, path := context.Background(), filepath.Join(t.TempDir(), "g.db")
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.SetSetting(ctx, "x", "1"); err != nil {
		t.Fatal(err)
	}
	c, _ := db.Conn(ctx) // someone who does not finish
	short, stop := context.WithTimeout(ctx, 100*time.Millisecond)
	defer stop()
	if db.Convert(short, newKey()) == nil {
		t.Fatal("did not wait")
	}
	c.Close()
	if v, err := db.Setting(ctx, "x"); v != "1" || err != nil || db.Encrypted() {
		t.Fatal(v, err)
	}
	if _, err := os.Stat(path + ".new"); err == nil {
		t.Fatal("left a file")
	}
}

func TestDeletedIsGone(t *testing.T) {
	ctx, path := context.Background(), filepath.Join(t.TempDir(), "g.db")
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := db.SetSetting(ctx, "pad", strings.Repeat("MARKER ", 5000)); err != nil {
			t.Fatal(err)
		}
		if err := db.SetSetting(ctx, "pad", ""); err != nil {
			t.Fatal(err)
		}
	}
	// As an older version left it.
	if _, err := db.Exec("PRAGMA secure_delete=0; INSERT INTO app_settings VALUES('old','" + strings.Repeat("BEFORE ", 5000) + "'); DELETE FROM app_settings WHERE key IN ('old','rests-cleaned')"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if in := holds(t, path, "MARKER"); in != nil {
		t.Fatal(in)
	}
	if holds(t, path, "BEFORE") == nil {
		t.Fatal("the test shows nothing")
	}
	db, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if in := holds(t, path, "BEFORE"); in != nil {
		t.Fatal(in)
	}
}

func TestOldCopies(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	path := filepath.Join(dir, "g.db")
	put := func(name string, age time.Duration) {
		p := filepath.Join(dir, name)
		os.WriteFile(p, []byte("x"), 0o600)
		os.Chtimes(p, time.Now().Add(-age), time.Now().Add(-age))
	}
	left := func() string { l, _ := filepath.Glob(filepath.Join(dir, "*.bak")); return fmt.Sprint(len(l)) }
	put("g.db.pre-v10-20260101-000000.bak", time.Hour)
	put("g.db.pre-v9-20260102-000000.bak", time.Hour) // the newest by its date
	put("mine.bak", 90*24*time.Hour)
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	if _, err := os.Stat(filepath.Join(dir, "g.db.pre-v9-20260102-000000.bak")); err != nil || left() != "2" {
		t.Fatal(err, left())
	}
	put("g.db.pre-v9-20260102-000000.bak", 31*24*time.Hour)
	if db, err = Open(ctx, path); err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := os.Stat(filepath.Join(dir, "mine.bak")); err != nil || left() != "1" {
		t.Fatal("not only its own", err, left())
	}
}

func TestTwoCopiesAtOnce(t *testing.T) {
	db, err := Open(context.Background(), filepath.Join(t.TempDir(), "g.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for range 3 {
		if err := db.Copy(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if l := db.copies(); len(l) != 3 {
		t.Fatal(l)
	}
}
