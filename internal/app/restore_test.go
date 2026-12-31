package app

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/geekterm/geekterm/internal/credentials"
	"github.com/geekterm/geekterm/internal/sessions"
	"github.com/geekterm/geekterm/internal/vault"
	"github.com/zalando/go-keyring"
)

const dataPass = "a long test password"

func host(t *testing.T, c *Core, name string) string {
	t.Helper()
	return must(NewSessionService(c).Save(context.Background(), sessions.Session{Name: name, Protocol: "ssh", Host: name})).ID
}

func hosts(c *Core) string {
	rows := must(c.DB.Query("SELECT host FROM sessions ORDER BY host"))
	defer rows.Close()
	var l []string
	for rows.Next() {
		var h string
		must(0, rows.Scan(&h))
		l = append(l, h)
	}
	return strings.Join(l, ",")
}

// withBackup has one session that is in the backup and one that is not.
func withBackup(t *testing.T, sealed bool) (home, bak string) {
	t.Helper()
	keyring.MockInit()
	ctx := context.Background()
	home, bak = t.TempDir(), filepath.Join(t.TempDir(), "copy.db")
	c := must(NewCore(ctx, home))
	host(t, c, "old")
	if sealed {
		must(0, NewDataService(c, Home{Dir: home}).Encrypt(ctx, dataPass))
	}
	must(0, c.backup(ctx, bak))
	host(t, c, "since")
	c.Close()
	return
}

func content(dir string) map[string]string {
	out := map[string]string{}
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := os.ReadFile(p)
			out[p] = string(b)
		}
		return nil
	})
	return out
}

func TestRestore(t *testing.T) {
	for _, sealed := range []bool{false, true} {
		ctx := context.Background()
		home, bak := withBackup(t, sealed)
		before := content(filepath.Dir(bak))
		_, c := boot(t, home)
		d := NewDataService(*c, Home{Dir: home})
		if d.Restore(ctx, "", "") == nil {
			t.Fatal("nothing is chosen")
		}
		if x := must(lookAt(ctx, bak)); x.Encrypted != sealed || x.Password || x.Name != "copy.db" {
			t.Fatal(x)
		}
		d.backup.set(bak)
		must(0, d.Restore(ctx, "", ""))
		if st := must(d.State()); st.Ready == 0 || st.Restored != nil || hosts(*c) != "old,since" {
			t.Fatal("not only made ready", st)
		}
		must(0, d.CancelRestore())
		if st := must(d.State()); st.Ready != 0 || exists(filepath.Join(home, readyDir)) {
			t.Fatal("not cancelled", st)
		}
		must(0, d.Restore(ctx, "", ""))
		must(0, d.Restore(ctx, "", "")) // takes the place of the first
		host(t, *c, "last")
		(*c).Close()

		_, c = boot(t, home)
		d = NewDataService(*c, Home{Dir: home})
		st := must(d.State())
		if hosts(*c) != "old" || (*c).DB.Encrypted() != sealed || st.Ready != 0 || st.Restored == nil || st.Restored.Failed != "" || len(st.Kept) != 1 || st.Restored.Kept != st.Kept[0].Dir {
			t.Fatal(hosts(*c), st)
		}
		must(0, d.RestoreSeen())
		must(0, d.RestoreSeen())
		if must(d.State()).Restored != nil {
			t.Fatal("told again")
		}
		for p, b := range content(filepath.Dir(bak)) {
			if before[p] != b {
				t.Error("the backup was changed", p)
			}
		}
		// What was there is a backup too, with all that was done until the end.
		d.backup.set(filepath.Join(st.Kept[0].Dir, dbName))
		must(0, d.Restore(ctx, "", ""))
		(*c).Close()
		_, c = boot(t, home)
		if hosts(*c) != "last,old,since" {
			t.Fatal(hosts(*c))
		}
		d = NewDataService(*c, Home{Dir: home})
		for _, k := range must(d.State()).Kept {
			must(0, d.DeleteKept(ctx, k.Name))
		}
		must(0, d.DeleteKept(ctx, "..")) // is not one of them
		if len(must(d.State()).Kept) != 0 || !hasData(home) {
			t.Fatal("not deleted, or too much")
		}
		(*c).Close()
		_, c = boot(t, home) // its key is still in the keychain
		if *c == nil {
			t.Fatal("deleting the old data took the key")
		}
		(*c).Close()
	}
}

