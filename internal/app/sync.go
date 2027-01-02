package app

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/geekterm/geekterm/internal/cloud"
	"github.com/geekterm/geekterm/internal/credentials"
	"github.com/geekterm/geekterm/internal/direct"
	"github.com/geekterm/geekterm/internal/vault"
	"github.com/google/uuid"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	syncKey    = "sync"           // the setting
	syncBefore = "sync-before"    // what it was when it was turned off
	syncLook   = 30 * time.Second // how often the folder is looked at
	syncWhole  = 10 * time.Minute // how often everything is, also without a reason
	syncSoon   = 2 * time.Second  // after a change here
	syncMend   = 30 * time.Minute // how long its file must be damaged before it is made anew
	syncWait   = 10 * time.Minute // how long its file may take to come before the user is asked
)

// syncConfig is saved in the database, without the key.
type syncConfig struct {
	Dir    string `json:"dir"`
	ID     string `json:"id"`
	Key    string `json:"key"`    // where in the keychain it is
	Device string `json:"device"` // this computer
	// Join is on until this computer has taken in what is in the folder.
	// Before that, nothing here may count as newer than what is there.
	Join bool `json:"join,omitempty"`
	// Again is on until the first time that one that goes on from another has
	// looked. What was changed here meanwhile may be older than what the others
	// bring, and nobody is there yet to compare with.
	Again bool `json:"again,omitempty"`
	// Was is its name when it took part before, if what it knew then is still
	// here. That is how it is named in there.
	Was string `json:"was,omitempty"`
	// Line is where it goes on from; see cloud.Folder.
	Line string `json:"line,omitempty"`
	Back bool   `json:"back,omitempty"` // this too
	// Undelete is on until it has joined one that was started with a backup. What
	// is known to be deleted does not count then.
	Undelete bool `json:"undelete,omitempty"`
	// Former are its names from before, until the files with them are removed.
	Former []syncFormer `json:"former,omitempty"`
	Off    int64        `json:"off,omitempty"` // when it was turned off, in milliseconds
	// Direct is without a cloud program; see syncdirect.go. Identity is where the
	// private key of this computer is in the keychain.
	Direct   bool   `json:"direct,omitempty"`
	Identity string `json:"identity,omitempty"`
}

type syncFormer struct {
	Device string `json:"device"`
	Off    int64  `json:"off"` // when it was turned off, 0 is not known
}

// wrote tells whether a file with the former name is from this computer. The data
// may be a copy from one that still takes part, and writes the same file.
func (x syncFormer) wrote(f *cloud.File) bool {
	if f.Left {
		return x.Off == 0 || f.At <= x.Off
	}
	host, _ := os.Hostname()
	if f.Peer != nil { // directly it has another name
		host = direct.Hostname()
	}
	return f.Name == host && f.At <= x.Off
}

// SyncOther is another computer.
type SyncOther struct {
	Name string `json:"name"`
	At   int64  `json:"at"` // when it last wrote something, in milliseconds
}

// SyncState is what the window shows.
type SyncState struct {
	On      bool          `json:"on"`
	Dir     string        `json:"dir"`
	Kind    string        `json:"kind"` // of the cloud program, "" when it is not known
	Busy    bool          `json:"busy"`
	Last    int64         `json:"last"` // milliseconds; 0 is never since the start
	Error   string        `json:"error"`
	Skipped []string      `json:"skipped"` // what could not be used here
	Others  []SyncOther   `json:"others"`
	Missing []SyncMissing `json:"missing"`
	Damaged bool          `json:"damaged"` // the file of this computer, or it does not come, and it waits

	SyncDirect
}

// syncer keeps this computer and others alike.
type syncer struct {
	c    *Core
	emit func()

	one    sync.Mutex // one at a time, and none while it is turned on or off
	conf   syncConfig
	folder *cloud.Folder
	fresh  bool // the first time since the start
	whole  time.Time
	had    bool             // its file was read or written whole since the start
	remake bool             // the user says that its file is damaged
	lost   bool             // not all of two computers fitted together when they met
	renew  bool             // its file was set aside, and the new one is not written yet
	mend   time.Duration    // shorter in tests
	wait   time.Duration    // this too
	now    func() time.Time // wrong in tests

	mu    sync.Mutex
	state SyncState
	dirty bool

	near nearby

	wake chan struct{}
	stop context.CancelFunc
	done chan struct{}
}

