package database

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"modernc.org/sqlite"
	"modernc.org/sqlite/vfs/xts"
)

// KeySize is the length of the key of an encrypted database.
const KeySize = xts.KeySize

const (
	maxConns = 4
	// Deleted data is overwritten, or it could still be read in the file.
	pragmas = "_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=secure_delete(1)&_txlock=immediate"
	plain   = pragmas + "&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)"
	// The encryption has no write-ahead log. Without one, only FULL is safe
	// when the power goes. Sorting that needs the disk is encrypted too.
	sealed = pragmas + "&_pragma=journal_mode(DELETE)&_pragma=synchronous(FULL)"
)

// source makes the connections. What it opens can be changed while the rest of
// the program holds the same sql.DB.
type source struct {
	path string

	mu    sync.RWMutex // held for writing while the file is replaced
	dsn   string
	vfs   string // "" without encryption
	close io.Closer
}

func (s *source) Driver() driver.Driver { return &sqlite.Driver{} }

func (s *source) Connect(context.Context) (driver.Conn, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.Driver().Open(s.dsn)
}

// use sets the key for connections that are made from now on.
func (s *source) use(key []byte) error {
	if key == nil {
		s.drop()
		s.dsn = fileURL(s.path, plain)
		return nil
	}
	name, c, err := xts.Register("", key)
	if err != nil {
		return err
	}
	s.drop()
	s.vfs, s.close, s.dsn = name, c, fileURL(s.path, sealed+"&vfs="+name)
	return nil
}

func (s *source) drop() {
	if s.close != nil {
		_ = s.close.Close()
	}
	s.vfs, s.close = "", nil
}

// Encrypted tells whether the file is.
func (db *DB) Encrypted() bool {
	db.src.mu.RLock()
	defer db.src.mu.RUnlock()
	return db.src.vfs != ""
}

// IsEncrypted looks at a file that is not open. One that is missing or empty is
// not encrypted.
func IsEncrypted(path string) (bool, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer f.Close()
	head := make([]byte, 16)
	switch _, err := io.ReadFull(f, head); {
	case errors.Is(err, io.EOF):
		return false, nil
	case err != nil:
		return false, err
	}
	return !bytes.Equal(head, []byte("SQLite format 3\x00")), nil
}

// Convert encrypts the database with key, or takes the encryption away when key
// is nil. It writes a new file, checks it, and only then lets it take the place
// of the old one, so an interruption leaves one that works. Others wait.
func (db *DB) Convert(ctx context.Context, key []byte) error {
	if db.Encrypted() == (key != nil) {
		return errors.New("the data is already as you want it")
	}
	next := db.Path + ".new"
	if err := os.Remove(next); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	defer os.Remove(next)
	// With one connection, which is held here, nobody else has one.
	db.SetMaxOpenConns(1)
	defer db.SetMaxOpenConns(maxConns)
	alone, stop := context.WithTimeout(ctx, 20*time.Second)
	defer stop() // one that needs a second connection to finish would wait for ever
	c, err := db.Conn(alone)
	if err != nil {
		return err
	}
	defer c.Close()
	for db.Stats().OpenConnections > 1 {
		select {
		case <-alone.Done():
			return alone.Err()
		case <-time.After(5 * time.Millisecond):
		}
	}
	// Made now, so that nothing can go wrong once the file is in its place.
	after := &source{path: db.Path}
	if err := after.use(key); err != nil {
		return err
	}
	defer after.drop() // empty when it has been taken over
	vfs := after.vfs
	if key == nil {
		if vfs = "unix"; runtime.GOOS == "windows" {
			vfs = "win32"
		}
	}
	f, err := os.OpenFile(next, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	f.Close()
	if _, err := c.ExecContext(ctx, "VACUUM INTO ?", fileURL(next, "vfs="+vfs)); err != nil {
		return fmt.Errorf("the new file could not be written: %w", err)
	}
	if err := same(ctx, c, next, key); err != nil {
		return err
	}
	// From here to the end nobody can connect, and it is not interrupted.
	db.src.mu.Lock()
	defer db.src.mu.Unlock()
	_ = c.Raw(func(any) error { return driver.ErrBadConn }) // closes it for good
	// What a closed database leaves beside it would be taken for a part of the
	// new one.
	for _, x := range []string{"-wal", "-shm", "-journal"} {
		if st, err := os.Stat(db.Path + x); err == nil {
			if x != "-shm" && st.Size() > 0 {
				return errors.New("the database is in use by another program")
			}
			if err := os.Remove(db.Path + x); err != nil {
				return err
			}
		}
	}
	if err := flush(next); err != nil {
		return err
	}
	if err := os.Rename(next, db.Path); err != nil {
		return err
	}
	db.src.drop()
	db.src.dsn, db.src.vfs, db.src.close = after.dsn, after.vfs, after.close
	after.vfs, after.close = "", nil
	return nil
}

// same checks that the new file can be read with the key and has everything.
func same(ctx context.Context, old *sql.Conn, path string, key []byte) error {
	src := &source{path: path}
	if err := src.use(key); err != nil {
		return err
	}
	defer src.drop()
	if key == nil { // or it would get a log beside it
		src.dsn = fileURL(path, pragmas)
	}
	db := sql.OpenDB(src)
	defer db.Close()
	var res string
	if err := db.QueryRowContext(ctx, "PRAGMA integrity_check(1)").Scan(&res); err != nil || res != "ok" {
		return fmt.Errorf("the new file is not right: %v %s", err, res)
	}
	rows, err := old.QueryContext(ctx, "SELECT name FROM sqlite_schema WHERE type='table'")
	if err != nil {
		return err
	}
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return err
		}
		names = append(names, n)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	ask := []string{"PRAGMA user_version"}
	for _, n := range names {
		ask = append(ask, `SELECT count(*) FROM "`+n+`"`)
	}
	for _, q := range ask {
		var a, b int64
		if err := errors.Join(old.QueryRowContext(ctx, q).Scan(&a), db.QueryRowContext(ctx, q).Scan(&b)); err != nil {
			return err
		}
		if a != b {
			return errors.New("the new file does not have everything")
		}
	}
	return nil
}

