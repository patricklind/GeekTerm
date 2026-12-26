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

	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrations embed.FS

// ErrNewerSchema means the file was written by a newer GeekTerm. Opening it
// anyway could silently drop data, so it is refused.
var ErrNewerSchema = errors.New("database was created by a newer version of GeekTerm")

type DB struct {
	*sql.DB
	Path string
}

func dsn(path string) string {
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, "/") { // Windows drive letter
		p = "/" + p
	}
	u := url.URL{Scheme: "file", Path: p}
	u.RawQuery = "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(1)&_txlock=immediate"
	return u.String()
}

// Open opens path, creating it when absent, verifies it and migrates it.
// An existing database is copied aside before any migration runs.
func Open(ctx context.Context, path string) (*DB, error) {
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

	raw, err := sql.Open("sqlite", dsn(abs))
	if err != nil {
		return nil, err
	}
	raw.SetMaxOpenConns(4)
	db := &DB{DB: raw, Path: abs}
	if err := db.prepare(ctx); err != nil {
		raw.Close()
		return nil, fmt.Errorf("open database %s: %w", abs, err)
	}
	return db, nil
}

func (db *DB) prepare(ctx context.Context) error {
	if err := db.Check(ctx); err != nil {
		return err
	}
	return db.migrate(ctx)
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
		dst := fmt.Sprintf("%s.pre-v%d-%s.bak", db.Path, len(names), time.Now().Format("20060102-150405"))
		if err := db.Backup(ctx, dst); err != nil {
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
