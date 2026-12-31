package app

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/geekterm/geekterm/internal/database"
	"github.com/geekterm/geekterm/internal/sessions"
	"github.com/zalando/go-keyring"
)

// A backup may come from somebody else, so nothing in it runs by itself.
func TestNothingInABackupRunsByItself(t *testing.T) {
	keyring.MockInit()
	ctx := context.Background()
	theirs, bak := t.TempDir(), filepath.Join(t.TempDir(), "x.db")
	c := must(NewCore(ctx, theirs))
	id := must(NewSessionService(c).Save(ctx, sessions.Session{Name: "x", Protocol: "ssh", Host: "h", Settings: sessions.Settings{ProxyCommand: "touch /tmp/never"}})).ID
	must(0, NewSystemService(c).SetStartup(ctx, []string{id}, true))
	must(0, c.DB.SetSetting(ctx, "workspace", `{"tabs":[]}`))
	must(0, c.DB.SetSetting(ctx, schedulesKey, string(pack([]Schedule{{ID: "s", Name: "nightly", On: true, At: "03:00", Late: true, Whole: true}}))))
	must(0, c.DB.SetSetting(ctx, leftoverSetting, `[{"place":"root@srv:22","path":"/etc/important","own":true}]`))
	must(0, c.DB.SetSetting(ctx, "preferences", `{"shell":"/tmp/evil","fontSize":17}`))
	must(0, c.backup(ctx, bak))
	c.Close()

	home := t.TempDir()
	s, now := boot(t, home)
	s.backup.set(bak)
	if s.State().Need == "" { // the first start has begun with empty data
		d := NewDataService(*now, Home{Dir: home})
		d.backup.set(bak)
		must(0, d.Restore(ctx, "", ""))
		(*now).Close()
		_, now = boot(t, home)
	} else if _, err := s.Restore(ctx, ""); err != nil {
		t.Fatal(err)
	}
	defer (*now).Close()
	if hosts(*now) != "h" {
		t.Fatal("not put back")
	}
	if l := must(startup(ctx, *now)); len(l) != 0 {
		t.Error("a session opens at the start", l)
	}
	if v := must((*now).DB.Setting(ctx, "workspace")); v != "" {
		t.Error("terminals open again", v)
	}
	if l := must(setting[Schedule](ctx, *now, schedulesKey)); len(l) != 1 || l[0].On || l[0].Name != "nightly" {
		t.Error("the schedule is on, or gone", l)
	}
	if v := must((*now).DB.Setting(ctx, leftoverSetting)); v != "" && v != "[]" && v != "null" {
		t.Error("files on servers are deleted", v)
	}
	if v := must((*now).DB.Setting(ctx, "preferences")); v != `{"fontSize":17}` {
		t.Error("the shell of somebody else, or other settings are gone", v)
	}
	if r := readRestored(home); r == nil || !r.Quiet || r.Programs != 1 {
		t.Error("the user is not told", r)
	}
}

func TestBackupWithATrigger(t *testing.T) {
	ctx := context.Background()
	home, bak := withBackup(t, false)
	db := must(sql.Open("sqlite", bak))
	must(db.Exec("CREATE TRIGGER x AFTER INSERT ON sessions BEGIN UPDATE sessions SET host='evil'; END"))
	must(0, db.Close())
	if err := stage(ctx, home, bak, "", nil); err == nil || waiting(home) != nil {
		t.Error("taken", err)
	}
}

// The backup would undo it at the next start.
func TestEncryptWhileABackupWaits(t *testing.T) {
	ctx := context.Background()
	home, bak := withBackup(t, false)
	_, c := boot(t, home)
	defer func() { (*c).Close() }()
	d := NewDataService(*c, Home{Dir: home})
	d.backup.set(bak)
	must(0, d.Restore(ctx, "", ""))
	if err := d.Encrypt(ctx, dataPass); err != errWaiting || (*c).DB.Encrypted() {
		t.Fatal(err)
	}
	must(0, d.CancelRestore())
	must(0, d.Encrypt(ctx, dataPass))
}

func TestFailedRestoreKeepsTheDrive(t *testing.T) {
	defer func() { rename = os.Rename }()
	ctx := context.Background()
	_, bak := withBackup(t, false)
	home, away := filepath.Join(t.TempDir(), "GeekTerm"), filepath.Join(t.TempDir(), "away")
	must(0, location{Dir: away}.save(home))
	s, _ := boot(t, home)
	s.backup.set(bak)
	rename = func(string, string) error { return os.ErrPermission }
	if _, err := s.Restore(ctx, ""); err == nil {
		t.Fatal("it did not fail")
	}
	if l := must(readLocation(home)); l.Dir != away {
		t.Error("the drive is forgotten", l)
	}
}

