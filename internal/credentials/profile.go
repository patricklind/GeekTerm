package credentials

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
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

	// Erase removes from the keychain. Tests can replace it.
	Erase func(ref string) error

	// mu is held while a profile is saved, and from the look at what is in use
	// until it is in gone. It is never held while the keychain is asked, which
	// may wait for the user.
	mu    sync.Mutex
	typed []string // see Keep
	// gone has what is removed from the keychain, or on the way out. The channel
	// is closed when that has ended.
	gone map[string]chan struct{}
}

func NewStore(db *database.DB, reg *Registry) *Store {
	return &Store{db: db, reg: reg, Erase: Keychain{}.Delete}
}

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
	unused, err := s.save(ctx, p)
	s.erase(ctx, unused)
	return err
}

// save returns what is to be erased.
func (s *Store) save(ctx context.Context, p *Profile) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, ref := range p.refs() {
		if s.gone[ref] != nil {
			return nil, errors.New("the password has been removed from the keychain; type it again")
		}
	}
	if p.ID == "" {
		p.ID = uuid.NewString()
	}
	b, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	old, _ := s.Get(ctx, p.ID) // nil for a new profile
	now := time.Now().Unix()
	_, err = s.db.ExecContext(ctx, saveProfile, p.ID, p.Name, string(b), now, now)
	if err != nil || old == nil {
		return nil, err
	}
	return s.unused(ctx, old.PasswordRef, old.PassphraseRef), nil
}

// Forget removes what is in the keychain and nothing uses any more. When that
// cannot be told, it stays.
func (s *Store) Forget(ctx context.Context, refs ...string) {
	if !slices.ContainsFunc(refs, InKeychain) {
		return
	}
	s.mu.Lock()
	unused := s.unused(ctx, refs...)
	s.mu.Unlock()
	s.erase(ctx, unused)
}

// unused picks those that nothing uses, and notes that they are gone, so that
// nothing can begin to use them. The caller holds mu, and calls erase after it.
func (s *Store) unused(ctx context.Context, refs ...string) (out []string) {
	if !slices.ContainsFunc(refs, InKeychain) {
		return nil
	}
	list, err := s.List(ctx)
	if err != nil {
		return nil
	}
	for _, ref := range refs {
		if !InKeychain(ref) || s.gone[ref] != nil || s.Elsewhere != nil && s.Elsewhere(ctx, ref) ||
			slices.ContainsFunc(list, func(p Profile) bool { return slices.Contains(p.refs(), ref) }) {
			continue
		}
		if s.gone == nil {
			s.gone = map[string]chan struct{}{}
		}
		s.gone[ref] = make(chan struct{})
		out = append(out, ref)
	}
	return out
}

// eraseWait is how long anyone waits for the keychain. It goes on by itself.
const eraseWait = 3 * time.Second

func (s *Store) erase(ctx context.Context, refs []string) {
	if len(refs) == 0 {
		return
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for _, ref := range refs {
			err := s.Erase(ref)
			s.mu.Lock()
			close(s.gone[ref])
			if err != nil && !errors.Is(err, keyring.ErrNotFound) {
				delete(s.gone, ref) // it is still there, and Discard tries again
			} else {
				s.typed = slices.DeleteFunc(s.typed, func(x string) bool { return x == ref })
			}
			s.mu.Unlock()
		}
	}()
	select {
	case <-done:
	case <-ctx.Done():
	case <-time.After(eraseWait):
	}
}

// Wait waits until the removals that are under way have ended, or ctx has.
func (s *Store) Wait(ctx context.Context) {
	s.mu.Lock()
	gone := slices.Collect(maps.Values(s.gone))
	s.mu.Unlock()
	for _, done := range gone {
		select {
		case <-done:
		case <-ctx.Done():
			return
		}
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
	mine := slices.Clone(s.typed)
	if len(refs) > 0 {
		mine = slices.DeleteFunc(mine, func(ref string) bool { return !slices.Contains(refs, ref) })
	}
	unused := s.unused(ctx, mine...)
	s.mu.Unlock()
	s.erase(ctx, unused)
}

// Use is something that points at a profile.
type Use struct {
	Kind string `json:"kind"` // session, folder, proxy or source
	Name string `json:"name"`
}

// Uses gives the first sessions and folders that point at the profile, and how
// many there are.
func (s *Store) Uses(ctx context.Context, id string, most int) (list []Use, n int, err error) {
	rows, err := s.db.QueryContext(ctx, `SELECT 'session', CASE name WHEN '' THEN host ELSE name END AS shown FROM sessions WHERE ?1 IN (json_extract(settings,'$.credentialId'), json_extract(settings,'$.proxyCredentialId'))
			OR EXISTS (SELECT 1 FROM json_each(settings,'$.loginSteps') WHERE json_extract(value,'$.credentialId')=?1)
		UNION ALL SELECT 'folder', name FROM folders WHERE ?1 IN (json_extract(settings,'$.credentialId'), json_extract(settings,'$.proxyCredentialId'))
		ORDER BY 1, 2 COLLATE NOCASE`, id)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var u Use
		if err := rows.Scan(&u.Kind, &u.Name); err != nil {
			return nil, 0, err
		}
		if n++; len(list) < most {
			list = append(list, u)
		}
	}
	return list, n, rows.Err()
}

// Delete refuses while a session or folder still points at the profile.
func (s *Store) Delete(ctx context.Context, id string) error {
	_, n, err := s.Uses(ctx, id, 0)
	if err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("the profile is used by %d sessions or folders", n)
	}
	unused, err := s.remove(ctx, id)
	s.erase(ctx, unused)
	return err
}

// remove returns what is to be erased.
func (s *Store) remove(ctx context.Context, id string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if _, err := s.db.ExecContext(ctx, "DELETE FROM credential_profiles WHERE id=?", id); err != nil {
		return nil, err
	}
	return s.unused(ctx, p.PasswordRef, p.PassphraseRef), nil
}