func newSyncer(c *Core) *syncer {
	return &syncer{c: c, mend: syncMend, wait: syncWait, now: time.Now, wake: make(chan struct{}, 1), emit: func() { changed("sync") },
		state: SyncState{Skipped: []string{}, Others: []SyncOther{}, Missing: []SyncMissing{}}}
}

// start goes on where the last run of the program ended.
func (s *syncer) start(ctx context.Context) {
	v, err := s.c.DB.Setting(ctx, syncKey)
	if err == nil && v != "" {
		err = json.Unmarshal([]byte(v), &s.conf)
	}
	if err != nil {
		slog.Error("synchronisation", "error", err)
	}
	if s.conf.Direct { // the data may have been moved
		s.conf.Dir = s.place()
	}
	if s.conf.ID != "" {
		s.show(func(x *SyncState) {
			x.Direct = s.conf.Direct
			x.On, x.Dir, x.Kind = true, s.conf.Dir, cloud.In(s.conf.Dir)
		})
		s.dirty = true
	}
	ctx, s.stop = context.WithCancel(context.Background())
	s.done = make(chan struct{})
	go s.run(ctx)
}

func (s *syncer) run(ctx context.Context) {
	defer close(s.done)
	t := time.NewTicker(syncLook)
	defer t.Stop()
	for {
		s.pass(ctx, false)
		s.talk(ctx, false)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.wake:
			select {
			case <-ctx.Done():
				return
			case <-time.After(syncSoon): // more may come
			}
		}
	}
}

// close sends what was changed last, if the cloud program answers at once.
func (s *syncer) close() {
	if s.stop == nil {
		return
	}
	defer s.endTalks()
	s.stop()
	select {
	case <-s.done:
	case <-time.After(5 * time.Second):
		return
	}
	s.mu.Lock()
	dirty := s.dirty
	s.mu.Unlock()
	if dirty {
		ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		s.pass(ctx, true)
		if n := s.node(); n != nil {
			n.Round(ctx, true)
		}
	}
}