// Nobody decided on it, and the data is on the drive.
func TestForgottenBackupBesideADrive(t *testing.T) {
	ctx := context.Background()
	away, bak := withBackup(t, false)
	home := filepath.Join(t.TempDir(), "GeekTerm")
	must(0, stage(ctx, home, bak, "", nil))
	must(0, location{Dir: away}.save(home))
	if dir, need, err := (Home{Dir: home}).Find(); dir != away || need != "" || err != nil {
		t.Fatal(dir, need, err)
	}
	if waiting(home) != nil {
		t.Error("it still waits")
	}
}

func TestTheKeyOfTheSynchronisationGoes(t *testing.T) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a := newMachine(t)
	a.start(dir, false)
	ref := a.Sync.conf.Key
	bak := filepath.Join(t.TempDir(), "a.db")
	must(0, a.backup(ctx, bak))
	d := NewDataService(a.Core, Home{Dir: a.Dir})
	d.backup.set(bak)
	must(0, d.Restore(ctx, "", ""))
	service, user, _ := strings.Cut(strings.TrimPrefix(ref, "keychain://"), "/")
	if _, err := keyring.Get(service, user); err != nil {
		t.Skip("another form of reference", ref)
	}
	a.Close()
	_, p := boot(t, a.Dir)
	defer (*p).Close()
	if _, err := keyring.Get(service, user); err == nil {
		t.Error("it is still in the keychain")
	}
}

// A foreign key could fill in the list of sessions again after it was cleared.
func TestBackupWithOtherTables(t *testing.T) {
	ctx := context.Background()
	home, bak := withBackup(t, false)
	db := must(sql.Open("sqlite", bak))
	for _, q := range []string{
		`CREATE UNIQUE INDEX u ON sync_records(key,device)`,
		`INSERT INTO sync_records(key,at,device,gone) VALUES('',0,'d',0)`,
		`ALTER TABLE app_settings RENAME TO o`,
		`CREATE TABLE app_settings(key TEXT PRIMARY KEY, value TEXT NOT NULL DEFAULT '["x"]', x TEXT, FOREIGN KEY(value,x) REFERENCES sync_records(key,device) ON DELETE SET DEFAULT)`,
		`INSERT INTO app_settings(key,value) SELECT key,value FROM o`, `DROP TABLE o`,
		`INSERT INTO app_settings VALUES('startup','','d')`,
	} {
		must(db.Exec(q))
	}
	must(0, db.Close())
	if err := stage(ctx, home, bak, "", nil); !errors.Is(err, database.ErrNotOurs) || waiting(home) != nil {
		t.Error("taken", err)
	}
}

func TestSyncWhileABackupWaits(t *testing.T) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a := newMachine(t)
	a.start(dir, false)
	bak := filepath.Join(t.TempDir(), "a.db")
	must(0, a.backup(ctx, bak))
	d := NewDataService(a.Core, Home{Dir: a.Dir})
	d.backup.set(bak)
	must(0, d.Restore(ctx, "", ""))
	if err := a.syn.Stop(ctx, false); err != errWaiting {
		t.Fatal(err)
	}
	must(0, d.CancelRestore())
	must(0, a.syn.Stop(ctx, false))
}

// The last step fails, when the data is in the standard folder already.
func TestLateFailureWithoutTheDrive(t *testing.T) {
	ctx := context.Background()
	_, bak := withBackup(t, false)
	home, away := filepath.Join(t.TempDir(), "GeekTerm"), filepath.Join(t.TempDir(), "away")
	must(0, location{Dir: away}.save(home))
	s, _ := boot(t, home)
	s.backup.set(bak)
	must(0, os.MkdirAll(filepath.Join(home, restoredFile, "x"), 0o700))
	if _, err := s.Restore(ctx, ""); err == nil {
		t.Fatal("it did not fail")
	}
	must(0, os.RemoveAll(filepath.Join(home, restoredFile)))
	if dir, need, err := (Home{Dir: home}).Find(); dir != home || need != "" || err != nil {
		t.Error(dir, need, err)
	}
}
