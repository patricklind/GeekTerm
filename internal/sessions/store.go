package sessions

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

	"github.com/geekterm/geekterm/internal/connection"
	"github.com/geekterm/geekterm/internal/database"
	"github.com/google/uuid"
)

var ErrNotFound = errors.New("not found")

const maxJumps = 8

type entry struct {
	Item
	name string // lower case
	hay  string // lower case: name, host, tags, description, metadata
}

// Store is the only writer of folders and sessions; the search index it keeps
// in memory is therefore always current (the app is single-instance).
type Store struct {
	db      *database.DB
	mu      sync.RWMutex
	writeMu sync.Mutex // from reading a session until what was changed in it is written
	index   map[string]*entry

	// Defaults, when set, gives what applies where neither the session nor a
	// folder says anything.
	Defaults func() Settings
}

func NewStore(ctx context.Context, db *database.DB) (*Store, error) {
	s := &Store{db: db}
	return s, s.reindex(ctx)
}

const sessionCols = "id, COALESCE(folder_id,''), name, protocol, host, description, tags, meta, settings, favorite"

type scanner interface{ Scan(...any) error }

func scanSession(r scanner) (*Session, error) {
	var s Session
	var tags, meta, set string
	if err := r.Scan(&s.ID, &s.FolderID, &s.Name, &s.Protocol, &s.Host, &s.Description, &tags, &meta, &set, &s.Favorite); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			err = ErrNotFound
		}
		return nil, err
	}
	if err := errors.Join(json.Unmarshal([]byte(tags), &s.Tags), json.Unmarshal([]byte(meta), &s.Meta), json.Unmarshal([]byte(set), &s.Settings)); err != nil {
		return nil, fmt.Errorf("session %s: %w", s.ID, err)
	}
	return &s, nil
}

func (s *Session) item() Item {
	return Item{ID: s.ID, FolderID: s.FolderID, Name: s.Name, Host: s.Host, Protocol: s.Protocol, Favorite: s.Favorite}
}

func newEntry(s *Session) *entry {
	parts := append([]string{s.Name, s.Host, s.Description}, s.Tags...)
	for _, v := range s.Meta {
		parts = append(parts, v)
	}
	return &entry{Item: s.item(), name: strings.ToLower(s.Name), hay: strings.ToLower(strings.Join(parts, "\n"))}
}

func (st *Store) reindex(ctx context.Context) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	rows, err := st.db.QueryContext(ctx, "SELECT "+sessionCols+" FROM sessions")
	if err != nil {
		return err
	}
	defer rows.Close()
	idx := map[string]*entry{}
	for rows.Next() {
		s, err := scanSession(rows)
		if err != nil {
			return err
		}
		idx[s.ID] = newEntry(s)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	st.index = idx
	return nil
}

