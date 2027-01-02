package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/geekterm/geekterm/internal/credentials"
	"github.com/geekterm/geekterm/internal/database"
	"github.com/geekterm/geekterm/internal/sessions"
	"github.com/geekterm/geekterm/internal/vault"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// A backup is put back in two steps. First it is copied into the data folder,
// opened and checked there, and made ready, while nothing that is in use is
// touched. The files change places when nothing is open: at the next start, or
// at once when the data could not be opened. What was there before is kept.

const (
	readyDir     = "restore"       // holds what is ready to take the place of the data
	planFile     = "plan.json"     // in it, and the last file that goes
	unready      = "restore-*.new" // the same, while it is being made
	keptPrefix   = "earlier-data-" // and the time: what was there before
	restoredFile = "restored.json" // what happened, until the user has seen it
)

// dataFiles belong together, and change places together. The database is last:
// where it is tells how far this has come.
var dataFiles = []string{dbName + "-wal", dbName + "-journal", dbName + "-shm", vault.FileName, dbName}

type plan struct {
	Kept  string `json:"kept"`            // the folder for what is there now
	Key   bool   `json:"key,omitempty"`   // the backup is encrypted, and its key is with it
	Empty bool   `json:"empty,omitempty"` // no backup: to begin again without data
	At    int64  `json:"at,omitempty"`    // when the backup was made, in milliseconds
	Sync  bool   `json:"sync,omitempty"`  // the synchronisation was on, and is not any more
	// SyncKey is where the keychain has the key of that. Nothing uses it after.
	SyncKey  string `json:"syncKey,omitempty"`
	SyncOwn  string `json:"syncOwn,omitempty"`  // and the private key of this computer
	Quiet    bool   `json:"quiet,omitempty"`    // something would have run by itself, and does not any more
	Programs int    `json:"programs,omitempty"` // sessions and folders that start a program to connect
	Legacy   int    `json:"legacy,omitempty"`   // sessions that were allowed old encryption, and are not any more
}

// Restored tells what happened when the files changed places.
type Restored struct {
	At     int64  `json:"at"`
	Kept   string `json:"kept"` // "" when there was nothing
	Empty  bool   `json:"empty"`
	Sync   bool   `json:"sync"`
	Failed string `json:"failed"`
	// See plan.
	Quiet    bool `json:"quiet"`
	Programs int  `json:"programs"`
	Legacy   int  `json:"legacy"`
}

var rename = os.Rename // fails in tests

// exists is also true when it cannot be told, so that nothing is written over.
func exists(path string) bool { _, err := os.Lstat(path); return !errors.Is(err, fs.ErrNotExist) }

// settle makes sure that files that were moved stay moved when the power goes.
func settle(dir string) {
	if runtime.GOOS == "windows" { // a folder cannot be opened for this there
		return
	}
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		d.Close()
	}
}