// Wherever it is interrupted, both sets are whole after the next start. An error
// leaves all as it was.
func TestRestoreInterrupted(t *testing.T) {
	defer func() { rename = os.Rename }()
	for _, crash := range []bool{true, false} {
		for _, empty := range []bool{false, true} {
			steps := 0
			for n := 1; ; n++ {
				ctx := context.Background()
				home, bak := withBackup(t, true)
				must(0, os.WriteFile(filepath.Join(home, dbName+"-journal"), nil, 0o600))
				old := map[string][]byte{}
				for _, f := range []string{dbName, vault.FileName} {
					old[f] = must(os.ReadFile(filepath.Join(home, f)))
				}
				if empty {
					must(0, plan{Empty: true}.ready(home, must(os.MkdirTemp(home, unready))))
				} else {
					must(0, stage(ctx, home, bak, dataPass, nil))
				}
				at, hit := 0, false
				rename = func(a, b string) error {
					if at++; at == n {
						hit = true
						if crash {
							panic("the power is gone")
						}
						return errors.New("no")
					}
					return os.Rename(a, b)
				}
				func() {
					defer func() { _ = recover() }()
					must(0, swap(home))
				}()
				rename = os.Rename
				if !hit {
					break
				}
				steps++
				must(0, swap(home))
				in := home
				if crash {
					in = keptIn(home)[0].Dir
				} else if r := readRestored(home); r == nil || r.Failed != "no" || len(keptIn(home)) != 0 {
					t.Fatal(n, r)
				}
				for f, b := range old {
					if !bytes.Equal(b, must(os.ReadFile(filepath.Join(in, f)))) {
						t.Fatal(n, f, "is not the old one")
					}
				}
				if exists(filepath.Join(home, readyDir)) {
					t.Fatal(n, "left")
				}
				if crash && empty {
					if hasData(home) || exists(filepath.Join(home, vault.FileName)) {
						t.Fatal(n, "not empty")
					}
					continue
				}
				_, c := boot(t, home)
				if *c == nil {
					t.Fatal(n, "does not open")
				}
				if want := map[bool]string{true: "old", false: "old,since"}[crash]; hosts(*c) != want {
					t.Fatal(n, hosts(*c))
				}
				(*c).Close()
			}
			if steps < 3 {
				t.Fatal("too few steps", steps)
			}
		}
	}
}

func TestRestoreChecksFirst(t *testing.T) {
	ctx := context.Background()
	home, bak := withBackup(t, true)
	dir := filepath.Dir(bak)
	c := must(NewCore(ctx, home))
	d := NewDataService(c, Home{Dir: home})
	quiet := func() (l []string) {
		list, _ := os.ReadDir(home)
		for _, e := range list {
			l = append(l, e.Name())
		}
		return
	}
	before := strings.Join(quiet(), " ")
	try := func(name, password, want string) {
		t.Helper()
		_, err := lookAt(ctx, filepath.Join(dir, name))
		if err == nil {
			d.backup.set(filepath.Join(dir, name))
			err = d.Restore(ctx, "", password)
		}
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Error(name, err)
		}
		if now := strings.Join(quiet(), " "); now != before {
			t.Error(name, "changed something:", now)
		}
	}
	put := func(name string, b []byte) { must(0, os.WriteFile(filepath.Join(dir, name), b, 0o600)) }
	whole, key := must(os.ReadFile(bak)), must(os.ReadFile(filepath.Join(dir, "copy.key")))

	try("copy.db", "the wrong password", "password")
	try("copy.key", "", "the key to a backup")
	put("nokey.db", whole)
	try("nokey.db", "", "nokey.key")
	put("empty.db", nil)
	try("empty.db", "", "not a backup")
	put("half.db", whole[:len(whole)/2/4096*4096])
	put("half.key", key)
	try("half.db", "", "damaged")
	other := vault.Keeper{Dir: dir, File: "other.key", Chain: credentials.Keychain{}}
	if _, _, err := other.Make(dataPass); err != nil {
		t.Fatal(err)
	}
	put("other.db", whole)
	try("other.db", dataPass, "does not fit")

	make := func(name string, sql_ ...string) {
		db := must(sql.Open("sqlite", filepath.Join(dir, name)))
		for _, q := range sql_ {
			must(db.Exec(q))
		}
		must(0, db.Close())
	}
	make("foreign.db", "CREATE TABLE x(y)")
	try("foreign.db", "", "not a backup")
	plain, plainBak := withBackup(t, false)
	_ = plain
	put("newer.db", must(os.ReadFile(plainBak)))
	make("newer.db", "PRAGMA user_version=9999")
	try("newer.db", "", "newer version")
	d.backup.set(c.DB.Path)
	if err := d.Restore(ctx, "", ""); err == nil {
		t.Error("the data in use")
	}
	c.Close()
}

