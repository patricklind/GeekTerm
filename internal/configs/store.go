package configs

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/geekterm/geekterm/internal/credentials"
	"github.com/geekterm/geekterm/internal/database"
	"github.com/zalando/go-keyring"
)

// Vault keeps the key; it is the keychain of the operating system.
type Vault interface {
	Store(value string) (string, error)
	Resolve(ctx context.Context, ref string) (*credentials.Secret, error)
}

// Store keeps the versions of each device.
type Store struct {
	DB    *database.DB
	Vault Vault

	mu sync.Mutex // one key is made, and versions are added one at a time
}

// Device is something whose configuration has been saved.
type Device struct {
	Device string `json:"device"`
	Name   string `json:"name"`
	Host   string `json:"host"`
	Count  int    `json:"count"`
	At     int64  `json:"at"`   // of the newest version
	Seen   int64  `json:"seen"` // when it was last found to be the same
}

type Version struct {
	ID     string `json:"id"`
	Device string `json:"device"`
	Name   string `json:"name"`
	Host   string `json:"host"`
	Kind   string `json:"kind"`
	At     int64  `json:"at"`
	Seen   int64  `json:"seen"`
	Lines  int    `json:"lines"`
}

const (
	setting = "configKey" // names the key, which itself is in the keychain
	MaxText = 32 << 20
	columns = "id,device,name,host,kind,at,seen,lines"
)