// ErrNotOurs means that a file is no database of GeekTerm.
var ErrNotOurs = errors.New("this is not a backup from GeekTerm")

// Look checks a file before it is used as the database: that all of it can be
// read with the key, that it is from GeekTerm, and not from a newer version. It
// does not change what is in it, but SQLite may write to it and beside it, so it
// must be a copy.
func Look(ctx context.Context, path string, key []byte) error {
	src := &source{path: path}
	if err := src.use(key); err != nil {
		return err
	}
	defer src.drop()
	db := &DB{DB: sql.OpenDB(src), Path: path, src: src}
	defer db.DB.Close()
	var res string
	if err := db.QueryRowContext(ctx, "PRAGMA integrity_check(1)").Scan(&res); err != nil {
		return fmt.Errorf("the backup is damaged, or the key does not fit: %w", err)
	}
	if res != "ok" {
		return fmt.Errorf("the backup is damaged: %s", res)
	}
	v, err := db.Version(ctx)
	if err != nil {
		return err
	}
	var n int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM sqlite_schema WHERE type='table' AND name IN ('sessions','folders','app_settings','audit_events')").Scan(&n); err != nil {
		return err
	}
	if v < 1 || n != 4 {
		return ErrNotOurs
	}
	// GeekTerm has none of these. They could change what is done with the data.
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM sqlite_schema WHERE type IN ('trigger','view')").Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return ErrNotOurs
	}
	names, err := fs.Glob(migrations, "migrations/*.sql")
	if err == nil && v > len(names) {
		err = fmt.Errorf("%w (schema %d, supported %d)", ErrNewerSchema, v, len(names))
	}
	return err
}

// Genuine refuses a database whose tables are not made as GeekTerm makes them. A
// default value or a foreign key can change the data later, behind the back of
// what was looked at. It must have been brought to this version.
func (db *DB) Genuine(ctx context.Context) error {
	dir, err := os.MkdirTemp("", "geekterm-schema-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	fresh, err := OpenWith(ctx, filepath.Join(dir, "x.db"), nil)
	if err != nil {
		return err
	}
	defer fresh.Close()
	want, err := fresh.schema(ctx)
	if err != nil {
		return err
	}
	have, err := db.schema(ctx)
	if err != nil {
		return err
	}
	if !slices.Equal(want, have) {
		return ErrNotOurs
	}
	return nil
}

func (db *DB) schema(ctx context.Context) (l []string, err error) {
	rows, err := db.QueryContext(ctx, "SELECT type, name, tbl_name, COALESCE(sql, '') FROM sqlite_schema")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var kind, name, table, text string
		if err := rows.Scan(&kind, &name, &table, &text); err != nil {
			return nil, err
		}
		// The ends of lines are those of the computer that GeekTerm was built on.
		l = append(l, strings.Join([]string{kind, name, table, strings.Join(strings.Fields(text), " ")}, "\x00"))
	}
	slices.Sort(l)
	return l, rows.Err()
}

func flush(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}

// RemoveCopies deletes the copies that were made before upgrades. They are not
// encrypted.
func (db *DB) RemoveCopies() (err error) {
	for _, p := range db.copies() {
		err = errors.Join(err, os.Remove(p))
	}
	return err
}
