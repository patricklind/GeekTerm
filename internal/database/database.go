// Package database owns the embedded SQLite file: opening, migrating,
// integrity checks and backup.
package database

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

//go:embed migrations/*.sql
var migrations embed.FS

// ErrNewerSchema means the file was written by a newer GeekTerm. Opening it
// anyway could silently drop data, so it is refused.
var ErrNewerSchema = errors.New("database was created by a newer version of GeekTerm")

type DB struct {
	*sql.DB
	Path string
	src  *source
}

func fileURL(path, query string) string {
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, "/") { // Windows drive letter
		p = "/" + p
	}
	u := url.URL{Scheme: "file", Path: p}
	u.RawQuery = query
	return u.String()
}

// Open opens path, creating it when absent, verifies it and migrates it.
// An existing database is copied aside before any migration runs.
func Open(ctx context.Context, path string) (*DB, error) { return OpenWith(ctx, path, nil) }

// OpenWith opens a database that is encrypted with key, or one that is not when
// key is nil.
func OpenWith(ctx context.Context, path string, key []byte) (*DB, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o700); err != nil {
		return nil, err
	}
	// Create with owner-only permissions before SQLite would use the umask.
	f, err := os.OpenFile(abs, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	f.Close()

	src := &source{path: abs}
	if err := src.use(key); err != nil {
		return nil, err
	}
	raw := sql.OpenDB(src)
	raw.SetMaxOpenConns(maxConns)
	db := &DB{DB: raw, Path: abs, src: src}
	if err := db.prepare(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("open database %s: %w", abs, err)
	}
	return db, nil
}

func (db *DB) prepare(ctx context.Context) error {
	if err := db.Check(ctx); err != nil {
		return err
	}
	if err := db.migrate(ctx); err != nil {
		return err
	}
	return db.tidy(ctx)
}

// Close also takes the key out of use.
func (db *DB) Close() error {
	err := db.DB.Close()
	db.src.mu.Lock()
	defer db.src.mu.Unlock()
	db.src.drop()
	return err
}

const (
	cleaned = "rests-cleaned" // the setting that says that old rests are gone
	keepOld = 30 * 24 * time.Hour
)

// tidy removes what is left of data that was deleted before the pages were
// overwritten, and copies that were made before old upgrades.
func (db *DB) tidy(ctx context.Context) error {
	if v, err := db.Setting(ctx, cleaned); err != nil {
		return err
	} else if v == "" {
		if err := db.SetSetting(ctx, cleaned, "1"); err != nil {
			return err
		}
		if _, err := db.ExecContext(ctx, "VACUUM"); err != nil {
			return err
		}
		if !db.Encrypted() { // the log still has the old pages
			if _, err := db.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
				return err
			}
		}
	}
	// The newest one is kept for a while, in case the upgrade was not as good
	// as it seemed.
	old := db.copies()
	for i, p := range old {
		if st, err := os.Stat(p); err == nil && (i < len(old)-1 || time.Since(st.ModTime()) > keepOld) {
			_ = os.Remove(p)
		}
	}
	return nil
}

// copies are those that migrate has made, the newest last.
func (db *DB) copies() []string {
	dir, name := filepath.Split(db.Path)
	list, _ := os.ReadDir(dir)
	var out []string
	for _, e := range list {
		if n := e.Name(); e.Type().IsRegular() && strings.HasPrefix(n, name+".pre-v") && strings.HasSuffix(n, ".bak") {
			out = append(out, filepath.Join(dir, n))
		}
	}
	when := func(p string) string {
		_, t, _ := strings.Cut(strings.TrimSuffix(filepath.Base(p)[len(name+".pre-v"):], ".bak"), "-")
		return t
	}
	sort.Slice(out, func(i, j int) bool { return when(out[i]) < when(out[j]) })
	return out
}

// Check runs SQLite's quick integrity check.
func (db *DB) Check(ctx context.Context) error {
	var res string
	if err := db.QueryRowContext(ctx, "PRAGMA quick_check(1)").Scan(&res); err != nil {
		return err
	}
	if res != "ok" {
		return fmt.Errorf("integrity check failed: %s", res)
	}
	return nil
}

func (db *DB) Version(ctx context.Context) (v int, err error) {
	err = db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v)
	return
}

func (db *DB) migrate(ctx context.Context) error {
	names, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(names)
	cur, err := db.Version(ctx)
	if err != nil {
		return err
	}
	if cur > len(names) {
		return fmt.Errorf("%w (schema %d, supported %d)", ErrNewerSchema, cur, len(names))
	}
	if cur == len(names) {
		return nil
	}
	if cur > 0 {
		if err := db.copyAside(ctx, len(names)); err != nil {
			return fmt.Errorf("backup before migration: %w", err)
		}
	}
	for i := cur; i < len(names); i++ {
		body, err := migrations.ReadFile(names[i])
		if err != nil {
			return err
		}
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, string(body)); err == nil {
			_, err = tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", i+1))
		}
		if err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %s: %w", names[i], err)
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// Copy keeps a copy beside the database, before something that changes much.
// It is removed like those that are made before an upgrade.
func (db *DB) Copy(ctx context.Context) error {
	v, err := db.Version(ctx)
	if err != nil {
		return err
	}
	return db.copyAside(ctx, v)
}

func (db *DB) copyAside(ctx context.Context, version int) error {
	name := fmt.Sprintf("%s.pre-v%d-%s", db.Path, version, time.Now().Format("20060102-150405"))
	err := db.Backup(ctx, name+".bak")
	for n := 2; errors.Is(err, fs.ErrExist) && n < 100; n++ { // more than one in a second
		err = db.Backup(ctx, fmt.Sprintf("%s-%d.bak", name, n))
	}
	return err
}

// Backup writes a consistent copy to dst. dst must not exist.
func (db *DB) Backup(ctx context.Context, dst string) error {
	// SQLite accepts an empty file and keeps its mode, so the copy is never
	// readable by others, not even while it is being written.
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	f.Close()
	if _, err := db.ExecContext(ctx, "VACUUM INTO ?", dst); err != nil {
		os.Remove(dst)
		return err
	}
	return nil
}

// Audit records a security-relevant event. Callers must not pass secrets.
func (db *DB) Audit(ctx context.Context, kind, detail string) error {
	_, err := db.ExecContext(ctx, "INSERT INTO audit_events(at,kind,detail) VALUES(?,?,?)", time.Now().Unix(), kind, detail)
	return err
}

func (db *DB) Setting(ctx context.Context, key string) (string, error) {
	var v string
	err := db.QueryRowContext(ctx, "SELECT value FROM app_settings WHERE key=?", key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

func (db *DB) SetSetting(ctx context.Context, key, value string) error {
	_, err := db.ExecContext(ctx, "INSERT INTO app_settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", key, value)
	return err
}