// swap puts what is ready in the place of the data in dir. It must not be open.
// After an interruption it goes on where it was. When it does not work, all is
// as before; only if not even that is possible, it returns an error.
func swap(dir string) error {
	clean(dir)
	ready := filepath.Join(dir, readyDir)
	b, err := os.ReadFile(filepath.Join(ready, planFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	p := plan{}
	if err == nil {
		err = json.Unmarshal(b, &p)
	}
	if err == nil && (!strings.HasPrefix(p.Kept, keptPrefix) || filepath.Base(p.Kept) != p.Kept) {
		err = errors.New("damaged")
	}
	if err != nil {
		return fmt.Errorf("%s: %w", filepath.Join(ready, planFile), err)
	}
	if !exists(filepath.Join(dir, p.Kept)) && exists(filepath.Join(dir, dbName)) && (p.Empty || exists(filepath.Join(ready, dbName))) {
		// Nothing has moved yet. The folder gets the time when that happens.
		p.Kept = keptPrefix + time.Now().Format("20060102-150405.000")
		if err := p.write(ready); err != nil {
			return err
		}
	}
	kept := filepath.Join(dir, p.Kept)
	at := func(in, name string) string { return filepath.Join(in, name) }
	// Once the database has moved there is nothing left to do but to clean up. The
	// one in dir may have been used since.
	over := func() bool {
		if p.Empty {
			return exists(at(kept, dbName)) || !exists(at(dir, dbName))
		}
		return !exists(at(ready, dbName))
	}
	// The key in dir is the one of the backup already.
	keyMoved := func() bool { return p.Key && !exists(at(ready, vault.FileName)) }
	res := Restored{At: p.At, Empty: p.Empty, Sync: p.Sync, Quiet: p.Quiet, Programs: p.Programs, Legacy: p.Legacy}
	if !over() {
		err := func() error {
			if err := os.MkdirAll(kept, 0o700); err != nil {
				return err
			}
			for _, n := range dataFiles {
				if !exists(at(dir, n)) || n == vault.FileName && keyMoved() {
					continue
				}
				if exists(at(kept, n)) {
					return fmt.Errorf("%s: %w", at(kept, n), fs.ErrExist)
				}
				if err := rename(at(dir, n), at(kept, n)); err != nil {
					return err
				}
			}
			settle(kept)
			settle(dir)
			if p.Empty {
				return nil
			}
			if p.Key && !keyMoved() {
				if err := rename(at(ready, vault.FileName), at(dir, vault.FileName)); err != nil {
					return err
				}
				settle(dir)
			}
			if exists(at(dir, dbName)) {
				return fmt.Errorf("%s: %w", at(dir, dbName), fs.ErrExist)
			}
			return rename(at(ready, dbName), at(dir, dbName))
		}()
		settle(dir)
		if err != nil {
			var back error
			if keyMoved() {
				back = rename(at(dir, vault.FileName), at(ready, vault.FileName))
			}
			for _, n := range slices.Backward(dataFiles) {
				if back == nil && exists(at(kept, n)) && !exists(at(dir, n)) {
					back = rename(at(kept, n), at(dir, n))
				}
			}
			if back != nil {
				return errors.Join(err, back)
			}
			_ = os.Remove(kept) // it is empty
			if err2 := discard(dir); err2 != nil {
				return errors.Join(err, err2)
			}
			res.Failed = err.Error()
			return res.save(dir)
		}
	}
	_ = os.Remove(kept) // only when nothing was there before
	if exists(kept) {
		res.Kept = p.Kept
	}
	if err := res.save(dir); err != nil {
		return err
	}
	if p.SyncKey != "" {
		_ = credentials.Keychain{}.Delete(p.SyncKey)
	}
	if p.SyncOwn != "" {
		_ = credentials.Keychain{}.Delete(p.SyncOwn)
	}
	if err := os.Remove(at(ready, planFile)); err != nil {
		return err
	}
	return os.RemoveAll(ready)
}

func (r Restored) save(dir string) error {
	b, _ := json.Marshal(r)
	return vault.WriteFile(filepath.Join(dir, restoredFile), b)
}

func readRestored(dir string) *Restored {
	b, err := os.ReadFile(filepath.Join(dir, restoredFile))
	r := &Restored{}
	if err != nil || json.Unmarshal(b, r) != nil {
		return nil
	}
	if r.Kept != "" {
		r.Kept = filepath.Join(dir, r.Kept)
	}
	return r
}

// clean removes what was left when making one ready was interrupted.
func clean(dir string) {
	left, _ := filepath.Glob(filepath.Join(escapeGlob(dir), unready))
	for _, p := range left {
		drop(p)
	}
}

// escapeGlob is for a folder with signs that mean something in a pattern.
func escapeGlob(dir string) string {
	if runtime.GOOS == "windows" {
		return strings.ReplaceAll(dir, "[", "[[]")
	}
	return strings.NewReplacer(`\`, `\\`, "[", `\[`, "*", `\*`, "?", `\?`).Replace(dir)
}

// drop removes a copy that is not used, and its key.
func drop(at string) {
	if exists(filepath.Join(at, planFile)) { // the key in the keychain is its own
		_ = keeper(at).Forget()
	}
	_ = os.RemoveAll(at)
}

// waiting tells whether something is ready for the next start.
func waiting(dir string) *plan {
	b, err := os.ReadFile(filepath.Join(dir, readyDir, planFile))
	p := &plan{}
	if err != nil || json.Unmarshal(b, p) != nil {
		return nil
	}
	return p
}

// discard removes what is ready. When files have changed places already, what
// is in use belongs to it, and it stays.
func discard(dir string) error {
	p := waiting(dir)
	if p == nil {
		return os.RemoveAll(filepath.Join(dir, readyDir))
	}
	if exists(filepath.Join(dir, p.Kept)) {
		return errors.New("a backup is being put back; start GeekTerm again first")
	}
	// Under another name at once, so that half of it is never taken for ready.
	old := filepath.Join(dir, strings.Replace(unready, "*", "dropped", 1))
	drop(old)
	if err := os.Rename(filepath.Join(dir, readyDir), old); err != nil {
		return err
	}
	drop(old)
	return nil
}

// ready writes the plan, and gives the folder its name when all is in it.
func (p plan) ready(dir, from string) error {
	p.Kept = keptPrefix + time.Now().Format("20060102-150405.000")
	if err := p.write(from); err != nil {
		return err
	}
	err := os.Rename(from, filepath.Join(dir, readyDir))
	settle(dir)
	return err
}

func (p plan) write(in string) error {
	b, _ := json.Marshal(p)
	err := vault.WriteFile(filepath.Join(in, planFile), b)
	settle(in)
	return err
}

// ---- the backup ----

// BackupInfo is what can be told about a file before it is put back.
type BackupInfo struct {
	Name      string `json:"name"`
	At        int64  `json:"at"` // milliseconds
	Encrypted bool   `json:"encrypted"`
	Password  bool   `json:"password"` // it must be typed; the keychain does not have the key
}

// keysOf are the files that may have the key of a backup: the one that is
// written beside it, and the one of a data folder.
func keysOf(path string) (l []string) {
	dir, name := filepath.Split(path)
	for _, n := range []string{strings.TrimSuffix(name, filepath.Ext(name)) + ".key", vault.FileName} {
		if st, err := os.Stat(filepath.Join(dir, n)); err == nil && st.Mode().IsRegular() && !slices.Contains(l, filepath.Join(dir, n)) {
			l = append(l, filepath.Join(dir, n))
		}
	}
	return l
}

func lookAt(ctx context.Context, path string) (*BackupInfo, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if strings.EqualFold(filepath.Ext(path), ".key") {
		return nil, errors.New("this is the key to a backup. Choose the backup itself, which is beside it")
	}
	if !st.Mode().IsRegular() || st.Size() == 0 {
		return nil, database.ErrNotOurs
	}
	x := &BackupInfo{Name: filepath.Base(path), At: st.ModTime().UnixMilli()}
	if x.Encrypted, err = database.IsEncrypted(path); err != nil || !x.Encrypted {
		return x, err
	}
	keys := keysOf(path)
	if len(keys) == 0 {
		return nil, fmt.Errorf("this is not a backup from GeekTerm, or it is encrypted and its key is missing. The key is a file named %s, and must be beside it", strings.TrimSuffix(x.Name, filepath.Ext(x.Name))+".key")
	}
	x.Password = true
	for _, k := range keys {
		key, err := vault.Keeper{Dir: filepath.Dir(k), File: filepath.Base(k), Chain: keeper("").Chain}.Key(ctx)
		clear(key)
		x.Password = x.Password && err != nil
	}
	return x, nil
}

// stage makes a backup ready to take the place of the data in dir. The file that
// the user has chosen is only read. here is the synchronisation that this
// computer takes part in, if that is known.
func stage(ctx context.Context, dir, from, password string, here *syncConfig) (err error) {
	info, err := lookAt(ctx, from)
	if err != nil {
		return err
	}
	if a, err := os.Stat(from); err == nil {
		if b, err := os.Stat(filepath.Join(dir, dbName)); err == nil && os.SameFile(a, b) {
			return errors.New("this is the data in use. Choose a backup")
		}
	}
	if from, err = filepath.EvalSymlinks(from); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	clean(dir)
	tmp, err := os.MkdirTemp(dir, unready)
	if err != nil {
		return err
	}
	keyed := false
	defer func() {
		if err != nil {
			if keyed {
				_ = keeper(tmp).Forget()
			}
			_ = os.RemoveAll(tmp)
		}
	}()
	db := filepath.Join(tmp, dbName)
	var made []string
	for _, x := range []string{"", "-wal", "-journal"} { // a copied data folder has these
		if err := copyTree(from+x, db+x, &made); err != nil {
			return err
		}
	}
	var key []byte
	defer func() { clear(key) }()
	if info.Encrypted {
		if key, err = fit(ctx, tmp, keysOf(from), password); err != nil {
			return err
		}
	} else if err := database.Look(ctx, db, nil); err != nil {
		return err
	}
	p := plan{Key: info.Encrypted, At: info.At}
	if err = prepare(ctx, db, key, here, &p); err != nil {
		return err
	}
	if here != nil {
		p.SyncKey, p.SyncOwn = here.Key, here.Identity
	}
	if info.Encrypted {
		// An entry of its own, so that removing the one of the old data, or of
		// this copy, does not take the key from the other.
		if err := keeper(tmp).Renew(key); err != nil {
			return err
		}
		keyed = true
	}
	list, err := os.ReadDir(tmp)
	if err != nil {
		return err
	}
	for _, e := range list { // copies from an upgrade, which came from the backup
		if n := e.Name(); n != dbName && n != vault.FileName {
			if err := os.RemoveAll(filepath.Join(tmp, n)); err != nil {
				return err
			}
		}
	}
	if err := discard(dir); err != nil { // one that was chosen before
		return err
	}
	return p.ready(dir, tmp)
}

// fit finds the key that opens the copy in tmp, and puts its file beside it.
func fit(ctx context.Context, tmp string, files []string, password string) (key []byte, err error) {
	for _, f := range files {
		b, err2 := os.ReadFile(f)
		if err2 == nil {
			err2 = vault.WriteFile(filepath.Join(tmp, vault.FileName), b)
		}
		if err2 == nil {
			if password != "" {
				key, err2 = keeper(tmp).Open(password)
			} else {
				key, err2 = keeper(tmp).Key(ctx)
			}
		}
		if err2 == nil {
			if err2 = database.Look(ctx, filepath.Join(tmp, dbName), key); err2 == nil {
				return key, nil
			}
			clear(key)
		}
		if err == nil { // the one that has the name of the backup says the most
			err = err2
		}
	}
	return nil, err
}

// prepare brings the copy to this version, and takes it out of the
// synchronisation. What it knew then would make everything that was deleted
// since go away again, and older data count as what this computer has. As it
// knows nothing, it begins like a new computer when it is turned on again: then
// nothing is deleted anywhere because it is not in the backup, and what others
// have changed since is kept.
//
// A backup can come from somebody else, so nothing in it runs by itself.
func prepare(ctx context.Context, path string, key []byte, here *syncConfig, p *plan) (err error) {
	db, err := database.OpenWith(ctx, path, key)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	if err := db.Genuine(ctx); err != nil {
		return err
	}
	if err := quiet(ctx, db, p); err != nil {
		return err
	}
	now, before := syncConfig{}, syncConfig{}
	for k, x := range map[string]*syncConfig{syncKey: &now, syncBefore: &before} {
		v, err := db.Setting(ctx, k)
		if err != nil {
			return err
		}
		_ = json.Unmarshal([]byte(v), x)
	}
	p.Sync = now.ID != "" || here != nil && here.Dir != ""
	if now.ID != "" {
		before = former(now)
	}
	if here != nil && here.ID != "" {
		before = former(*here)
		if here.Dir != "" {
			// It goes on until this takes its place, and then never again.
			before.Off = math.MaxInt64
		}
	}
	// The name is only for removing the file that this computer had.
	text := ""
	if before.ID != "" {
		text = string(pack(before))
	}
	if _, err := db.ExecContext(ctx, "DELETE FROM sync_records"); err != nil {
		return err
	}
	for k, v := range map[string]string{syncKey: "", syncBefore: text} {
		if err := db.SetSetting(ctx, k, v); err != nil {
			return err
		}
	}
	return db.Audit(ctx, "data.restored", "")
}

// quiet turns off what would open or run without anyone asking for it.
func quiet(ctx context.Context, db *database.DB, p *plan) error {
	// The last two are files on servers that GeekTerm would delete or go on with.
	for _, k := range []string{"startup", "workspace", leftoverSetting, resumeSetting} {
		v, err := db.Setting(ctx, k)
		if err != nil {
			return err
		}
		p.Quiet = p.Quiet || k == "startup" && v != "" && v != "[]" && v != "null"
		if err := db.SetSetting(ctx, k, ""); err != nil {
			return err
		}
	}
	// The program for local terminals can be any, also one on the network.
	v, err := db.Setting(ctx, "preferences")
	if err != nil {
		return err
	}
	if text, gone, err := without(v, "shell"); err == nil && len(gone) > 0 {
		for _, x := range gone {
			p.Quiet = p.Quiet || string(x) != `""`
		}
		if err := db.SetSetting(ctx, "preferences", text); err != nil {
			return err
		}
	}
	v, err = db.Setting(ctx, schedulesKey)
	if err != nil {
		return err
	}
	var list []Schedule
	if v != "" && json.Unmarshal([]byte(v), &list) != nil {
		list = nil // it could not be used either
	}
	for i := range list {
		p.Quiet = p.Quiet || list[i].On
		list[i].On = false
	}
	if list != nil {
		v = string(pack(list))
	} else {
		v = ""
	}
	if err := db.SetSetting(ctx, schedulesKey, v); err != nil {
		return err
	}
	return forbid(ctx, db, p)
}

// forbid takes back the permission to use old encryption. It was given on the
// computer that made the backup, for the servers it had then. Programs that
// connect are only counted, as a session is of no use without its own.
func forbid(ctx context.Context, db *database.DB, p *plan) error {
	changed := map[int64]string{} // by the row, as the ID is what the file says
	look := func(table string, each func(row int64, text string) (string, error)) error {
		rows, err := db.QueryContext(ctx, "SELECT rowid, settings FROM "+table)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var row int64
			var text string
			if err := rows.Scan(&row, &text); err != nil {
				return err
			}
			text, err := each(row, text)
			if err != nil {
				return err
			}
			// As it is read later, also when a name is there twice. What cannot
			// be read then must not take the place of data that can.
			set := sessions.Settings{}
			if err := json.Unmarshal([]byte(text), &set); err != nil {
				return fmt.Errorf("the backup is damaged: %w", err)
			}
			if set.ProxyCommand != "" {
				p.Programs++
			}
		}
		return rows.Err()
	}
	if err := look("folders", func(_ int64, text string) (string, error) { return text, nil }); err != nil { // they cannot allow it
		return err
	}
	if err := look("sessions", func(row int64, text string) (string, error) {
		now, gone, err := without(text, "legacyAlgorithms")
		if err != nil {
			return "", fmt.Errorf("the backup is damaged: %w", err)
		}
		if len(gone) == 0 {
			return text, nil
		}
		was := sessions.Settings{}
		if json.Unmarshal([]byte(text), &was) == nil && was.LegacyAlgorithms {
			p.Legacy++
		}
		changed[row] = now
		return now, nil
	}); err != nil {
		return err
	}
	for row, text := range changed {
		if _, err := db.ExecContext(ctx, "UPDATE sessions SET settings=? WHERE rowid=?", text, row); err != nil {
			return err
		}
	}
	// The same as at the start, where it would be too late to say no.
	if _, err := sessions.NewStore(ctx, db); err != nil {
		return fmt.Errorf("the backup is damaged: %w", err)
	}
	return nil
}

// without takes a name, in any case, out of a JSON object, and gives what it
// held. The others keep their order, as the last one counts when a name is
// there twice.
func without(text, name string) (string, []json.RawMessage, error) {
	all := map[string]json.RawMessage{}
	if err := json.Unmarshal([]byte(text), &all); err != nil || len(all) == 0 {
		return text, nil, err
	}
	var gone []json.RawMessage
	out := []byte("{")
	d := json.NewDecoder(strings.NewReader(text))
	if _, err := d.Token(); err != nil { // the bracket
		return text, nil, err
	}
	for d.More() {
		k, err := d.Token()
		if err != nil {
			return text, nil, err
		}
		var v json.RawMessage
		if err := d.Decode(&v); err != nil {
			return text, nil, err
		}
		if strings.EqualFold(k.(string), name) {
			gone = append(gone, v)
			continue
		}
		if len(out) > 1 {
			out = append(out, ',')
		}
		out = append(append(append(out, pack(k)...), ':'), v...)
	}
	return string(append(out, '}')), gone, nil
}

func former(x syncConfig) syncConfig {
	if x.Was != "" {
		x.Device = x.Was
	}
	return syncConfig{ID: x.ID, Line: x.Line, Device: x.Device, Former: x.Former, Off: x.Off}
}

// ---- what was there before ----

// KeptData is data that a backup, or empty data, has taken the place of.
type KeptData struct {
	Name string `json:"name"`
	Dir  string `json:"dir"`
	At   int64  `json:"at"` // when it was replaced
}

func keptIn(dir string) []KeptData {
	list, _ := os.ReadDir(dir)
	out := []KeptData{}
	for _, e := range list {
		text, ok := strings.CutPrefix(e.Name(), keptPrefix)
		at, err := time.ParseInLocation("20060102-150405.000", text, time.Local)
		if ok && err == nil && e.IsDir() {
			out = append(out, KeptData{e.Name(), filepath.Join(dir, e.Name()), at.UnixMilli()})
		}
	}
	return out
}

func deleteKept(dir string) (err error) {
	for _, n := range dataFiles {
		if e := os.Remove(filepath.Join(dir, n)); e != nil && !errors.Is(e, fs.ErrNotExist) {
			err = errors.Join(err, e)
		}
	}
	return errors.Join(err, os.Remove(dir)) // only its own files are deleted
}

// ownIn are the files to take along from dir, or to delete there.
func ownIn(dir string) []string {
	l := slices.Clone(ownFiles)
	for _, k := range keptIn(dir) {
		l = append(l, k.Name)
	}
	return l
}

// ---- for the windows ----

// picked is the backup that the user has chosen. The page never names a file.
type picked struct {
	mu   sync.Mutex
	path string
}

func (p *picked) pick(ctx context.Context) (*BackupInfo, error) {
	path, err := dialogFor(ctx, application.Get().Dialog.OpenFile()).PromptForSingleSelection()
	if err != nil || path == "" {
		return nil, err
	}
	x, err := lookAt(ctx, path)
	if err == nil {
		p.set(path)
	}
	return x, err
}

func (p *picked) set(path string) { p.mu.Lock(); p.path = path; p.mu.Unlock() }

func (p *picked) get() (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.path == "" {
		return "", errors.New("choose a backup first")
	}
	return p.path, nil
}

// PickBackup asks for a backup and tells about it. nil is when the user cancels.
func (s *DataService) PickBackup(ctx context.Context) (*BackupInfo, error) {
	if s.c.Locked() {
		return nil, errLocked
	}
	return s.backup.pick(ctx)
}

// Restore makes the chosen backup ready. It takes the place of the data when
// GeekTerm starts the next time. The password of the lock is asked for, as
// another one may count after that, or none.
func (s *DataService) Restore(ctx context.Context, lock, password string) error {
	end, err := s.begin()
	if err != nil {
		return err
	}
	defer end()
	path, err := s.backup.get()
	if err != nil {
		return err
	}
	if _, err := NewSystemService(s.c).mayChangeLock(lock); err != nil {
		return err
	}
	ctx = context.WithoutCancel(ctx)
	if err := stage(ctx, s.c.Dir, path, password, s.c.takesPart(ctx)); err != nil {
		return err
	}
	_ = s.c.DB.Audit(ctx, "data.restore", filepath.Base(path))
	changed("data")
	return nil
}

// takesPart is the synchronisation of this computer, on or off. Dir is only
// there when it is on.
func (c *Core) takesPart(ctx context.Context) *syncConfig {
	c.Sync.one.Lock()
	defer c.Sync.one.Unlock()
	if c.Sync.conf.ID != "" {
		x := c.Sync.conf
		return &x
	}
	x := &syncConfig{}
	if v, err := c.DB.Setting(ctx, syncBefore); err != nil || json.Unmarshal([]byte(v), x) != nil {
		return nil
	}
	return x
}

// CancelRestore leaves the data as it is.
func (s *DataService) CancelRestore() error {
	end, err := s.begin()
	if err != nil {
		return err
	}
	defer end()
	err = discard(s.c.Dir)
	changed("data")
	return err
}

// RestoreSeen is when the user has read what happened.
func (s *DataService) RestoreSeen() error {
	if s.c.Locked() {
		return errLocked
	}
	err := os.Remove(filepath.Join(s.c.Dir, restoredFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// DeleteKept deletes data that was replaced.
func (s *DataService) DeleteKept(ctx context.Context, name string) error {
	end, err := s.begin()
	if err != nil {
		return err
	}
	defer end()
	for _, k := range keptIn(s.c.Dir) {
		if k.Name == name {
			_ = keeper(k.Dir).Forget() // there is none when it is not encrypted
			err := deleteKept(k.Dir)
			_ = s.c.DB.Audit(ctx, "data.kept-deleted", name)
			changed("data")
			return err
		}
	}
	return nil
}

// PickBackup is as in DataService, before the data is open.
func (s *SetupService) PickBackup(ctx context.Context) (*BackupInfo, error) {
	return s.backup.pick(ctx)
}

// Restore puts the chosen backup in the place of data that cannot be opened, or
// where there is none. Data that opens has a lock, and is not reached from here.
func (s *SetupService) Restore(ctx context.Context, password string) (SetupResult, error) {
	s.busy <- struct{}{}
	defer func() { <-s.busy }()
	path, err := s.backup.get()
	if err != nil {
		return SetupResult{}, err
	}
	return s.replace(ctx, func(dir string) error { return stage(context.WithoutCancel(ctx), dir, path, password, nil) })
}

// Empty begins again without data. The old data is kept.
func (s *SetupService) Empty(ctx context.Context) (SetupResult, error) {
	s.busy <- struct{}{}
	defer func() { <-s.busy }()
	if s.need != needKey && s.need != needRepair {
		return SetupResult{}, errors.New("the data can be opened")
	}
	return s.replace(ctx, func(dir string) error {
		if err := discard(dir); err != nil {
			return err
		}
		clean(dir)
		tmp, err := os.MkdirTemp(dir, unready)
		if err != nil {
			return err
		}
		return plan{Empty: true}.ready(dir, tmp)
	})
}

func (s *SetupService) replace(ctx context.Context, ready func(dir string) error) (SetupResult, error) {
	if s.need == "" {
		return SetupResult{}, errors.New("the data can be opened")
	}
	dir := s.dir
	if s.need == needDrive { // what is on the drive stays there
		dir = s.place.Dir
	}
	// One that was interrupted ends first, or the old data would be lost sight of.
	if err := swap(dir); err != nil {
		return SetupResult{}, err
	}
	if err := ready(dir); err != nil {
		return SetupResult{}, err
	}
	back := func() error { return nil }
	if s.need == needDrive {
		was, err := readLocation(s.place.Dir)
		if err == nil {
			err = (location{}).save(s.place.Dir)
		}
		if err != nil {
			return SetupResult{}, errors.Join(err, discard(dir))
		}
		// When it fails, the data on the drive must still be found.
		back = func() error { return was.save(s.place.Dir) }
	}
	if err := swap(dir); err != nil {
		if exists(filepath.Join(dir, readyDir, dbName)) { // or the data is here now
			err = errors.Join(err, back())
		}
		return SetupResult{}, err
	}
	if r := readRestored(dir); r != nil && r.Failed != "" {
		return SetupResult{}, errors.Join(errors.New(r.Failed), back())
	}
	s.dir = dir
	return s.next(ctx)
}