// Changed tells that something here is not as it was.
func (s *syncer) Changed() {
	s.mu.Lock()
	s.dirty = true
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Changed is told about everything that is changed in the program.
func (c *Core) Changed(what string) {
	switch what {
	case "sync", "data", "lock", "hostkeys", "configs", "schedules", "startup":
		return // these stay on this computer
	}
	if c.Sync != nil {
		c.Sync.Changed()
	}
}

func (s *syncer) show(f func(*SyncState)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f(&s.state)
}

// pass brings both sides up to date. now is when the user asks for it.
func (s *syncer) pass(ctx context.Context, now bool) error {
	s.one.Lock()
	defer s.one.Unlock()
	if s.conf.ID == "" || s.near.meeting.Load() > 0 { // it goes on when they have met
		return nil
	}
	return s.passLocked(ctx, now)
}

func (s *syncer) passLocked(ctx context.Context, now bool) error {
	s.mu.Lock()
	dirty := s.dirty || now || time.Since(s.whole) > syncWhole
	s.dirty = false
	before := s.state
	s.mu.Unlock()
	skipped, worked, err := s.bring(ctx, dirty)
	if s.conf.Direct && errors.Is(err, cloud.ErrFetch) {
		err = errors.New("no other computer has answered yet")
	}
	if ctx.Err() != nil && err != nil {
		s.show(func(x *SyncState) { s.dirty = true })
		return err
	}
	s.show(func(x *SyncState) {
		x.Error = ""
		if err != nil {
			x.Error = err.Error()
			s.dirty = s.dirty || dirty // tried again the next time
		} else {
			x.Last = time.Now().UnixMilli()
		}
		if worked {
			x.Skipped = skipped
		}
	})
	s.mu.Lock()
	news := worked || before.Error != s.state.Error || before.Damaged != s.state.Damaged
	s.mu.Unlock()
	if news {
		s.emit()
	}
	return err
}

func (s *syncer) open(ctx context.Context) error {
	if s.folder != nil {
		return nil
	}
	if s.conf.Direct {
		return s.openDirect(ctx)
	}
	key, err := vault.FromChain(ctx, credentials.Keychain{}, s.conf.Key)
	if err != nil {
		return errors.New("the key for the synchronisation is not in the keychain of this computer; turn it off and on again with the password")
	}
	s.folder, s.fresh = &cloud.Folder{Dir: s.conf.Dir, ID: s.conf.ID, Key: key, Line: s.conf.Line, Back: s.conf.Back}, true
	s.had, s.renew = false, false
	return nil
}

func (s *syncer) bring(ctx context.Context, dirty bool) (skipped []string, worked bool, err error) {
	if err := s.open(ctx); err != nil {
		return nil, false, err
	}
	files, news, bad := s.folder.Read(ctx)
	if !s.folder.Looked() {
		return nil, false, bad
	}
	node := s.node()
	if s.conf.Direct {
		if node == nil { // it ends
			return nil, false, errSyncOff
		}
		if node.Book().Out != "" {
			return nil, false, errSyncOut
		}
		if files = s.allowed(node, files); s.otherwise(node, files) {
			dirty = true
		}
	}
	// The file of this computer is damaged. If it was whole since the start, what
	// was in it is here, and it is made again: after a while, or at once when other
	// computers wait for it. Otherwise the data may be older, such as from a
	// backup, and the file on its way: then only the user can tell. What the others
	// change is read meanwhile. Nothing here is changed, and the file is kept.
	own := cmp.Or(s.conf.Was, s.conf.Device) // it comes back: the file it had before
	since, broken := s.folder.Damaged(own)
	late, unread := s.folder.Unread(own)
	alone := !slices.ContainsFunc(files, func(f *cloud.File) bool { return f.Device != s.conf.Device && !f.Left })
	// Without a cloud program it is not on its way: the others have a copy, and
	// send it back.
	if unread && (s.remake || s.conf.Direct) || broken && s.had && (!alone || since >= s.mend) {
		if err := s.setAside(ctx, own); err != nil {
			return nil, false, err
		}
		files, news, bad = s.folder.Read(ctx)
		if s.conf.Direct {
			files = s.allowed(node, files)
		}
		_, broken = s.folder.Damaged(own)
		late, unread = s.folder.Unread(own)
	}
	// The same goes for one that cannot be read or is only in the cloud. Mostly it
	// comes by itself, so the user is asked later.
	hold := broken || unread && !s.had
	s.show(func(x *SyncState) { x.Damaged = broken || hold && late >= s.wait })
	dirty = dirty || s.renew
	if hold {
		bad = cmp.Or(bad, cloud.ErrFetch)
	}
	if hold && s.conf.Join { // it cannot begin without knowing what it had
		return nil, false, bad
	}
	// When only others are damaged, the file of this computer is written.
	absent := !s.conf.Join && !errors.Is(bad, cloud.ErrFetch) && s.folder.Absent(s.conf.Device)
	if files == nil && bad != nil && !s.renew && !absent {
		return nil, false, bad
	}
	if !dirty && !news && !s.fresh {
		return nil, false, bad
	}
	var records []cloud.Record
	var mine *cloud.File
	others := map[string]*cloud.File{}
	for _, f := range files {
		records = append(records, f.Records...)
		if f.Device == s.conf.Device {
			if mine == nil || f.At > mine.At {
				mine = f
			}
		} else if o := others[f.Device]; o == nil || f.At > o.At {
			others[f.Device] = f
		}
	}
	if s.conf.Join && (len(others) == 0 && s.conf.Was == "" || errors.Is(bad, cloud.ErrFetch)) {
		return nil, false, cmp.Or(bad, cloud.ErrFetch)
	}
	all, w, need, err := s.merge(ctx, records)
	if err != nil {
		return nil, false, err
	}
	s.conf.Join, s.conf.Again, s.conf.Undelete, s.conf.Was = false, false, false, "" // merge has saved that
	s.fresh, s.whole = false, time.Now()
	for _, x := range w.skipped {
		skipped = append(skipped, x.Error())
	}
	if s.lost {
		skipped = append(skipped, errLost.Error())
	}
	if skipped == nil {
		skipped = []string{}
	}
	list := func() {
		l := []SyncOther{}
		for _, f := range others {
			if !f.Left {
				l = append(l, SyncOther{f.Name, f.At})
			}
		}
		slices.SortFunc(l, func(a, b SyncOther) int { return int(max(-1, min(1, b.At-a.At))) })
		s.show(func(x *SyncState) { x.Others, x.Missing = l, need })
	}
	list()
	if hold { // not over a file that has not been read
		return skipped, true, bad
	}
	s.had = s.had || mine != nil && !unread
	// A copy of the data on another computer may have said that this one left.
	if mine == nil || mine.Left || s.renew || s.conf.Direct && s.otherwise(node, []*cloud.File{mine}) || !sameRecords(mine.Records, all) {
		var left *cloud.File
		if mine != nil && mine.Left {
			left = mine
		}
		if err := s.write(ctx, s.folder, all, left, false); err != nil {
			return skipped, true, err
		}
		s.had, s.renew = true, false
	}
	if len(s.conf.Former) > 0 {
		s.forget(ctx, others)
		list()
	}
	return skipped, true, bad
}

// forget removes what this computer wrote under its former names. All of it is in
// the new file now. Otherwise it would be shown as another computer.
func (s *syncer) forget(ctx context.Context, others map[string]*cloud.File) {
	left := []syncFormer{}
	for _, x := range s.conf.Former {
		if _, unread := s.folder.Unread(x.Device); unread {
			left = append(left, x)
			continue
		}
		f := others[x.Device]
		if s.folder.Absent(x.Device) || f == nil || !x.wrote(f) {
			continue // gone, or of a computer that takes part
		}
		if s.conf.Direct && f.Left {
			// It is not shown, and others may know some of the computers only
			// through it. To remove it would part them.
			continue
		}
		drop := s.folder.Forget
		if s.conf.Direct {
			drop = s.dropFormer
		}
		if err := drop(x.Device); err != nil {
			left = append(left, x)
			continue
		}
		delete(others, x.Device)
	}
	if len(left) == len(s.conf.Former) {
		return
	}
	conf := s.conf
	conf.Former = left
	if err := s.c.DB.SetSetting(ctx, syncKey, string(pack(conf))); err != nil {
		slog.Error("synchronisation", "error", err)
		return // done again the next time
	}
	s.conf = conf
}

// setAside keeps the unreadable file of this computer under another name.
func (s *syncer) setAside(ctx context.Context, device string) error {
	name, err := s.folder.SetAside(device)
	if err != nil {
		return err
	}
	slog.Warn("synchronisation: the file of this computer could not be read and is made again", "kept", name)
	_ = s.c.DB.Audit(ctx, "sync.damaged", name)
	s.renew = true
	return nil
}

func sameRecords(a, b []cloud.Record) bool {
	return slices.EqualFunc(a, b, func(x, y cloud.Record) bool {
		return x.Key == y.Key && x.At == y.At && x.By == y.By && x.Gone == y.Gone && bytes.Equal(x.Value, y.Value)
	})
}

// merge is one transaction, so that nothing can be changed while it looks.
func (s *syncer) merge(ctx context.Context, others []cloud.Record) (all []cloud.Record, w written, need []SyncMissing, err error) {
	s.c.desk.Lock() // the lists are read and written back by others
	defer s.c.desk.Unlock()
	tx, err := s.c.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, w, nil, err
	}
	defer tx.Rollback()
	known, err := loadKnown(ctx, tx)
	if err != nil {
		return nil, w, nil, err
	}
	was := make(map[string]cloud.Entry, len(known))
	for k, e := range known {
		was[k] = e
	}
	me := s.conf.Device
	begins := s.conf.Join || s.conf.Again || len(known) == 0 && len(others) > 0
	var j joiner
	if begins {
		if err := j.bothLayouts(ctx, tx, known, others); err != nil {
			return nil, w, nil, err
		}
	}
	// Under another name everything with something of its own would seem changed.
	local, err := localData(ctx, tx, known, cmp.Or(s.conf.Was, me))
	if err != nil {
		return nil, w, nil, err
	}
	if s.conf.Undelete {
		for k, e := range known {
			// The lists are put together, as with any computer that knows nothing.
			if e.Gone || e.Seen != nil && local[k] == nil || k == "commands" || k == "keys" || k == "scratchpad" {
				delete(known, k)
			}
		}
	}
	now := s.now().UnixMilli()
	todo := cloud.Merge(known, local, others, me, now, begins, j.join)
	if s.fresh { // what could not be used may fit this version
		for k, e := range known {
			if (e.Seen == nil && !e.Gone && local[k] == nil || lostTerminal(e, local[k])) && !slices.ContainsFunc(todo, func(r cloud.Record) bool { return r.Key == k }) {
				todo = append(todo, e.Record)
			}
		}
	}
	// Where terminal settings may be told about. What is here counts from when it
	// was changed. At the same time, the record that was known goes first, and
	// when this computer begins, what the others say too, as in Merge.
	records := slices.Clone(others)
	for k, v := range local {
		e := was[k]
		if e.Value != nil {
			records = append(records, e.Record)
		}
		r := cloud.Record{Key: k, Value: v, At: e.At}
		if !bytes.Equal(e.Seen, v) {
			if r.At = e.At + 1; !begins {
				r.At, r.By = max(now, r.At), me
			}
		}
		records = append(records, r)
	}
	if w, err = s.c.writeData(ctx, tx, todo, lastTerminal(records)); err != nil {
		return nil, w, nil, err
	}
	// What comes from a version with terminal settings is sent on as such, also
	// when there are none in it: they may have been cleared.
	for _, key := range w.knowing {
		if e, ok := known[key]; ok {
			e.Seen = pack(sentFolder{TerminalSettingsVersion: terminalSettingsSyncVersion})
			known[key] = e
		}
	}
	if local, err = localData(ctx, tx, known, me); err != nil {
		return nil, w, nil, err
	}
	// A client that predates terminal settings may have replaced a session or
	// folder without those fields. Publish what was preserved here as a new
	// record, so every other computer receives the same values,
	// also when they were cleared.
	for _, key := range w.preserved {
		e, ok := known[key]
		if !ok || local[key] == nil {
			continue
		}
		// Hardly newer: a real change may still be on its way.
		e.Record = cloud.Record{Key: key, Value: samePlace(key, local[key], e.Value), At: e.At + 1, By: me}
		known[key] = e
	}
	for k, e := range known {
		e.Seen = local[k]
		known[k] = e
		if o, ok := was[k]; ok && o.At == e.At && o.By == e.By && bytes.Equal(o.Seen, e.Seen) {
			continue
		}
		if err := saveKnown(ctx, tx, e); err != nil {
			return nil, w, nil, err
		}
	}
	if s.conf.Join || s.conf.Again { // together with what is known, which has the new name in it
		conf := s.conf
		conf.Join, conf.Again, conf.Undelete, conf.Was = false, false, false, ""
		if err := writeSetting(ctx, tx, syncKey, string(pack(conf))); err != nil {
			return nil, w, nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, w, nil, err
	}
	s.lost = s.lost || j.lost
	if len(w.changed) > 0 {
		s.c.arrived(ctx, w)
	}
	return sorted(known), w, missing(local, me), nil
}

// samePlace keeps the folder that a session or folder came with, when that folder
// cannot be used here. The others may have it.
func samePlace(key string, mine, came json.RawMessage) json.RawMessage {
	if strings.HasPrefix(key, "folder/") {
		var x, y sentFolder
		if json.Unmarshal(mine, &x) != nil || json.Unmarshal(came, &y) != nil || x.ParentID == y.ParentID {
			return mine
		}
		x.ParentID = y.ParentID
		return pack(x)
	}
	var x, y sentSession
	if json.Unmarshal(mine, &x) != nil || json.Unmarshal(came, &y) != nil || x.FolderID == y.FolderID {
		return mine
	}
	x.FolderID = y.FolderID
	return pack(x)
}

// arrived tells the rest of the program about it.
func (c *Core) arrived(ctx context.Context, w written) {
	for _, what := range w.changed {
		switch what {
		case "sessions":
			if err := c.Sessions.Reindex(ctx); err != nil {
				slog.Error("search", "error", err)
			}
		case "credentials":
			c.Profiles.Forget(ctx, w.forget...)
		case "preferences":
			if p, err := NewSystemService(c).Preferences(ctx); err == nil {
				c.use(&p)
			}
		}
		changed(what)
	}
}

func loadKnown(ctx context.Context, tx *sql.Tx) (map[string]cloud.Entry, error) {
	rows, err := tx.QueryContext(ctx, "SELECT key, at, device, gone, value, seen FROM sync_records")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]cloud.Entry{}
	for rows.Next() {
		var e cloud.Entry
		var value, seen sql.NullString
		if err := rows.Scan(&e.Key, &e.At, &e.By, &e.Gone, &value, &seen); err != nil {
			return nil, err
		}
		if value.Valid {
			e.Value = json.RawMessage(value.String)
		}
		if seen.Valid {
			e.Seen = json.RawMessage(seen.String)
		}
		out[e.Key] = e
	}
	return out, rows.Err()
}