func TestRestoreAsksForTheLock(t *testing.T) {
	ctx := context.Background()
	home, bak := withBackup(t, false)
	c := must(NewCore(ctx, home))
	defer c.Close()
	y, d := NewSystemService(c), NewDataService(c, Home{Dir: home})
	must(0, y.SetLock(ctx, "", "secret lock", 0))
	d.backup.set(bak)
	for _, p := range []string{"", "wrong"} {
		if d.Restore(ctx, p, "") == nil {
			t.Error("the lock was not asked for")
		}
	}
	must(0, y.LockNow())
	if d.Restore(ctx, "secret lock", "") == nil || d.CancelRestore() == nil || d.DeleteKept(ctx, "") == nil || d.RestoreSeen() == nil {
		t.Error("while it is locked")
	}
	must(0, y.Unlock(ctx, "secret lock"))
	must(0, d.Restore(ctx, "secret lock", ""))
}

// A lock in the backup counts.
func TestRestoredLock(t *testing.T) {
	ctx := context.Background()
	keyring.MockInit()
	home, bak := t.TempDir(), filepath.Join(t.TempDir(), "b.db")
	c := must(NewCore(ctx, home))
	must(0, NewSystemService(c).SetLock(ctx, "", "secret lock", 0))
	must(0, c.backup(ctx, bak))
	c.Close()
	s, p := boot(t, t.TempDir())
	s.backup.set(bak)
	if r, err := s.Restore(ctx, ""); err != nil || r.Need != "" || !(*p).Locked() {
		t.Fatal(r, err)
	}
	if _, err := s.Restore(ctx, ""); err == nil {
		t.Error("restored while it is locked")
	}
	if _, err := s.Empty(ctx); err == nil {
		t.Error("emptied while it is locked")
	}
	(*p).Close()
}

// Old data that is put back deletes nothing on the other computers and undoes
// nothing there, and what was deleted since is there again.
func TestRestoreAndSync(t *testing.T) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a, b := newMachine(t), newMachine(t)
	x := a.add(sessions.Session{Name: "x", Host: "one"})
	gone := a.add(sessions.Session{Name: "gone", Host: "h"})
	a.start(dir, false)
	b.start(dir, true)
	a.sync()
	bak := filepath.Join(t.TempDir(), "b.db")
	must(0, a.backup(ctx, bak))
	mine := a.add(sessions.Session{Name: "of a", Host: "h"})
	must(0, a.ss.Delete(ctx, []string{gone.ID}))
	a.sync()
	b.sync()
	e := b.get(x.ID)
	e.Host = "two"
	b.add(*e)
	theirs := b.add(sessions.Session{Name: "of b", Host: "h"})
	b.sync()
	a.sync()
	if b.get(gone.ID) != nil {
		t.Fatal("not deleted")
	}

	d := NewDataService(a.Core, Home{Dir: a.Dir})
	d.backup.set(bak)
	must(0, d.Restore(ctx, "", ""))
	a.Close()
	_, p := boot(t, a.Dir)
	t.Cleanup(func() { (*p).Close() })
	r := &machine{*p, t, NewSessionService(*p), NewSystemService(*p), NewSyncService(*p)}
	if r.syn.State().On || !readRestored(a.Dir).Sync {
		t.Fatal("it is on, or the user is not told")
	}
	if r.get(gone.ID) == nil || r.get(mine.ID) != nil {
		t.Fatal("not the backup")
	}
	b.sync()
	if b.get(mine.ID) == nil || b.get(theirs.ID) == nil {
		t.Fatal("deleted on the other computer before it is on")
	}
	r.start(dir, true)
	rounds(3, r, b)
	for _, m := range []*machine{r, b} {
		if m.get(mine.ID) == nil || m.get(theirs.ID) == nil {
			t.Error("deleted by old data")
		}
		if s := m.get(x.ID); s == nil || s.Host != "two" {
			t.Error("a newer change was undone", s)
		}
		if m.get(gone.ID) == nil {
			t.Error("what was put back went away again")
		}
		if l := m.syn.State().Others; len(l) != 1 {
			t.Error("the file from before is taken for a computer", l)
		}
	}
}