// seal opens the key. Without one, create decides whether it is made. A key that
// is gone is never replaced: what it locks could then not be told from the new.
func (s *Store) seal(ctx context.Context, create bool) (cipher.AEAD, error) {
	ref, err := s.DB.Setting(ctx, setting)
	if err != nil {
		return nil, err
	}
	var key []byte
	if ref != "" && create && s.lost(ctx, ref) {
		ref = "" // there is nothing left that it could open
	}
	if ref == "" {
		if !create {
			return nil, errors.New("there are no saved configurations")
		}
		key = bytes.Repeat([]byte{0}, 32)
		rand.Read(key)
		if ref, err = s.Vault.Store(base64.StdEncoding.EncodeToString(key)); err != nil {
			return nil, err
		}
		if err := s.DB.SetSetting(ctx, setting, ref); err != nil {
			return nil, err
		}
	} else {
		v, err := s.Vault.Resolve(ctx, ref)
		if err != nil {
			return nil, fmt.Errorf("the key to the saved configurations could not be read: %w", err)
		}
		defer v.Wipe()
		if key, err = base64.StdEncoding.DecodeString(string(v.Bytes())); err != nil || len(key) != 32 {
			return nil, errors.New("the key to the saved configurations is damaged")
		}
	}
	defer clear(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

// lost reports that the key is not in the keychain and that nothing needs it.
func (s *Store) lost(ctx context.Context, ref string) bool {
	n := 1
	if err := s.DB.QueryRowContext(ctx, "SELECT count(*) FROM configs").Scan(&n); err != nil || n > 0 {
		return false
	}
	v, err := s.Vault.Resolve(ctx, ref)
	if err == nil {
		v.Wipe()
	}
	return errors.Is(err, keyring.ErrNotFound)
}

// bound ties the data to its row, so that one cannot be passed off as another.
func bound(id, device string) []byte { return []byte("geekterm config\x00" + id + "\x00" + device) }

func open(k cipher.AEAD, id, device string, data []byte) (string, error) {
	b, err := k.Open(nil, nil, data, bound(id, device))
	if err != nil {
		return "", errors.New("the saved configuration is damaged, or belongs to another key")
	}
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return "", err
	}
	out, err := io.ReadAll(io.LimitReader(z, MaxText))
	return string(out), err
}

// Save keeps a configuration if it differs from the newest one. It returns
// "first", "changed" or "same".
func (s *Store) Save(ctx context.Context, v Version, text string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k, err := s.seal(ctx, true)
	if err != nil {
		return "", err
	}
	now, state := time.Now().Unix(), "first"
	var id, kind string
	var data []byte
	var newest int64
	err = s.DB.QueryRowContext(ctx, "SELECT id,kind,at,data FROM configs WHERE device=? ORDER BY at DESC, rowid DESC LIMIT 1", v.Device).Scan(&id, &kind, &newest, &data)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	if err == nil {
		state = "changed"
		now = max(now, newest+1) // the clock may have been ahead
		// One that cannot be read must not stand in the way of a new one.
		if old, err := open(k, id, v.Device, data); err == nil && kind == v.Kind && same(old, text, kind) {
			_, err = s.DB.ExecContext(ctx, "UPDATE configs SET seen=?, name=?, host=? WHERE id=?", now, v.Name, v.Host, id)
			return "same", err
		}
	}
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	if _, err := io.WriteString(z, text); err != nil {
		return "", err
	}
	if err := z.Close(); err != nil {
		return "", err
	}
	id = rand.Text()
	_, err = s.DB.ExecContext(ctx, "INSERT INTO configs("+columns+",data) VALUES(?,?,?,?,?,?,?,?,?)",
		id, v.Device, v.Name, v.Host, v.Kind, now, now, len(split(text)), k.Seal(nil, nil, b.Bytes(), bound(id, v.Device)))
	return state, err
}

// Kind is what the device was the last time, or "".
func (s *Store) Kind(ctx context.Context, device string) string {
	var k string
	_ = s.DB.QueryRowContext(ctx, "SELECT kind FROM configs WHERE device=? ORDER BY at DESC, rowid DESC LIMIT 1", device).Scan(&k)
	return k
}

func (s *Store) Devices(ctx context.Context) ([]Device, error) {
	// SQLite takes the other columns from the row that has the greatest at.
	rows, err := s.DB.QueryContext(ctx, "SELECT device,name,host,count(*),max(at),seen FROM configs GROUP BY device ORDER BY name COLLATE NOCASE, host")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Device{}
	for rows.Next() {
		var d Device
		if err := rows.Scan(&d.Device, &d.Name, &d.Host, &d.Count, &d.At, &d.Seen); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func scan(row interface{ Scan(...any) error }, v *Version, more ...any) error {
	return row.Scan(append([]any{&v.ID, &v.Device, &v.Name, &v.Host, &v.Kind, &v.At, &v.Seen, &v.Lines}, more...)...)
}

// Versions are the newest first.
func (s *Store) Versions(ctx context.Context, device string) ([]Version, error) {
	rows, err := s.DB.QueryContext(ctx, "SELECT "+columns+" FROM configs WHERE device=? ORDER BY at DESC, rowid DESC", device)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Version{}
	for rows.Next() {
		var v Version
		if err := scan(rows, &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// Read gives one version and its text.
func (s *Store) Read(ctx context.Context, id string) (*Version, string, error) {
	var v Version
	var data []byte
	err := scan(s.DB.QueryRowContext(ctx, "SELECT "+columns+",data FROM configs WHERE id=?", id), &v, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", errors.New("the saved configuration is gone")
	}
	if err != nil {
		return nil, "", err
	}
	k, err := s.seal(ctx, false)
	if err != nil {
		return nil, "", err
	}
	text, err := open(k, v.ID, v.Device, data)
	return &v, text, err
}

func (s *Store) Compare(ctx context.Context, a, b string) (*Difference, error) {
	x, old, err := s.Read(ctx, a)
	if err != nil {
		return nil, err
	}
	y, text, err := s.Read(ctx, b)
	if err != nil {
		return nil, err
	}
	d := Compare(old, text, x.Kind, y.Kind)
	return &d, nil
}

// Hit is a line in the newest configuration of a device.
type Hit struct {
	ID      string `json:"id"`
	Device  string `json:"device"`
	Name    string `json:"name"`
	Line    int    `json:"line"`
	Text    string `json:"text"`
	Section string `json:"section"`
}

// Found is what a search gives. Skipped are devices whose newest version could
// not be read.
type Found struct {
	Hits    []Hit    `json:"hits"`
	Skipped []string `json:"skipped"`
}

const maxHits = 500

// Find looks for a text in the newest configuration of every device.
func (s *Store) Find(ctx context.Context, text string) (*Found, error) {
	out, want := &Found{Hits: []Hit{}, Skipped: []string{}}, strings.ToLower(strings.TrimSpace(text))
	if want == "" {
		return out, nil
	}
	devices, err := s.Devices(ctx)
	if err != nil || len(devices) == 0 {
		return out, err
	}
	k, err := s.seal(ctx, false)
	if err != nil {
		return nil, err
	}
	for _, d := range devices {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var id string
		var data []byte
		err := s.DB.QueryRowContext(ctx, "SELECT id,data FROM configs WHERE device=? ORDER BY at DESC, rowid DESC LIMIT 1", d.Device).Scan(&id, &data)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		cfg, err := open(k, id, d.Device, data)
		if err != nil {
			out.Skipped = append(out.Skipped, d.Name)
			continue
		}
		lines := split(cfg)
		var before []Row
		for i, l := range lines {
			if strings.Contains(strings.ToLower(l), want) {
				if len(out.Hits) == maxHits {
					return out, nil
				}
				out.Hits = append(out.Hits, Hit{id, d.Device, d.Name, i + 1, strings.TrimSpace(l), section(before, l)})
			}
			before = append(before, Row{Op: " ", Text: l})
		}
	}
	return out, nil
}

// Delete removes versions for good.
func (s *Store) Delete(ctx context.Context, ids []string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, "DELETE FROM configs WHERE id=?", id); err != nil {
			return err
		}
	}
	return tx.Commit()
}
