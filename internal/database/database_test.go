package database

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestOpenMigrateBackupReopen(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "Application Support æ?#%") // hostile path characters
	if runtime.GOOS == "windows" {
		dir = filepath.Join(t.TempDir(), "Application Support")
	}
	p := filepath.Join(dir, "g.db")
	db, err := Open(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(p)
	if err != nil || st.Size() == 0 {
		t.Fatalf("database not at the requested path: %v", err)
	}
	if runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", st.Mode())
	}
	if err := db.SetSetting(ctx, "k", "v"); err != nil {
		t.Fatal(err)
	}
	bak := filepath.Join(dir, "b.db")
	if err := db.Backup(ctx, bak); err != nil {
		t.Fatal(err)
	}
	if err := db.Backup(ctx, bak); err == nil {
		t.Fatal("backup overwrote an existing file")
	}
	db.Close()
	b, err := Open(ctx, bak)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if v, _ := b.Setting(ctx, "k"); v != "v" {
		t.Fatalf("restored setting = %q", v)
	}
}

func TestRefusesNewerSchemaAndCorruptFile(t *testing.T) {
	ctx := context.Background()
	p := filepath.Join(t.TempDir(), "g.db")
	db, err := Open(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	db.Exec("PRAGMA user_version = 999")
	db.Close()
	if _, err := Open(ctx, p); !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("got %v", err)
	}
	c := filepath.Join(t.TempDir(), "c.db")
	os.WriteFile(c, []byte("this is not a database, not even close to one"), 0o600)
	if _, err := Open(ctx, c); err == nil {
		t.Fatal("opened a corrupt file")
	}
}

// A database from an older version keeps what is in it, and a copy is made first.
func TestUpgrade(t *testing.T) {
	ctx := context.Background()
	p := filepath.Join(t.TempDir(), "g.db")
	db, err := Open(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("DROP TABLE configs; DROP TABLE sync_records; PRAGMA user_version = 1; INSERT INTO app_settings VALUES('k','kept')"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if db, err = Open(ctx, p); err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if v, _ := db.Setting(ctx, "k"); v != "kept" {
		t.Error(v)
	}
	if _, err := db.Exec("SELECT data FROM configs"); err != nil {
		t.Error(err)
	}
	if l, _ := filepath.Glob(p + ".pre-v*.bak"); len(l) != 1 {
		t.Error(l)
	}
}
