package credentials

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/geekterm/geekterm/internal/database"
	"github.com/google/uuid"
	"github.com/zalando/go-keyring"
)

// Profile describes how to authenticate. Fields ending in Ref are references
// such as op://vault/item/field or keychain://<id>, never values.
type Profile struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Username    string `json:"username"`
	UsernameRef string `json:"usernameRef"`
	PasswordRef string `json:"passwordRef"`
	OTPRef      string `json:"otpRef"`
	KeyPath     string `json:"keyPath"`
	// CertPath is only needed when the certificate is not beside the key.
	CertPath      string `json:"certPath"`
	PassphraseRef string `json:"passphraseRef"`
	// AgentSocket is "none", "system", "1password" or a socket path.
	AgentSocket string `json:"agentSocket"`
}

func (p *Profile) refs() []string {
	return []string{p.UsernameRef, p.PasswordRef, p.OTPRef, p.PassphraseRef}
}

type Store struct {
	db  *database.DB
	reg *Registry
	// Elsewhere tells whether something else than a profile uses a reference.
	Elsewhere func(ctx context.Context, ref string) bool

	// mu is held from the look at what is in use until it is removed, and while
	// a profile is saved.
	mu    sync.Mutex
	typed []string        // see Keep
	gone  map[string]bool // removed from the keychain
}

func NewStore(db *database.DB, reg *Registry) *Store { return &Store{db: db, reg: reg} }

func (p *Profile) validate(reg *Registry) error {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		return errors.New("name is required")
	}
	for _, v := range []string{p.Name, p.Username, p.UsernameRef, p.PasswordRef, p.OTPRef, p.KeyPath, p.CertPath, p.PassphraseRef, p.AgentSocket} {
		if len(v) > 1024 || strings.ContainsFunc(v, unicode.IsControl) {
			return errors.New("a field is too long or contains control characters")
		}
	}
	for label, ref := range map[string]string{"username": p.UsernameRef, "password": p.PasswordRef, "one-time code": p.OTPRef, "passphrase": p.PassphraseRef} {
		if ref == "" {
			continue
		}
		// Without echoing the value: the user may have pasted a password here.
		if err := reg.Validate(ref); err != nil {
			return fmt.Errorf("%s reference: %w", label, err)
		}
	}
	if p.AgentSocket == "" {
		p.AgentSocket = "system"
	}
	return nil
}

func (s *Store) List(ctx context.Context) ([]Profile, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT data FROM credential_profiles ORDER BY name COLLATE NOCASE")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Profile{}
	for rows.Next() {
		var d string
		var p Profile
		if err := errors.Join(rows.Scan(&d), json.Unmarshal([]byte(d), &p)); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) Get(ctx context.Context, id string) (*Profile, error) {
	var d string
	var p Profile
	err := s.db.QueryRowContext(ctx, "SELECT data FROM credential_profiles WHERE id=?", id).Scan(&d)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errors.New("the credential profile no longer exists")
	}
	if err != nil {
		return nil, err
	}
	return &p, json.Unmarshal([]byte(d), &p)
}

const saveProfile = `INSERT INTO credential_profiles(id,name,data,created_at,updated_at) VALUES(?,?,?,?,?)
	ON CONFLICT(id) DO UPDATE SET name=excluded.name,data=excluded.data,updated_at=excluded.updated_at`

func (s *Store) Save(ctx context.Context, p *Profile) error {
	if err := p.validate(s.reg); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, ref := range p.refs() {
		if s.gone[ref] {
			return errors.New("the password has been removed from the keychain; type it again")
		}
	}
	if p.ID == "" {
		p.ID = uuid.NewString()
	}
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	old, _ := s.Get(ctx, p.ID) // nil for a new profile
	now := time.Now().Unix()
	_, err = s.db.ExecContext(ctx, saveProfile, p.ID, p.Name, string(b), now, now)
	if err == nil && old != nil {
		s.forget(ctx, old.PasswordRef, old.PassphraseRef)
	}
	return err
}

// Forget removes what is in the keychain and nothing uses any more. When that
// cannot be told, it stays.
func (s *Store) Forget(ctx context.Context, refs ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.forget(ctx, refs...)
}

func (s *Store) forget(ctx context.Context, refs ...string) {
	list, err := s.List(ctx)
	if err != nil {
		return
	}
	for _, ref := range refs {
		if !strings.HasPrefix(ref, keychainScheme+"://") || s.Elsewhere != nil && s.Elsewhere(ctx, ref) ||
			slices.ContainsFunc(list, func(p Profile) bool { return slices.Contains(p.refs(), ref) }) {
			continue
		}
		if err := (Keychain{}).Delete(ref); err != nil && !errors.Is(err, keyring.ErrNotFound) {
			continue // Discard tries again
		}
		if s.gone == nil {
			s.gone = map[string]bool{}
		}
		s.gone[ref] = true
		s.typed = slices.DeleteFunc(s.typed, func(x string) bool { return x == ref })
	}
}

// Keep puts a password in the keychain for something that is not saved yet, and
// remembers that, so that Discard can remove it again.
func (s *Store) Keep(value string) (string, error) {
	ref, err := Keychain{}.Store(value)
	if err == nil {
		s.mu.Lock()
		s.typed = append(s.typed, ref)
		s.mu.Unlock()
	}
	return ref, err
}

// Discard removes passwords that Keep has put in the keychain and nothing uses,
// because the user cancelled: the ones given, or all without any. A password
// that was there before GeekTerm started is never touched.
func (s *Store) Discard(ctx context.Context, refs ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	mine := slices.Clone(s.typed)
	if len(refs) > 0 {
		mine = slices.DeleteFunc(mine, func(ref string) bool { return !slices.Contains(refs, ref) })
	}
	s.forget(ctx, mine...)
}

// Delete refuses while a session or folder still points at the profile.
func (s *Store) Delete(ctx context.Context, id string) error {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM sessions WHERE ?1 IN (json_extract(settings,'$.credentialId'), json_extract(settings,'$.proxyCredentialId'))
			OR EXISTS (SELECT 1 FROM json_each(settings,'$.loginSteps') WHERE json_extract(value,'$.credentialId')=?1))
		+ (SELECT COUNT(*) FROM folders WHERE ?1 IN (json_extract(settings,'$.credentialId'), json_extract(settings,'$.proxyCredentialId')))`, id).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("the profile is used by %d sessions or folders", n)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, "DELETE FROM credential_profiles WHERE id=?", id); err != nil {
		return err
	}
	s.forget(ctx, p.PasswordRef, p.PassphraseRef)
	return nil
}
