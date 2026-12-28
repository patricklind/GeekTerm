package sessions

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
)

// Check tidies a folder that comes from somewhere else, and tells what is
// wrong with it.
func (f *Folder) Check() error {
	if _, err := uuid.Parse(f.ID); err != nil {
		return errors.New("invalid folder id")
	}
	return f.check()
}

// CheckSaved is Check for a session that has been saved on another computer.
func (s *Session) CheckSaved() error {
	if _, err := uuid.Parse(s.ID); err != nil {
		return errors.New("invalid session id")
	}
	if s.Settings.JumpHostID != nil && *s.Settings.JumpHostID == s.ID {
		return errors.New("a session cannot be its own jump host")
	}
	return s.validate()
}

// AllIn reads all folders and sessions in a transaction.
func AllIn(ctx context.Context, tx *sql.Tx) (folders []Folder, list []*Session, err error) {
	rows, err := tx.QueryContext(ctx, "SELECT id, COALESCE(parent_id,''), name, settings FROM folders ORDER BY id")
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var f Folder
		var set string
		if err := errors.Join(rows.Scan(&f.ID, &f.ParentID, &f.Name, &set), json.Unmarshal([]byte(set), &f.Settings)); err != nil {
			return nil, nil, err
		}
		folders = append(folders, f)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	more, err := tx.QueryContext(ctx, "SELECT "+sessionCols+" FROM sessions ORDER BY id")
	if err != nil {
		return nil, nil, err
	}
	defer more.Close()
	for more.Next() {
		s, err := scanSession(more)
		if err != nil {
			return nil, nil, err
		}
		list = append(list, s)
	}
	return folders, list, more.Err()
}

// Synced is what another computer has changed. All of it has been checked.
type Synced struct {
	Folders      []Folder
	Sessions     []*Session
	GoneFolders  []string
	GoneSessions []string
}

// Sync carries it out. Nothing is lost when two computers disagree: a session in
// a folder that is deleted on another computer goes to the top, and two folders
// that are moved into each other are taken apart. Reindex must be called when the
// transaction is through.
func Sync(ctx context.Context, tx *sql.Tx, x Synced) error {
	now := time.Now().Unix()
	do := func(q string, args ...any) error { _, err := tx.ExecContext(ctx, q, args...); return err }
	// Without the parents first, which may come later in the list.
	for _, f := range x.Folders {
		if err := do(`INSERT INTO folders(id,name,settings,created_at,updated_at) VALUES(?,?,?,?,?)
			ON CONFLICT(id) DO UPDATE SET name=excluded.name,settings=excluded.settings,updated_at=excluded.updated_at`, f.ID, f.Name, js(f.Settings), now, now); err != nil {
			return err
		}
	}
	for _, f := range x.Folders {
		if err := do("UPDATE folders SET parent_id=(SELECT id FROM folders WHERE id=?) WHERE id=?", f.ParentID, f.ID); err != nil {
			return err
		}
	}
	if len(x.Folders) > 0 {
		if err := untangle(ctx, tx); err != nil {
			return err
		}
	}
	for _, s := range x.Sessions {
		if err := do(upsert, s.ID, nil, s.Name, s.Protocol, s.Host, s.Description, js(s.Tags), js(s.Meta), js(s.Settings), s.Favorite, now, now); err != nil {
			return err
		}
		if err := do("UPDATE sessions SET folder_id=(SELECT id FROM folders WHERE id=?) WHERE id=?", s.FolderID, s.ID); err != nil {
			return err
		}
	}
	for _, id := range x.GoneSessions {
		if err := do("DELETE FROM sessions WHERE id=?", id); err != nil {
			return err
		}
	}
	// What is still in them would be deleted with them.
	for _, id := range x.GoneFolders {
		if err := errors.Join(do("UPDATE sessions SET folder_id=NULL WHERE folder_id=?", id), do("UPDATE folders SET parent_id=NULL WHERE parent_id=?", id)); err != nil {
			return err
		}
	}
	for _, id := range x.GoneFolders {
		if err := do("DELETE FROM folders WHERE id=?", id); err != nil {
			return err
		}
	}
	return nil
}

// untangle takes folders out of each other when they form a ring, at the same
// place on every computer.
func untangle(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, "SELECT id, COALESCE(parent_id,'') FROM folders ORDER BY id")
	if err != nil {
		return err
	}
	defer rows.Close()
	up, ids := map[string]string{}, []string{}
	for rows.Next() {
		var id, parent string
		if err := rows.Scan(&id, &parent); err != nil {
			return err
		}
		up[id], ids = parent, append(ids, id)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	fine := map[string]bool{"": true}
	for _, id := range ids {
		var way []string
		for at := id; !fine[at]; at = up[at] {
			if i := slices.Index(way, at); i >= 0 {
				cut := slices.Min(way[i:])
				up[cut] = ""
				if _, err := tx.ExecContext(ctx, "UPDATE folders SET parent_id=NULL WHERE id=?", cut); err != nil {
					return err
				}
				break
			}
			way = append(way, at)
		}
		for _, x := range way {
			fine[x] = true
		}
	}
	return nil
}

// Reindex reads the list for the search again.
func (st *Store) Reindex(ctx context.Context) error { return st.reindex(ctx) }