func saveKnown(ctx context.Context, tx *sql.Tx, e cloud.Entry) error {
	text := func(b json.RawMessage) any {
		if b == nil {
			return nil
		}
		return string(b)
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO sync_records(key,at,device,gone,value,seen) VALUES(?,?,?,?,?,?)
		ON CONFLICT(key) DO UPDATE SET at=excluded.at,device=excluded.device,gone=excluded.gone,value=excluded.value,seen=excluded.seen`,
		e.Key, e.At, e.By, e.Gone, text(e.Value), text(e.Seen))
	return err
}

// ---- what the window can do ----

// SyncService turns the synchronisation on and off.
type SyncService struct{ c *Core }

func NewSyncService(c *Core) *SyncService { return &SyncService{c} }

func (s *SyncService) State() SyncState {
	s.c.Sync.mu.Lock()
	defer s.c.Sync.mu.Unlock()
	x := s.c.Sync.state
	s.c.Sync.tell(&x)
	if !s.c.Sync.one.TryLock() {
		x.Busy = true
	} else {
		s.c.Sync.one.Unlock()
	}
	return x
}

// Places are the cloud programs on this computer.
func (s *SyncService) Places() []cloud.Place { return cloud.Places() }

// Pick asks for a folder. It returns "" when the user cancels.
func (s *SyncService) Pick(ctx context.Context) (string, error) {
	return dialogFor(ctx, application.Get().Dialog.OpenFile().CanChooseDirectories(true).CanChooseFiles(false).CanCreateDirectories(true)).PromptForSingleSelection()
}

// Look tells whether another computer has started a synchronisation in a folder.
func (s *SyncService) Look(ctx context.Context, dir string) (bool, error) {
	_, err := cloud.Find(ctx, dir)
	if errors.Is(err, cloud.ErrNone) {
		return false, nil
	}
	return err == nil, err
}

// SetAside makes room for a new synchronisation where the password of the old
// one is lost. The user has agreed to it. The old files are kept beside it.
func (s *SyncService) SetAside(ctx context.Context, dir string) (string, error) {
	if s.c.Locked() {
		return "", errLocked
	}
	if !filepath.IsAbs(dir) {
		return "", errors.New("choose a folder")
	}
	s.c.Sync.one.Lock()
	defer s.c.Sync.one.Unlock()
	if s.c.Sync.conf.ID != "" {
		return "", errors.New("the synchronisation is on already")
	}
	to, err := cloud.SetAside(ctx, dir)
	if err == nil {
		_ = s.c.DB.Audit(ctx, "sync.aside", to)
	}
	return to, err
}

// Start turns it on. join says what the user has seen: that there is one to
// take part in, or that there is none. A copy of the database is made first.
func (s *SyncService) Start(ctx context.Context, dir, password string, join bool) error {
	if s.c.Locked() {
		return errors.New("GeekTerm is locked")
	}
	if !filepath.IsAbs(dir) {
		return errors.New("choose a folder")
	}
	if waiting(s.c.Dir) != nil {
		return errWaiting
	}
	s.c.Sync.one.Lock()
	defer s.c.Sync.one.Unlock()
	if s.c.Sync.conf.ID != "" {
		return errors.New("the synchronisation is on already")
	}
	var f *cloud.Folder
	var err error
	if join {
		f, err = cloud.Join(ctx, dir, password)
	} else {
		line, back := "", false
		if line, back, err = s.c.Sync.line(ctx); err == nil {
			f, err = cloud.GoOn(ctx, dir, password, line, back)
		}
	}
	if err != nil {
		return err
	}
	undo := func() {
		if !join {
			_ = f.Remove(context.WithoutCancel(ctx))
		}
	}
	conf := syncConfig{Dir: f.Dir, ID: f.ID, Line: f.Line, Back: f.Back, Device: uuid.NewString(), Join: join}
	if err := s.c.Sync.begin(ctx, f, conf, undo); err != nil {
		return err
	}
	// It is on, also when this does not work yet; the window shows why.
	if s.c.Sync.passLocked(context.WithoutCancel(ctx), true) == nil {
		_ = s.c.DB.SetSetting(ctx, syncBefore, "")
	}
	s.c.Sync.emit()
	return nil
}

// line is the first synchronisation that this computer took part in before, when
// it starts a new one. "" is for none. back tells that nothing is known of it any
// more, as the data here is from a backup.
func (s *syncer) line(ctx context.Context) (line string, back bool, err error) {
	var was syncConfig
	text, err := s.c.DB.Setting(ctx, syncBefore)
	if err != nil || json.Unmarshal([]byte(text), &was) != nil {
		return "", false, err
	}
	if line = cmp.Or(was.Line, was.ID); line != "" {
		err = s.c.DB.QueryRowContext(ctx, "SELECT NOT EXISTS (SELECT 1 FROM sync_records)").Scan(&back)
	}
	return line, back, err
}

// begin takes part in f from now on. Nothing is read or written there yet. undo
// is called when it does not work. s.one is locked.
func (s *syncer) begin(ctx context.Context, f *cloud.Folder, conf syncConfig, undo func()) error {
	if err := s.c.DB.Copy(ctx); err != nil {
		undo()
		return fmt.Errorf("a copy of the data could not be made: %w", err)
	}
	ref, err := vault.ToChain(credentials.Keychain{}, f.Key)
	if err != nil {
		undo()
		return err
	}
	conf.Key = ref
	was := syncConfig{}
	text, err := s.c.DB.Setting(ctx, syncBefore)
	if err == nil && (json.Unmarshal([]byte(text), &was) != nil || cmp.Or(was.Line, was.ID) != f.First()) {
		// Otherwise it goes on where it was turned off: what was changed and
		// deleted here since is then seen as that, and not undone. The name is a
		// new one all the same, as the data may be a copy from a computer that
		// still takes part.
		was, err = syncConfig{}, clearKnown(ctx, s.c)
	}
	if err == nil && was.Device != "" {
		conf.Former, conf.Again = was.Former, !conf.Join
		conf.Undelete = conf.Join && f.Back && (was.ID != f.ID || was.Undelete)
		if !slices.ContainsFunc(conf.Former, func(x syncFormer) bool { return x.Device == was.Device }) {
			conf.Former = append(conf.Former, syncFormer{was.Device, was.Off})
		}
		err = s.c.DB.QueryRowContext(ctx, "SELECT COALESCE((SELECT ? FROM sync_records LIMIT 1), '')", was.Device).Scan(&conf.Was)
	}
	if err == nil {
		err = s.c.DB.SetSetting(ctx, syncKey, string(pack(conf)))
	}
	if err != nil {
		undo()
		_ = credentials.Keychain{}.Delete(ref)
		return err
	}
	s.conf, s.folder, s.fresh, s.lost = conf, f, true, false
	s.had, s.renew = false, false
	if !conf.Direct {
		_ = os.RemoveAll(s.place()) // from before
	}
	s.show(func(x *SyncState) {
		*x = SyncState{SyncDirect: SyncDirect{Direct: conf.Direct}, On: true, Dir: f.Dir, Kind: cloud.In(f.Dir), Skipped: []string{}, Others: []SyncOther{}, Missing: []SyncMissing{}}
	})
	_ = s.c.DB.Audit(ctx, "sync.on", f.Dir)
	return nil
}

// Now does not wait for the next time.
func (s *SyncService) Now(ctx context.Context) error {
	err := s.c.Sync.pass(ctx, true)
	s.c.Sync.talk(ctx, true)
	return err
}

// Remake makes the damaged file of this computer again without waiting. The
// user has seen that it is not on its way.
func (s *SyncService) Remake(ctx context.Context) error {
	if s.c.Locked() {
		return errors.New("GeekTerm is locked")
	}
	s.c.Sync.one.Lock()
	defer s.c.Sync.one.Unlock()
	if s.c.Sync.conf.ID == "" {
		return errors.New("the synchronisation is off")
	}
	s.c.Sync.remake = true
	defer func() { s.c.Sync.remake = false }()
	return s.c.Sync.passLocked(ctx, true)
}

// Password changes the password that other computers are asked for. Those that
// take part already have the key, and are not asked.
func (s *SyncService) Password(ctx context.Context, password string) error {
	if s.c.Locked() {
		return errors.New("GeekTerm is locked")
	}
	s.c.Sync.one.Lock()
	defer s.c.Sync.one.Unlock()
	if s.c.Sync.conf.ID == "" {
		return errors.New("the synchronisation is off")
	}
	if s.c.Sync.conf.Direct {
		return errors.New("there is no password when the computers are connected directly")
	}
	if err := s.c.Sync.open(ctx); err != nil {
		return err
	}
	if err := s.c.Sync.folder.Password(ctx, password); err != nil {
		return err
	}
	_ = s.c.DB.Audit(ctx, "sync.password", "")
	return nil
}

// Stop turns it off here. Everything stays on this computer. all also removes
// the files from the folder, and so ends it for the other computers.
func (s *SyncService) Stop(ctx context.Context, all bool) error {
	if s.c.Locked() {
		return errors.New("GeekTerm is locked")
	}
	if waiting(s.c.Dir) != nil {
		return errWaiting
	}
	// What is under way with others may wait for the lock, so it ends after that.
	var after func()
	defer func() {
		if after != nil {
			after()
		}
	}()
	s.c.Sync.one.Lock()
	defer s.c.Sync.one.Unlock()
	if s.c.Sync.conf.ID == "" {
		return nil
	}
	if all = all && !s.c.Sync.conf.Direct; s.c.Sync.conf.Direct {
		after = s.c.Sync.shut
	}
	f := s.c.Sync.folder
	if f == nil {
		f = &cloud.Folder{Dir: s.c.Sync.conf.Dir, ID: s.c.Sync.conf.ID, Line: s.c.Sync.conf.Line}
	}
	if all {
		if err := f.Remove(ctx); err != nil {
			return err
		}
	} else {
		// The others may not have fetched what was changed here last, so it stays
		// in the folder. That may be gone, which is no reason to go on.
		if err := s.c.Sync.leave(ctx, f); err != nil {
			slog.Error("synchronisation", "error", err)
		} else if n := s.c.Sync.node(); s.c.Sync.conf.Direct && n != nil {
			last, stop := context.WithTimeout(ctx, 5*time.Second)
			n.Round(last, true) // tells those that are on
			stop()
		}
	}
	// What is known stays for when it is turned on again: see Start.
	before := string(pack(syncConfig{ID: s.c.Sync.conf.ID, Line: s.c.Sync.conf.Line, Undelete: s.c.Sync.conf.Undelete, Device: cmp.Or(s.c.Sync.conf.Was, s.c.Sync.conf.Device),
		Former: s.c.Sync.conf.Former, Off: time.Now().UnixMilli()}))
	if all {
		before = ""
	}
	if err := s.c.DB.SetSetting(ctx, syncBefore, before); err != nil {
		return err
	}
	if err := s.c.DB.SetSetting(ctx, syncKey, ""); err != nil {
		return err
	}
	if all { // of no use any more, and Start would do it too
		if err := clearKnown(ctx, s.c); err != nil {
			slog.Error("synchronisation", "error", err)
		}
	}
	_ = credentials.Keychain{}.Delete(s.c.Sync.conf.Key)
	if s.c.Sync.conf.Identity != "" {
		_ = credentials.Keychain{}.Delete(s.c.Sync.conf.Identity)
	}
	_ = s.c.DB.Audit(ctx, "sync.off", s.c.Sync.conf.Dir)
	s.c.Sync.conf, s.c.Sync.folder = syncConfig{}, nil
	s.c.Sync.show(func(x *SyncState) {
		*x = SyncState{Skipped: []string{}, Others: []SyncOther{}, Missing: []SyncMissing{}}
	})
	s.c.Sync.emit()
	return nil
}

// leave writes the file of this computer for the last time.
func (s *syncer) leave(ctx context.Context, f *cloud.Folder) error {
	if f.Key == nil {
		return errors.New("the key is gone")
	}
	_ = s.passLocked(ctx, true)
	if s.conf.Join {
		return nil // it has not begun, and its former file says what it had
	}
	tx, err := s.c.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	known, err := loadKnown(ctx, tx)
	if err != nil {
		return err
	}
	if len(known) == 0 {
		return nil // it never got as far as taking part
	}
	if _, unread := f.Unread(s.conf.Device); !s.had && (unread || !f.Looked()) {
		return cloud.ErrFetch // it may be newer than what is here, and on its way
	}
	if _, broken := f.Damaged(s.conf.Device); broken {
		if err := s.setAside(ctx, s.conf.Device); err != nil {
			return err
		}
	}
	tx.Rollback() // the others may want to note something before this is written
	return s.write(ctx, f, sorted(known), nil, true)
}

func sorted(known map[string]cloud.Entry) []cloud.Record {
	all := []cloud.Record{}
	for _, e := range known {
		all = append(all, e.Record)
	}
	slices.SortFunc(all, func(a, b cloud.Record) int { return strings.Compare(a.Key, b.Key) })
	return all
}

// write makes the file of this computer. It is newer than was, which says that
// this one left. A copy of such a file from a clock that is ahead would otherwise
// stay the newest, and the file would be written again at every look. Otherwise
// it has the time of now, so that a clock that was wrong is soon forgotten.
func (s *syncer) write(ctx context.Context, f *cloud.Folder, all []cloud.Record, was *cloud.File, left bool) error {
	name, _ := os.Hostname()
	at := time.Now().UnixMilli()
	if was != nil {
		at = max(at, was.At+1)
	}
	x := &cloud.File{Device: s.conf.Device, Name: name, App: Version, At: at, Left: left, Records: all}
	if n := s.node(); s.conf.Direct && n != nil {
		x.Name = direct.Hostname()
		x.Peer, x.Vouched, x.Removed = said(n)
		s.near.wrote.Store(true)
	}
	return f.Write(ctx, x)
}

func clearKnown(ctx context.Context, c *Core) error {
	_, err := c.DB.ExecContext(ctx, "DELETE FROM sync_records")
	return err
}