func TestShutOut(t *testing.T) {
	ctx := context.Background()
	home, bak := withBackup(t, true)
	db := filepath.Join(home, dbName)
	whole := must(os.ReadFile(db))

	// Damaged: it says so in the window, at every start, and nothing is changed.
	must(0, os.WriteFile(db, whole[:len(whole)/2/4096*4096], 0o600))
	s, c := boot(t, home)
	if st := s.State(); st.Need != needRepair || st.Problem == "" || *c != nil {
		t.Fatal(st)
	}
	if _, err := s.Again(ctx); err == nil {
		t.Fatal("still damaged")
	}
	must(0, os.WriteFile(db, whole, 0o600))
	if r, err := s.Again(ctx); err != nil || r.Need != "" || hosts(*c) != "old,since" {
		t.Fatal(r, err)
	}
	(*c).Close()

	// A new computer, where nobody knows the password: empty data, and the old is kept.
	keyring.MockInit()
	s, c = boot(t, home)
	if s.State().Need != needKey {
		t.Fatal(s.State())
	}
	if r, err := s.Empty(ctx); err != nil || r.Need != "" || hosts(*c) != "" || (*c).DB.Encrypted() {
		t.Fatal(r, err)
	}
	st := must(NewDataService(*c, Home{Dir: home}).State())
	if st.Restored == nil || !st.Restored.Empty || len(st.Kept) != 1 {
		t.Fatal(st)
	}
	// Encrypting deletes only what can be read by all.
	must(0, NewDataService(*c, Home{Dir: home}).Encrypt(ctx, "another long password"))
	(*c).Close()
	if got := must(os.ReadFile(filepath.Join(st.Kept[0].Dir, dbName))); !bytes.Equal(got, whole) {
		t.Fatal("the old data is not as it was")
	}

	// The key file is gone. The password turns up, and the backup is put back.
	must(0, os.Remove(filepath.Join(home, vault.FileName)))
	s, c = boot(t, home)
	if st := s.State(); st.Need != needRepair || !strings.Contains(st.Problem, vault.FileName) {
		t.Fatal(st)
	}
	s.backup.set(bak)
	if _, err := s.Restore(ctx, ""); !errors.Is(err, vault.ErrNoKey) || !must(lookAt(ctx, bak)).Password {
		t.Fatal(err)
	}
	if _, err := s.Restore(ctx, "wrong password"); err == nil || len(keptIn(home)) != 1 {
		t.Fatal("changed before it was checked", err)
	}
	if r, err := s.Restore(ctx, dataPass); err != nil || r.Need != "" || hosts(*c) != "old" || len(keptIn(home)) != 2 {
		t.Fatal(r, err)
	}
	(*c).Close()
}

// Without the drive, the backup goes to the standard folder.
func TestRestoreWithoutTheDrive(t *testing.T) {
	ctx := context.Background()
	_, bak := withBackup(t, false)
	home := filepath.Join(t.TempDir(), "GeekTerm")
	must(0, location{Dir: filepath.Join(t.TempDir(), "away")}.save(home))
	s, c := boot(t, home)
	if s.State().Need != needDrive {
		t.Fatal(s.State())
	}
	if _, err := s.Empty(ctx); err == nil {
		t.Fatal("the data may only be away")
	}
	s.backup.set(bak)
	if r, err := s.Restore(ctx, ""); err != nil || r.Need != "" || (*c).Dir != home || hosts(*c) != "old" {
		t.Fatal(r, err)
	}
	if must(NewDataService(*c, Home{Dir: home}).State()).Restored.Kept != "" {
		t.Error("there was nothing to keep")
	}
	(*c).Close()
	if _, c = boot(t, home); *c == nil {
		t.Fatal("not found again")
	}
	(*c).Close()
}