func null(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func js(v any) string { b, _ := json.Marshal(v); return string(b) }

// ---- folders ----

func (st *Store) Folders(ctx context.Context) ([]Folder, error) {
	rows, err := st.db.QueryContext(ctx, `SELECT f.id, COALESCE(f.parent_id,''), f.name, f.settings,
		(SELECT COUNT(*) FROM sessions s WHERE s.folder_id=f.id) FROM folders f ORDER BY f.name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Folder{}
	for rows.Next() {
		var f Folder
		var set string
		if err := rows.Scan(&f.ID, &f.ParentID, &f.Name, &set, &f.SessionCount); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(set), &f.Settings); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// RootCount is the number of sessions outside any folder.
func (st *Store) RootCount(ctx context.Context) (n int, err error) {
	err = st.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM sessions WHERE folder_id IS NULL").Scan(&n)
	return
}

func (st *Store) ancestors(ctx context.Context, id string) ([]Folder, error) {
	var out []Folder
	seen := map[string]bool{}
	for id != "" {
		if seen[id] {
			return nil, errors.New("folder hierarchy contains a cycle")
		}
		seen[id] = true
		f := Folder{ID: id}
		var set string
		err := st.db.QueryRowContext(ctx, "SELECT COALESCE(parent_id,''), name, settings FROM folders WHERE id=?", id).Scan(&f.ParentID, &f.Name, &set)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("folder: %w", ErrNotFound)
		}
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(set), &f.Settings); err != nil {
			return nil, err
		}
		out = append(out, f)
		id = f.ParentID
	}
	return out, nil
}

// check tidies a folder and drops what only a session may decide.
func (f *Folder) check() error {
	f.Name = strings.TrimSpace(f.Name)
	if f.Name == "" {
		return errors.New("name is required")
	}
	if err := cleanText("name", f.Name, 256); err != nil {
		return err
	}
	f.Settings.LegacyAlgorithms, f.Settings.AllowPlaintext, f.Settings.Forwards = false, false, nil
	f.Settings.ProxyCommand, f.Settings.RemoteCommand, f.Settings.Serial = "", "", nil
	f.Settings.LoginSteps, f.Settings.PromptNames = nil, nil
	return f.Settings.validate()
}

func (st *Store) SaveFolder(ctx context.Context, f Folder) (*Folder, error) {
	if err := f.check(); err != nil {
		return nil, err
	}
	chain, err := st.ancestors(ctx, f.ParentID)
	if err != nil {
		return nil, err
	}
	for _, a := range chain {
		if f.ID != "" && a.ID == f.ID {
			return nil, errors.New("a folder cannot be moved into itself")
		}
	}
	now := time.Now().Unix()
	if f.ID == "" {
		f.ID = uuid.NewString()
		_, err = st.db.ExecContext(ctx, insertFolder, f.ID, null(f.ParentID), f.Name, js(f.Settings), now, now)
		return &f, err
	}
	res, err := st.db.ExecContext(ctx, "UPDATE folders SET parent_id=?,name=?,settings=?,updated_at=? WHERE id=?", null(f.ParentID), f.Name, js(f.Settings), now, f.ID)
	return &f, affected(res, err)
}

func affected(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteFolder removes the folder and everything below it.
func (st *Store) DeleteFolder(ctx context.Context, id string) error {
	tx, err := st.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	const below = `WITH RECURSIVE below(id) AS (SELECT ? UNION SELECT f.id FROM folders f JOIN below ON f.parent_id=below.id) `
	if err := jumpHostsInUse(tx.QueryContext(ctx, below+`SELECT name FROM (
		SELECT name, settings FROM sessions WHERE folder_id IS NULL OR folder_id NOT IN below
		UNION ALL SELECT name, settings FROM folders WHERE id NOT IN below)
		WHERE json_extract(settings,'$.jumpHostId') IN (SELECT id FROM sessions WHERE folder_id IN below)
		ORDER BY name COLLATE NOCASE`, id)); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, "DELETE FROM folders WHERE id=?", id)
	if err := affected(res, err); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return st.reindex(ctx)
}

// ---- sessions ----

func (st *Store) Children(ctx context.Context, folderID string, offset, limit int) ([]Item, error) {
	if limit < 1 || limit > 1000 {
		limit = 1000
	}
	return st.items(ctx, "WHERE folder_id IS ? ORDER BY name COLLATE NOCASE, id LIMIT ? OFFSET ?", null(folderID), limit, max(offset, 0))
}

func (st *Store) Favorites(ctx context.Context) ([]Item, error) {
	return st.items(ctx, "WHERE favorite=1 ORDER BY name COLLATE NOCASE LIMIT 500")
}

func (st *Store) Recent(ctx context.Context) ([]Item, error) {
	return st.items(ctx, "WHERE last_used_at>0 ORDER BY last_used_at DESC LIMIT 15")
}

func (st *Store) items(ctx context.Context, where string, args ...any) ([]Item, error) {
	rows, err := st.db.QueryContext(ctx, "SELECT id, COALESCE(folder_id,''), name, host, protocol, favorite FROM sessions "+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Item{}
	for rows.Next() {
		var i Item
		if err := rows.Scan(&i.ID, &i.FolderID, &i.Name, &i.Host, &i.Protocol, &i.Favorite); err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

func (st *Store) Get(ctx context.Context, id string) (*Session, error) {
	return scanSession(st.db.QueryRowContext(ctx, "SELECT "+sessionCols+" FROM sessions WHERE id=?", id))
}

const upsert = `INSERT INTO sessions(id,folder_id,name,protocol,host,description,tags,meta,settings,favorite,created_at,updated_at)
	VALUES(?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET folder_id=excluded.folder_id,name=excluded.name,protocol=excluded.protocol,
	host=excluded.host,description=excluded.description,tags=excluded.tags,meta=excluded.meta,settings=excluded.settings,
	favorite=excluded.favorite,updated_at=excluded.updated_at`

// Save inserts (empty ID) or updates sessions in one transaction.
func (st *Store) Save(ctx context.Context, list ...*Session) error {
	for _, s := range list {
		if err := s.validate(); err != nil {
			return err
		}
	}
	return st.insert(ctx, nil, list)
}

// SetKey changes only the chosen key on one saved SSH session. Updating the
// JSON value in its own transaction preserves every other session setting.
func (st *Store) SetKey(ctx context.Context, id, key string) error {
	st.writeMu.Lock()
	defer st.writeMu.Unlock()
	tx, err := st.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var protocol, raw string
	if err := tx.QueryRowContext(ctx, "SELECT protocol,settings FROM sessions WHERE id=?", id).Scan(&protocol, &raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if protocol != ProtocolSSH {
		return errors.New("the saved session is not an SSH session")
	}
	var settings map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &settings); err != nil {
		return err
	}
	if err := connection.CheckKey(key); err != nil {
		return err
	}
	encoded, err := json.Marshal(key)
	if err != nil {
		return err
	}
	settings["key"] = encoded
	if _, err := tx.ExecContext(ctx, "UPDATE sessions SET settings=?,updated_at=? WHERE id=?", js(settings), time.Now().Unix(), id); err != nil {
		return err
	}
	return tx.Commit()
}

// KnowPrompt remembers a name that the equipment of a session has in its prompt,
// so that it is not taken for another one. The oldest goes when there are many.
// It reports whether the name was new.
func (st *Store) KnowPrompt(ctx context.Context, id, name string) (bool, error) {
	if !promptName.MatchString(name) {
		return false, errors.New("invalid name in the prompt")
	}
	st.writeMu.Lock()
	defer st.writeMu.Unlock()
	tx, err := st.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	// Only this is written, as it happens by itself beside what the user does.
	var raw string
	if err := tx.QueryRowContext(ctx, "SELECT settings FROM sessions WHERE id=?", id).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, ErrNotFound
		}
		return false, err
	}
	var settings map[string]json.RawMessage
	var names []string
	if err := json.Unmarshal([]byte(raw), &settings); err != nil {
		return false, err
	}
	if old := settings["promptNames"]; old != nil {
		if err := json.Unmarshal(old, &names); err != nil {
			return false, err
		}
	}
	if slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, name) }) {
		return false, nil
	}
	names = append(names, name)
	if settings == nil {
		settings = map[string]json.RawMessage{}
	}
	if settings["promptNames"], err = json.Marshal(names[max(0, len(names)-maxPromptNames):]); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE sessions SET settings=? WHERE id=?", js(settings), id); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

const insertFolder = "INSERT INTO folders(id,parent_id,name,settings,created_at,updated_at) VALUES(?,?,?,?,?,?)"

// insert writes checked folders and sessions in one transaction.
func (st *Store) insert(ctx context.Context, folders []Folder, list []*Session) error {
	st.writeMu.Lock()
	defer st.writeMu.Unlock()
	return st.put(ctx, folders, list)
}

// put is insert for somebody who has writeMu.
func (st *Store) put(ctx context.Context, folders []Folder, list []*Session) error {
	tx, err := st.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().Unix()
	for _, f := range folders {
		if _, err := tx.ExecContext(ctx, insertFolder, f.ID, null(f.ParentID), f.Name, js(f.Settings), now, now); err != nil {
			return err
		}
	}
	stmt, err := tx.PrepareContext(ctx, upsert)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, s := range list {
		if s.ID == "" {
			s.ID = uuid.NewString()
		} else if _, err := uuid.Parse(s.ID); err != nil {
			return errors.New("invalid session id")
		}
		if s.Settings.JumpHostID != nil && *s.Settings.JumpHostID == s.ID {
			return errors.New("a session cannot be its own jump host")
		}
		if _, err := stmt.ExecContext(ctx, s.ID, null(s.FolderID), s.Name, s.Protocol, s.Host, s.Description, js(s.Tags), js(s.Meta), js(s.Settings), s.Favorite, now, now); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	for _, s := range list {
		st.index[s.ID] = newEntry(s)
	}
	return nil
}

// All returns every session.
func (st *Store) All(ctx context.Context) ([]*Session, error) {
	rows, err := st.db.QueryContext(ctx, "SELECT "+sessionCols+" FROM sessions ORDER BY name COLLATE NOCASE, id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Session
	for rows.Next() {
		s, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func identity(name, protocol, host string) string {
	return strings.ToLower(name + "\x00" + protocol + "\x00" + host)
}

// Known returns a test for sessions with a name, protocol and host that are
// already here. It compares with the sessions as they are now.
func (st *Store) Known() func(*Session) bool {
	st.mu.RLock()
	defer st.mu.RUnlock()
	have := make(map[string]bool, len(st.index))
	for _, e := range st.index {
		have[identity(e.Name, e.Protocol, e.Host)] = true
	}
	return func(s *Session) bool { return have[identity(s.Name, s.Protocol, s.Host)] }
}

const maxDepth = 32

// Into is where an import goes.
type Into struct {
	Name   string // of a new folder at the top, or "" to use what is there:
	Folder string // this one, or "" for the top
	// Inherit lets the sessions use the login of the folder, and lend out the
	// agent as it does. A file may name any host, so the user decides.
	Inherit bool
	// Nameless are the login profiles that have no user name of their own.
	Nameless map[string]bool
}

// notInherited are the settings that only count for the session itself.
var notInherited = map[string]bool{"legacyAlgorithms": true, "allowPlaintext": true, "forwards": true, "proxyCommand": true, "remoteCommand": true, "loginSteps": true, "serial": true, "promptNames": true}

// under gives s what it would have inherited from up, whose folder is not made.
func (into *Into) under(s *Settings, up Settings) {
	have, from := map[string]json.RawMessage{}, map[string]json.RawMessage{}
	_ = json.Unmarshal([]byte(js(*s)), &have)
	_ = json.Unmarshal([]byte(js(up)), &from)
	for k, v := range from {
		if _, own := have[k]; own || notInherited[k] ||
			// These belong together; see resolve.
			s.CredentialID != nil && (k == "key" || k == "username" && *s.CredentialID != "" && !into.Nameless[*s.CredentialID]) || s.Proxy != nil && k == "proxyCredentialId" {
			continue
		}
		have[k] = v
	}
	b, err := json.Marshal(have)
	var out Settings
	if err == nil && json.Unmarshal(b, &out) == nil {
		*s = out
	}
}

// Import adds folders and sessions, all or nothing. Every ID is replaced, and
// references are followed only within the lists, so nothing that exists is
// changed or pointed at. Without a new folder, folders with the same name in the
// same place are used, and their own settings count. Logins must be real IDs.
func (st *Store) Import(ctx context.Context, into Into, folders []Folder, list []*Session) error {
	base, deep := "", 0
	var add []Folder
	there := map[string]string{} // folders that exist, by parent and name
	place := func(parent, name string) string { return parent + "\x00" + strings.ToLower(name) }
	exists := map[string]bool{}
	if into.Name != "" {
		root := Folder{ID: uuid.NewString(), Name: into.Name}
		if err := root.check(); err != nil {
			return err
		}
		base, add = root.ID, []Folder{root}
	} else {
		all, err := st.Folders(ctx)
		if err != nil {
			return err
		}
		exists[""] = true
		for _, f := range all {
			exists[f.ID] = true
			if k := place(f.ParentID, f.Name); there[k] == "" {
				there[k] = f.ID
			}
		}
		if base = into.Folder; !exists[base] {
			return errors.New("the folder is gone; choose another one")
		}
		if base != "" {
			way, err := st.ancestors(ctx, base)
			if err != nil {
				return err
			}
			deep = len(way)
		}
	}
	ids, parent, jumps := map[string]string{}, map[string]string{}, map[string]string{}
	jumpOf, nameOf := map[string]*string{}, map[string]*string{}
	for _, f := range folders {
		if ids[f.ID] != "" {
			return errors.New("two folders in the file have the same id")
		}
		ids[f.ID], parent[f.ID], jumpOf[f.ID] = uuid.NewString(), f.ParentID, f.Settings.JumpHostID
		nameOf[f.ID] = f.Settings.Username
	}
	for _, s := range list {
		if jumps[s.ID] != "" {
			return errors.New("two sessions in the file have the same id")
		}
		jumps[s.ID] = uuid.NewString()
	}
	in := func(id string) string {
		if n := ids[id]; n != "" {
			return n
		}
		return base
	}
	jump := func(s *Settings) {
		if j := s.JumpHostID; j != nil && *j != "" {
			s.JumpHostID = nil
			if n := jumps[*j]; n != "" {
				s.JumpHostID = &n
			}
		}
	}
	// guard keeps the login of a folder that was here from a host in the file.
	logins := map[string]*Effective{}
	guard := func(s *Settings, folder string) error {
		if into.Inherit || folder == "" || !exists[folder] {
			return nil
		}
		e := logins[folder]
		if e == nil {
			x, err := st.Effective(ctx, &Session{FolderID: folder, Protocol: ProtocolSSH})
			if err != nil {
				return err
			}
			e = &x
			logins[folder] = e
		}
		if s.CredentialID == nil && (e.CredentialID != "" || e.Key != "") {
			none := ""
			s.CredentialID = &none
		}
		if s.AgentForwarding == nil && e.AgentForwarding {
			off := false
			s.AgentForwarding = &off
		}
		return nil
	}
	// Parents first, as the database checks them.
	level := map[int][]Folder{}
	for _, f := range folders {
		depth := 0
		for at := f.ParentID; ids[at] != ""; at = parent[at] {
			if depth++; depth+deep >= maxDepth {
				return errors.New("the folders are nested too deeply")
			}
		}
		if deep > 0 && depth+deep >= maxDepth {
			return errors.New("the folders are nested too deeply")
		}
		if err := f.check(); err != nil {
			return err
		}
		level[depth] = append(level[depth], f)
	}
	// Folders in the file that were here already, with their settings in the
	// file and those of the ones around them, innermost first.
	used := map[string][]Settings{}
	// outer is the user name that the session has from a folder in the file, if
	// one of them was here already.
	outer := func(s *Session) (name *string) {
		merged := false
		for at := s.FolderID; ids[at] != ""; at = parent[at] {
			_, is := used[at]
			if merged = merged || is; name == nil {
				name = nameOf[at]
			}
		}
		if !merged {
			return nil
		}
		return name
	}
	// further finds the way of a session that is the jump host of its own folder:
	// the one of a folder further out, as in Effective.
	further := func(s *Session) (jump *string, own bool) {
		if s.Settings.JumpHostID != nil {
			return nil, false
		}
		merged := false
		for at := s.FolderID; ids[at] != ""; at = parent[at] {
			if _, is := used[at]; is {
				merged = true
			}
			if j := jumpOf[at]; j != nil && *j == s.ID {
				own = true
			} else if j != nil && jump == nil {
				jump = j
				if !own {
					return nil, false
				}
			}
		}
		return jump, own && merged
	}
	for i := range maxDepth {
		for _, f := range level[i] {
			chain := used[f.ParentID]
			to := in(f.ParentID)
			if here := there[place(to, f.Name)]; here != "" && exists[to] {
				ids[f.ID], used[f.ID] = here, append([]Settings{f.Settings}, chain...)
				continue
			}
			for _, up := range chain {
				into.under(&f.Settings, up)
			}
			if err := guard(&f.Settings, to); err != nil {
				return err
			}
			f.ID, f.ParentID = ids[f.ID], to
			jump(&f.Settings)
			add = append(add, f)
		}
	}
	for _, s := range list {
		if err := s.validate(); err != nil {
			return fmt.Errorf("%s: %w", s.Name, err)
		}
		if j := s.Settings.JumpHostID; j != nil && *j == s.ID {
			s.Settings.JumpHostID = nil
		}
		j, own := further(s)
		for _, up := range used[s.FolderID] {
			// A folder's port is meant for SSH.
			if defaultPort(s.Protocol) != 0 {
				up.Port = nil
			}
			into.under(&s.Settings, up)
		}
		// A profile without a name takes the one of a folder, past the profile
		// of a folder between them.
		if c := s.Settings.CredentialID; c != nil && (*c == "" || into.Nameless[*c]) && s.Settings.Username == nil {
			s.Settings.Username = outer(s)
		}
		if own {
			s.Settings.JumpHostID = j
		}
		s.ID, s.FolderID = jumps[s.ID], in(s.FolderID)
		if err := guard(&s.Settings, s.FolderID); err != nil {
			return err
		}
		if jump(&s.Settings); s.Settings.JumpHostID != nil && *s.Settings.JumpHostID == s.ID {
			s.Settings.JumpHostID = nil
		}
		// Again, as a serial line has no use for most of what a folder has.
		if err := s.validate(); err != nil {
			return fmt.Errorf("%s: %w", s.Name, err)
		}
	}
	return st.insert(ctx, add, list)
}

// Place adds folders, whose IDs are given, parents first, and saves sessions
// in them, all or nothing.
func (st *Store) Place(ctx context.Context, folders []Folder, list []*Session) error {
	for i := range folders {
		if err := folders[i].check(); err != nil {
			return err
		}
	}
	for _, s := range list {
		if err := s.validate(); err != nil {
			return fmt.Errorf("%s: %w", s.Name, err)
		}
	}
	return st.insert(ctx, folders, list)
}

func (st *Store) each(ctx context.Context, ids []string, query string, args func(id string) []any) error {
	tx, err := st.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, query, args(id)...); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// jumpHostsInUse reads the names of those that would lose their jump host.
func jumpHostsInUse(rows *sql.Rows, err error) error {
	if err != nil {
		return err
	}
	defer rows.Close()
	var names []string
	n := 0
	for ; rows.Next(); n++ {
		var name string
		if err := rows.Scan(&name); err != nil {
			return err
		}
		if n < 10 {
			names = append(names, name)
		}
	}
	if err := rows.Err(); err != nil || n == 0 {
		return err
	}
	if n > len(names) {
		names = append(names, "…")
	}
	return fmt.Errorf("a jump host here is used by %d other sessions or folders; choose another one in them first: %s", n, strings.Join(names, ", "))
}

func (st *Store) Delete(ctx context.Context, ids []string) error {
	tx, err := st.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	list, _ := json.Marshal(ids)
	const gone = "(SELECT value FROM json_each(?1))"
	if err := jumpHostsInUse(tx.QueryContext(ctx, `SELECT name FROM (
		SELECT name, settings FROM sessions WHERE id NOT IN `+gone+` UNION ALL SELECT name, settings FROM folders)
		WHERE json_extract(settings,'$.jumpHostId') IN `+gone+` ORDER BY name COLLATE NOCASE`, string(list))); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE id IN "+gone, string(list)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	for _, id := range ids {
		delete(st.index, id)
	}
	return nil
}

func (st *Store) Move(ctx context.Context, ids []string, folderID string) error {
	if err := st.each(ctx, ids, "UPDATE sessions SET folder_id=? WHERE id=?", func(id string) []any { return []any{null(folderID), id} }); err != nil {
		return err
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	for _, id := range ids {
		if e := st.index[id]; e != nil {
			c := *e
			c.FolderID = folderID
			st.index[id] = &c
		}
	}
	return nil
}

// Change is an edit of several sessions at once.
type Change struct {
	IDs []string `json:"ids"`
	// Keys are the JSON names of the settings to take from Settings. One that
	// is not set there goes back to being inherited.
	Keys       []string `json:"keys"`
	Settings   Settings `json:"settings"`
	AddTags    []string `json:"addTags"`
	RemoveTags []string `json:"removeTags"`
}

// together lists the settings that Change may touch: those a folder can have.
// What weakens security is decided for one session at a time.
var together = strings.Fields(`username port credentialId key jumpHostId keepaliveSec connectTimeoutSec termType logEnabled proxy
	logName logAppend logDaily logLine logHeader logFooter charDelayMs lineDelayMs pastePrompt antiIdleSec antiIdleText deviceKind configCommand noPager scheme charset columns production`)

// Edit changes several sessions, or none if one of them does not allow it.
func (st *Store) Edit(ctx context.Context, c Change) error {
	keys := slices.Clone(c.Keys)
	for _, k := range keys {
		if !slices.Contains(together, k) {
			return fmt.Errorf("%s cannot be changed for several sessions", k)
		}
	}
	if slices.Contains(keys, "proxy") { // its login belongs to it
		keys = append(keys, "proxyCredentialId")
	}
	raw := func(s Settings) (m map[string]json.RawMessage) {
		_ = json.Unmarshal([]byte(js(s)), &m)
		return m
	}
	from := raw(c.Settings)
	st.writeMu.Lock()
	defer st.writeMu.Unlock()
	var list []*Session
	for _, id := range c.IDs {
		s, err := st.Get(ctx, id)
		if err != nil {
			return err
		}
		to := raw(s.Settings)
		for _, k := range keys {
			if v, ok := from[k]; ok {
				to[k] = v
			} else {
				delete(to, k)
			}
		}
		s.Settings = Settings{}
		if err := json.Unmarshal([]byte(js(to)), &s.Settings); err != nil {
			return err
		}
		s.Tags = slices.DeleteFunc(s.Tags, func(t string) bool { return slices.Contains(c.RemoveTags, t) })
		for _, t := range c.AddTags {
			if !slices.Contains(s.Tags, t) {
				s.Tags = append(s.Tags, t)
			}
		}
		if err := s.validate(); err != nil {
			return fmt.Errorf("%s: %w", s.Name, err)
		}
		if j := s.Settings.JumpHostID; j != nil && *j == s.ID {
			return fmt.Errorf("%s: %w", s.Name, errors.New("a session cannot be its own jump host"))
		}
		list = append(list, s)
	}
	return st.put(ctx, nil, list)
}

// Below returns the sessions in a folder and the folders in it.
func (st *Store) Below(ctx context.Context, folderID string, limit int) ([]Item, error) {
	return st.items(ctx, `WHERE folder_id IN (WITH RECURSIVE below(id) AS (SELECT ? UNION SELECT f.id FROM folders f JOIN below ON f.parent_id=below.id) SELECT id FROM below)
		ORDER BY name COLLATE NOCASE, id LIMIT ?`, folderID, limit)
}

// Items gives the sessions with these ids, in the same order. Those that do not
// exist are left out.
func (st *Store) Items(ctx context.Context, ids []string) ([]Item, error) {
	out := []Item{}
	for _, id := range ids {
		one, err := st.items(ctx, "WHERE id=?", id)
		if err != nil {
			return nil, err
		}
		out = append(out, one...)
	}
	return out, nil
}

// Named finds one session by its name, or by the names of its folders and
// itself with slashes between.
func (st *Store) Named(ctx context.Context, name string) (*Item, error) {
	list, err := st.items(ctx, "WHERE name=? COLLATE NOCASE LIMIT 1000", name)
	if err != nil {
		return nil, err
	}
	if len(list) == 1 {
		return &list[0], nil
	}
	folders, err := st.Folders(ctx)
	if err != nil {
		return nil, err
	}
	byID := map[string]Folder{}
	for _, f := range folders {
		byID[f.ID] = f
	}
	path := func(i Item) string {
		p := i.Name
		for n, id := 0, i.FolderID; id != "" && n <= len(folders); n++ {
			p, id = byID[id].Name+"/"+p, byID[id].ParentID
		}
		return p
	}
	if len(list) > 1 {
		var where []string
		for _, i := range list[:min(len(list), 5)] {
			where = append(where, path(i))
		}
		return nil, fmt.Errorf("several sessions have this name; write the folder too: %s", strings.Join(where, ", "))
	}
	at := strings.LastIndexByte(name, '/')
	if at < 0 {
		return nil, ErrNotFound
	}
	if list, err = st.items(ctx, "WHERE name=? COLLATE NOCASE", name[at+1:]); err != nil {
		return nil, err
	}
	want := "/" + strings.ToLower(strings.TrimPrefix(name, "/"))
	list = slices.DeleteFunc(list, func(i Item) bool { return !strings.HasSuffix("/"+strings.ToLower(path(i)), want) })
	switch len(list) {
	case 0:
		return nil, ErrNotFound
	case 1:
		return &list[0], nil
	}
	return nil, errors.New("several sessions have this name in folders with the same name")
}

func (st *Store) Touch(ctx context.Context, id string) error {
	_, err := st.db.ExecContext(ctx, "UPDATE sessions SET last_used_at=? WHERE id=?", time.Now().UnixMilli(), id)
	return err
}

// ---- inheritance ----

func (st *Store) Effective(ctx context.Context, s *Session) (Effective, error) {
	chain, err := st.ancestors(ctx, s.FolderID)
	if err != nil {
		return Effective{}, err
	}
	layers := []layer{{"session", s.Settings}}
	for _, f := range chain {
		if f.Name == "settings" || f.Name == "default" {
			f.Name += " " // these mean something else as an origin
		}
		// A folder's jump host does not apply to the jump host itself, which
		// uses the one from the folder above.
		if j := f.Settings.JumpHostID; j != nil && *j == s.ID && s.ID != "" {
			f.Settings.JumpHostID = nil
		}
		layers = append(layers, layer{f.Name, f.Settings})
	}
	if st.Defaults != nil {
		layers = append(layers, layer{"settings", st.Defaults().Common()})
	}
	e := resolve(layers)
	e.LegacyAlgorithms, e.Forwards, e.RemoteCommand = s.Settings.LegacyAlgorithms, s.Settings.Forwards, s.Settings.RemoteCommand
	e.LoginSteps = s.Settings.LoginSteps
	if e.ProxyCommand = s.Settings.ProxyCommand; e.ProxyCommand != "" {
		e.Proxy, e.ProxyCredentialID = "", "" // the session's own choice
	}
	// A folder's port is meant for SSH.
	if n := defaultPort(s.Protocol); n != 0 && s.Settings.Port == nil {
		e.Port, e.Origin["port"] = n, "default"
	}
	return e, nil
}

// Hop is one SSH server on the way to, and including, the target.
type Hop struct {
	Session   *Session
	Effective Effective
}

// Route returns the hops in connection order, target last.
func (st *Store) Route(ctx context.Context, s *Session) ([]Hop, error) {
	var out []Hop
	seen := map[string]bool{}
	for {
		if s.ID != "" && seen[s.ID] {
			return nil, errors.New("jump hosts form a loop")
		}
		if len(out) > maxJumps {
			return nil, fmt.Errorf("more than %d jump hosts", maxJumps)
		}
		seen[s.ID] = true
		e, err := st.Effective(ctx, s)
		if err != nil {
			return nil, err
		}
		out = append([]Hop{{s, e}}, out...)
		if e.JumpHostID == "" {
			return out, nil
		}
		next, err := st.Get(ctx, e.JumpHostID)
		if err != nil {
			return nil, fmt.Errorf("jump host for %s: %w", s.Name, err)
		}
		if next.Protocol != ProtocolSSH {
			return nil, fmt.Errorf("jump host %s is not an SSH session", next.Name)
		}
		s = next
	}
}

// ---- search ----

// score returns 0 for no match. Every whitespace-separated token must match,
// either as a substring anywhere or as a subsequence of the name. A whole word
// or a whole address counts for more, so that "sw1" finds core-sw1 before acc-sw10.
func (e *entry) score(tokens []string) int {
	total := 0
	for _, t := range tokens {
		i := strings.Index(e.name, t)
		if whole(e.name, t) || strings.EqualFold(e.Host, t) {
			total += 5
		}
		switch {
		case i == 0:
			total += 100
		case i > 0 && strings.IndexByte("-_. /", e.name[i-1]) >= 0:
			total += 80
		case i > 0:
			total += 60
		case strings.Contains(e.hay, t):
			total += 40
		case subsequence(e.name, t):
			total += 10
		default:
			return 0
		}
	}
	return total
}

// whole tells if t is in s with a separator, or nothing, on each side.
func whole(s, t string) bool {
	const separators = "-_. /"
	for from := 0; ; {
		i := strings.Index(s[from:], t)
		if i < 0 {
			return false
		}
		i += from
		end := i + len(t)
		if (i == 0 || strings.IndexByte(separators, s[i-1]) >= 0) && (end == len(s) || strings.IndexByte(separators, s[end]) >= 0) {
			return true
		}
		from = i + 1
	}
}

func subsequence(s, sub string) bool {
	for _, r := range sub {
		i := strings.IndexRune(s, r)
		if i < 0 {
			return false
		}
		s = s[i+len(string(r)):]
	}
	return true
}

func (st *Store) Search(query string, limit int) []Item {
	tokens := strings.Fields(strings.ToLower(query))
	out := []Item{}
	if len(tokens) == 0 {
		return out
	}
	if limit < 1 || limit > 500 {
		limit = 500
	}
	type hit struct {
		e *entry
		s int
	}
	better := func(a, b hit) int {
		if a.s != b.s {
			return b.s - a.s
		}
		if c := strings.Compare(a.e.name, b.e.name); c != 0 {
			return c
		}
		return strings.Compare(a.e.ID, b.e.ID)
	}
	// Keep only the best hits: a broad query matches everything, and sorting
	// 100,000 rows to show 200 dominated the search time.
	hits := make([]hit, 0, 2*limit)
	full := false
	st.mu.RLock()
	for _, e := range st.index {
		s := e.score(tokens)
		if s == 0 {
			continue
		}
		h := hit{e, s}
		if full && better(h, hits[limit-1]) > 0 {
			continue
		}
		if hits = append(hits, h); len(hits) == 2*limit {
			slices.SortFunc(hits, better)
			hits, full = hits[:limit], true
		}
	}
	st.mu.RUnlock()
	slices.SortFunc(hits, better)
	for _, h := range hits[:min(limit, len(hits))] {
		out = append(out, h.e.Item)
	}
	return out
}
