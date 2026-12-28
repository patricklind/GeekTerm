package credentials

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

// InKeychain tells whether a reference is to the keychain of this computer.
func InKeychain(ref string) bool { return strings.HasPrefix(ref, keychainScheme+"://") }

// CheckSaved checks a profile that has been saved on another computer.
func (s *Store) CheckSaved(p *Profile) error {
	if _, err := uuid.Parse(p.ID); err != nil {
		return errors.New("invalid profile id")
	}
	return p.validate(s.reg)
}

// AllIn reads all profiles in a transaction.
func AllIn(ctx context.Context, tx *sql.Tx) ([]Profile, error) {
	rows, err := tx.QueryContext(ctx, "SELECT data FROM credential_profiles ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Profile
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

// Sync saves and deletes profiles that another computer has changed. Forget must
// be called for what they used here.
func Sync(ctx context.Context, tx *sql.Tx, list []Profile, gone []string) error {
	now := time.Now().Unix()
	for _, p := range list {
		b, err := json.Marshal(p)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, saveProfile, p.ID, p.Name, string(b), now, now); err != nil {
			return err
		}
	}
	for _, id := range gone {
		if _, err := tx.ExecContext(ctx, "DELETE FROM credential_profiles WHERE id=?", id); err != nil {
			return err
		}
	}
	return nil
}
