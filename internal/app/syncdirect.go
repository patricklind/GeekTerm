package app

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/geekterm/geekterm/internal/cloud"
	"github.com/geekterm/geekterm/internal/credentials"
	"github.com/geekterm/geekterm/internal/direct"
	"github.com/geekterm/geekterm/internal/vault"
	"github.com/google/uuid"
)

// Without a cloud program the folder of the synchronisation is on this computer
// only, and the computers send each other the files in it. All the rest is the
// same: what is sent, and how it is put together.

const (
	syncFolder = "synchronised"   // in the folder with the data
	syncBook   = "sync-computers" // the setting with what is remembered about the others
)

var (
	errSyncOut   = errors.New("this computer was removed from the synchronisation on another computer. Turn it off here, and connect again if that was a mistake")
	errSyncOff   = errors.New("the synchronisation is off")
	errSyncCloud = errors.New("the synchronisation goes through a cloud folder. Turn it off first to connect the computers directly")
)

// nearby is the part of syncer that talks to other computers.
type nearby struct {
	port    atomic.Int32 // the usual one is 0; another in tests
	talks   sync.Mutex
	wrote   atomic.Bool  // there is something new to send
	meeting atomic.Int32 // while two computers meet, nothing is put together
	busy    atomic.Int32 // while a code is made or typed, the port stays open

	mu   sync.Mutex
	node *direct.Node
	seed []byte // of a node that has not met anybody yet
	code *SyncOffer
	kept []cloud.Entry // what was known before two computers began to meet
	end  func()        // lets go of the lock of the window
	met  string
	bad  string
	last string // what was shown the last time
}

// SyncOffer is a code that is shown for another computer.
type SyncOffer struct {
	Code  string `json:"code"`
	Until int64  `json:"until"` // in milliseconds
}

// SyncComputer is another computer that is talked to directly.
type SyncComputer struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	At      int64  `json:"at"`      // when it last changed something, in milliseconds
	Seen    int64  `json:"seen"`    // when it was last talked to since the start; 0 is not
	Away    bool   `json:"away"`    // it does not answer
	Refused bool   `json:"refused"` // it does not know this one
	Address string `json:"address"` // what the user has typed
	Via     string `json:"via"`     // where it was last reached
}

// SyncDirect is the part of the state that has to do with this.
type SyncDirect struct {
	Direct    bool           `json:"direct"`
	Name      string         `json:"name"`      // of this computer
	Addresses []string       `json:"addresses"` // where others can reach it
	Port      int            `json:"port"`      // that they reach it at; 0 is closed
	Computers []SyncComputer `json:"computers"`
	Offer     *SyncOffer     `json:"offer"`
	Met       string         `json:"met"`      // the computer that came by the last code
	MetError  string         `json:"metError"` // or why none did
}

func (s *syncer) place() string { return filepath.Join(s.c.Dir, syncFolder) }

func (s *syncer) node() *direct.Node {
	s.near.mu.Lock()
	defer s.near.mu.Unlock()
	return s.near.node
}

// makeNode makes this computer one that others can know. It is not open yet.
func (s *syncer) makeNode(seed []byte, book direct.Book) (*direct.Node, error) {
	n, err := direct.New(seed, book)
	if err != nil {
		return nil, err
	}
	n.Save = func(b direct.Book) error {
		return s.c.DB.SetSetting(context.Background(), syncBook, string(pack(b)))
	}
	n.News = func() {
		select {
		case s.wake <- struct{}{}:
		default:
		}
	}
	return n, nil
}

func (s *syncer) listen(n *direct.Node) error {
	if p := s.near.port.Load(); p != 0 {
		return n.Listen(int(p))
	}
	return n.Listen(direct.Port)
}

// openDirect goes on where the last run of the program ended.
func (s *syncer) openDirect(ctx context.Context) error {
	lost := errors.New("the key for the synchronisation is not in the keychain of this computer; turn it off and connect the computers again")
	key, err := vault.FromChain(ctx, credentials.Keychain{}, s.conf.Key)
	if err != nil {
		return lost
	}
	seed, err := vault.FromChain(ctx, credentials.Keychain{}, s.conf.Identity)
	if err != nil {
		return lost
	}
	var book direct.Book
	v, err := s.c.DB.Setting(ctx, syncBook)
	if err == nil && v != "" {
		err = json.Unmarshal([]byte(v), &book)
	}
	if err != nil {
		return err
	}
	n, err := s.makeNode(seed, book)
	if err != nil {
		return err
	}
	if n.Device != s.conf.Device {
		return lost
	}
	f := n.Folder(s.place(), s.conf.ID, key)
	f.Line, f.Back = s.conf.Line, s.conf.Back
	n.Use(f)
	if err := s.listen(n); err != nil {
		// It can still call the others.
		slog.Warn("synchronisation: other computers cannot reach this one", "error", err)
	}
	s.near.mu.Lock()
	s.near.node = n
	s.near.mu.Unlock()
	s.folder, s.fresh = f, true
	s.had, s.renew = false, false
	return nil
}

// said is what the file of this computer says about it and the others.
func said(n *direct.Node) (*cloud.Peer, []string, []string) {
	b := n.Book()
	slices.Sort(b.Paired)
	return n.Me(), b.Paired[:min(len(b.Paired), cloud.MaxNamed)], b.Gone()
}

// otherwise tells whether the file of this computer among files says something
// else than it should now.
func (s *syncer) otherwise(n *direct.Node, files []*cloud.File) bool {
	peer, vouched, removed := said(n)
	return slices.ContainsFunc(files, func(f *cloud.File) bool {
		return f.Device == s.conf.Device && (!f.Peer.SamePlace(peer) || !slices.Equal(f.Vouched, vouched) || !slices.Equal(f.Removed, removed))
	})
}

// allowed are the files of those that may take part. Others are not looked at:
// whoever was removed does not change anything here any more.
func (s *syncer) allowed(n *direct.Node, files []*cloud.File) []*cloud.File {
	others := n.Others()
	return slices.DeleteFunc(files, func(f *cloud.File) bool {
		if f.Device == s.conf.Device || others[f.Device] != nil {
			return false
		}
		s.folder.Drop(f.Device)
		return true
	})
}

type words struct {
	device string
	file   []byte
}

// before is what it was when it was turned off, or nil.
func (s *syncer) before(ctx context.Context) *syncConfig {
	var was syncConfig
	text, err := s.c.DB.Setting(ctx, syncBefore)
	if err != nil || json.Unmarshal([]byte(text), &was) != nil || !cloud.Proper(was.Device) {
		return nil
	}
	return &was
}

// lastWords is the file that this computer wrote when it was turned off. It says
// that its former name has left. Those that were away then get it now.
func (s *syncer) lastWords(ctx context.Context, id string) *words {
	was := s.before(ctx)
	if was == nil || was.ID != id {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(s.place(), cloud.FileName(was.Device)))
	if err != nil || len(b) > cloud.MaxBlob {
		return nil
	}
	return &words{was.Device, b}
}

// dropFormer tells the others that a former name of this computer is not used.
func (s *syncer) dropFormer(device string) error {
	n := s.node()
	if n == nil {
		return errSyncOff
	}
	if err := n.Remove(device, direct.Hostname()); err != nil {
		return err
	}
	s.folder.Drop(device)
	s.Changed()
	return nil
}

// talk sends and gets what is new, until there is nothing more.
func (s *syncer) talk(ctx context.Context, all bool) {
	s.near.talks.Lock()
	defer s.near.talks.Unlock()
	n := s.node()
	if n == nil || s.near.meeting.Load() > 0 {
		return
	}
	for range 3 {
		news := n.Round(ctx, s.near.wrote.Swap(false) || all)
		if !news || ctx.Err() != nil {
			break
		}
		_ = s.pass(ctx, false)
	}
	// The window is told when one comes or goes.
	now := ""
	for d, x := range n.Seen() {
		now += d + strconv.FormatBool(x.Away) + strconv.FormatBool(x.Refused) + strconv.FormatBool(x.At > 0)
	}
	s.near.mu.Lock()
	was := s.near.last
	s.near.last = now
	s.near.mu.Unlock()
	if len(was) != len(now) || was != now {
		s.emit()
	}
}

// endTalks closes the port. Two computers that are meeting are interrupted, and
// that is undone before this returns. s.one must not be locked.
func (s *syncer) endTalks() {
	s.near.mu.Lock()
	n, end := s.near.node, s.near.end
	s.near.end, s.near.code = nil, nil
	s.near.mu.Unlock()
	if end != nil {
		end()
	}
	if n == nil {
		return
	}
	n.Close()
	s.near.mu.Lock()
	if s.near.node == n {
		s.near.node, s.near.seed = nil, nil
	}
	s.near.mu.Unlock()
}

// idle closes the port when it was only open for two computers to meet.
func (s *syncer) idle() {
	s.one.Lock()
	s.near.mu.Lock()
	var n *direct.Node
	if s.conf.ID == "" && s.near.meeting.Load() == 0 && s.near.busy.Load() == 0 && s.near.code == nil {
		n = s.near.node
		s.near.node, s.near.seed = nil, nil
	}
	s.near.mu.Unlock()
	s.one.Unlock()
	if n != nil {
		n.Close()
		s.emit()
	}
}

// expire ends a code, if it is still the one that is shown.
func (s *syncer) expire(o *SyncOffer) {
	s.near.mu.Lock()
	n, still := s.near.node, s.near.code == o
	if still {
		s.near.code = nil
	}
	s.near.mu.Unlock()
	if !still {
		return
	}
	if n != nil {
		n.Withdraw()
	}
	s.letGo()
	s.idle()
	s.emit()
}

// clear removes the files. The last one of this computer stays, without the key
// to it, for those that could not be reached; see lastWords.
func (s *syncer) clear() error {
	own := ""
	if was := s.before(context.Background()); was != nil {
		own = cloud.FileName(was.Device)
	}
	l, err := os.ReadDir(s.place())
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	for _, x := range l {
		if x.Name() != own {
			err = errors.Join(err, os.RemoveAll(filepath.Join(s.place(), x.Name())))
		}
	}
	return err
}

// shut is for when it is turned off: only the last file of it stays.
func (s *syncer) shut() {
	s.endTalks()
	if err := s.clear(); err != nil {
		slog.Error("synchronisation", "error", err)
	}
	if err := s.c.DB.SetSetting(context.Background(), syncBook, ""); err != nil {
		slog.Error("synchronisation", "error", err)
	}
}

// tell fills in what is known now. s.mu is locked, and nothing that waits for
// it may be called.
func (s *syncer) tell(x *SyncState) {
	s.near.mu.Lock()
	n, code := s.near.node, s.near.code
	x.Met, x.MetError = s.near.met, s.near.bad
	s.near.mu.Unlock()
	x.Computers, x.Addresses, x.Name = []SyncComputer{}, []string{}, direct.Hostname()
	if code != nil && code.Until > time.Now().UnixMilli() {
		x.Offer = code
	}
	if n == nil {
		return
	}
	x.Port = n.Port()
	for _, a := range direct.Addresses() {
		t := a.String()
		if p := x.Port; p != direct.Port {
			t = net.JoinHostPort(t, strconv.Itoa(p))
		}
		x.Addresses = append(x.Addresses, t)
	}
	if !x.Direct {
		return
	}
	seen, book := n.Seen(), n.Book()
	for d, f := range n.Others() {
		if !f.Left {
			x.Computers = append(x.Computers, SyncComputer{d, f.Name, f.At, seen[d].At, seen[d].Away, seen[d].Refused, book.Reach[d], seen[d].Addr})
		}
	}
	// A computer that is removed is not always told by the one that did it. But
	// when nobody knows it any more, that is what has happened.
	if x.Error == "" && len(x.Computers) > 0 && !slices.ContainsFunc(x.Computers, func(c SyncComputer) bool { return !c.Refused }) {
		x.Error = errSyncOut.Error()
	}
	slices.SortFunc(x.Computers, func(a, b SyncComputer) int { return strings.Compare(a.Name+a.ID, b.Name+b.ID) })
}

// ---- when two computers meet ----

// ready gives the node, and makes one when this computer does not take part in
// anything yet.
func (s *syncer) ready(ctx context.Context) (*direct.Node, error) {
	s.one.Lock()
	defer s.one.Unlock()
	if s.conf.ID != "" {
		if !s.conf.Direct {
			return nil, errSyncCloud
		}
		if err := s.open(ctx); err != nil {
			return nil, err
		}
		if n := s.node(); n.Book().Out == "" {
			return n, nil
		}
		return nil, errSyncOut
	}
	if n := s.node(); n != nil {
		return n, nil
	}
	seed := vault.NewKey()
	n, err := s.makeNode(seed, direct.Book{})
	if err != nil {
		return nil, err
	}
	s.near.mu.Lock()
	s.near.node, s.near.seed = n, seed
	s.near.mu.Unlock()
	return n, nil
}

// meeting is what happens when two computers have met through n.
func (s *syncer) meeting(n *direct.Node, shows bool) direct.Meeting {
	begun := false
	start := func(ctx context.Context, id, line string, back bool, key []byte, join bool) (*cloud.Folder, error) {
		s.one.Lock()
		defer s.one.Unlock()
		if s.conf.ID != "" || s.node() != n {
			return nil, errors.New("the synchronisation was turned on or off meanwhile; try again")
		}
		if s.c.Locked() {
			return nil, errLocked
		}
		if waiting(s.c.Dir) != nil {
			return nil, errWaiting
		}
		if err := s.listen(n); err != nil {
			slog.Warn("synchronisation: other computers cannot reach this one", "error", err)
		}
		last := s.lastWords(ctx, id)
		if err := os.RemoveAll(s.place()); err != nil { // from before
			return nil, err
		}
		if last != nil {
			if err := errors.Join(os.MkdirAll(s.place(), 0o700), vault.WriteFile(filepath.Join(s.place(), cloud.FileName(last.device)), last.file)); err != nil {
				return nil, err
			}
		}
		f := n.Folder(s.place(), id, key)
		f.Line, f.Back = line, back
		if last != nil && f.Heads()[last.device] == nil {
			f.Drop(last.device) // of another one, or damaged
		}
		s.near.mu.Lock()
		seed := s.near.seed
		s.near.mu.Unlock()
		own, err := vault.ToChain(credentials.Keychain{}, seed)
		if err != nil {
			return nil, err
		}
		kept, err := s.known(ctx)
		if err != nil {
			_ = credentials.Keychain{}.Delete(own)
			return nil, err
		}
		s.near.meeting.Add(1)
		begun, s.near.kept = true, kept
		conf := syncConfig{Dir: f.Dir, ID: id, Line: line, Back: back, Device: n.Device, Join: join, Direct: true, Identity: own}
		if err := s.begin(ctx, f, conf, func() { _ = credentials.Keychain{}.Delete(own) }); err != nil {
			return nil, err
		}
		n.Use(f)
		if join {
			// Without anything in it. The other computer knows this one by it.
			err = s.write(ctx, f, []cloud.Record{}, nil, false)
		} else {
			err = s.passLocked(ctx, true)
		}
		return f, err
	}
	return direct.Meeting{
		Group: func() *cloud.Folder {
			s.one.Lock()
			defer s.one.Unlock()
			if s.conf.ID == "" {
				return nil
			}
			return s.folder
		},
		Begin: func(ctx context.Context) (*cloud.Folder, error) {
			line, back, err := s.line(ctx)
			if err != nil {
				return nil, err
			}
			return start(ctx, strings.ReplaceAll(uuid.NewString(), "-", ""), line, back, vault.NewKey(), false)
		},
		Join: func(ctx context.Context, id, line string, back bool, key []byte) (*cloud.Folder, error) {
			return start(ctx, id, line, back, key, true)
		},
		Done: func(name string, _ bool, err error) {
			if err != nil && begun {
				s.undo(n)
			}
			if begun {
				s.near.meeting.Add(-1)
			}
			if shows {
				s.near.mu.Lock()
				s.near.met, s.near.bad, s.near.code = name, "", nil
				if err != nil {
					s.near.met, s.near.bad = "", err.Error()
				}
				s.near.mu.Unlock()
				s.letGo()
				go s.idle() // it waits for this conversation to end
			}
			if err == nil {
				s.one.Lock()
				s.near.kept = nil
				s.one.Unlock()
				_ = s.c.DB.Audit(context.Background(), "sync.met", name)
				ctx, stop := context.WithTimeout(context.Background(), time.Minute)
				defer stop()
				if s.pass(ctx, true) == nil {
					_ = s.c.DB.SetSetting(ctx, syncBefore, "")
				}
				s.Changed() // and the loop sends it
			}
			s.emit()
		},
	}
}

// undo is for when the two did not come as far as to know each other.
func (s *syncer) undo(n *direct.Node) {
	s.one.Lock()
	defer s.one.Unlock()
	if s.conf.ID == "" || s.node() != n {
		return
	}
	ctx := context.Background()
	if err := s.c.DB.SetSetting(ctx, syncKey, ""); err != nil {
		slog.Error("synchronisation", "error", err)
		return // it is on, and the window shows that no other computer is there
	}
	// What was known is for a synchronisation that may be turned on again.
	if err := s.keep(ctx, s.near.kept); err != nil {
		slog.Error("synchronisation", "error", err)
	}
	s.near.kept = nil
	_ = credentials.Keychain{}.Delete(s.conf.Key)
	_ = credentials.Keychain{}.Delete(s.conf.Identity)
	n.Use(nil)
	_ = n.Change(func(b *direct.Book) { *b = direct.Book{} })
	s.conf, s.folder = syncConfig{}, nil
	_ = s.clear()
	s.show(func(x *SyncState) {
		*x = SyncState{Skipped: []string{}, Others: []SyncOther{}, Missing: []SyncMissing{}}
	})
}

// known is what this computer knows of everything that is kept alike.
func (s *syncer) known(ctx context.Context) ([]cloud.Entry, error) {
	tx, err := s.c.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	all, err := loadKnown(ctx, tx)
	return slices.Collect(maps.Values(all)), err
}

// keep puts it back.
func (s *syncer) keep(ctx context.Context, all []cloud.Entry) error {
	tx, err := s.c.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "DELETE FROM sync_records"); err != nil {
		return err
	}
	for _, e := range all {
		if err := saveKnown(ctx, tx, e); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// letGo lets go of the lock of the window.
func (s *syncer) letGo() {
	s.near.mu.Lock()
	end := s.near.end
	s.near.end = nil
	s.near.mu.Unlock()
	if end != nil {
		end()
	}
}

// Offer shows a code that lets another computer in. The port is open from then
// on, until the code is withdrawn or the synchronisation is turned off.
func (s *SyncService) Offer(ctx context.Context) (*SyncOffer, error) {
	y := s.c.Sync
	if s.c.Locked() {
		return nil, errLocked
	}
	if waiting(s.c.Dir) != nil {
		return nil, errWaiting
	}
	y.near.busy.Add(1)
	defer func() {
		y.near.busy.Add(-1)
		y.idle()
	}()
	// An earlier code ends here, and not when this one is shown.
	y.near.mu.Lock()
	y.near.code = nil
	y.near.mu.Unlock()
	y.letGo()
	n, err := y.ready(ctx)
	if err != nil {
		return nil, err
	}
	if err := y.listen(n); err != nil {
		return nil, err
	}
	open, end, err := s.c.whileOpen(context.Background())
	if err != nil {
		return nil, err
	}
	code, until := n.Offer(open, y.meeting(n, true))
	o := &SyncOffer{code, until.UnixMilli()}
	y.near.mu.Lock()
	y.near.code, y.near.end, y.near.met, y.near.bad = o, end, "", ""
	y.near.mu.Unlock()
	context.AfterFunc(open, func() { y.expire(o) }) // such as when GeekTerm is locked
	time.AfterFunc(time.Until(until), func() { y.expire(o) })
	return o, nil
}

// Withdraw makes the code worthless, and closes the port if it was only for that.
func (s *SyncService) Withdraw() {
	y := s.c.Sync
	y.near.mu.Lock()
	o := y.near.code
	y.near.mu.Unlock()
	if o != nil {
		y.expire(o)
	}
}

// Find looks for computers on the local network that show a code.
func (s *SyncService) Find(ctx context.Context) ([]direct.Found, error) {
	if s.c.Locked() {
		return nil, errLocked
	}
	n := s.c.Sync.node()
	if n == nil { // only to ask; it opens nothing
		var err error
		if n, err = direct.New(vault.NewKey(), direct.Book{}); err != nil {
			return nil, err
		}
	}
	return n.Find(ctx), nil
}

// Connect types the code that another computer shows.
func (s *SyncService) Connect(ctx context.Context, address, code string) error {
	if s.c.Locked() {
		return errLocked
	}
	if waiting(s.c.Dir) != nil {
		return errWaiting
	}
	to, err := direct.Address(address)
	if err != nil {
		return err
	}
	s.c.Sync.near.busy.Add(1)
	defer func() {
		s.c.Sync.near.busy.Add(-1)
		s.c.Sync.idle()
	}()
	n, err := s.c.Sync.ready(ctx)
	if err != nil {
		return err
	}
	before := n.Others()
	ctx, stop := context.WithTimeout(ctx, 2*time.Minute)
	defer stop()
	if err := n.Pair(ctx, to, code, s.c.Sync.meeting(n, false)); err != nil {
		return err
	}
	// The address worked, so it is tried later too.
	for d := range n.Others() {
		if before[d] == nil && slices.Contains(n.Book().Paired, d) {
			return n.Change(func(b *direct.Book) { reach(b, d, to) })
		}
	}
	return nil
}

func reach(b *direct.Book, device, address string) {
	if b.Reach == nil {
		b.Reach = map[string]string{}
	}
	if b.Reach[device] = address; address == "" {
		delete(b.Reach, device)
	}
}

// Remove shuts a computer out, here and on those that hear of it.
func (s *SyncService) Remove(ctx context.Context, id string) error {
	if s.c.Locked() {
		return errLocked
	}
	n := s.c.Sync.node()
	if n == nil {
		return errSyncOff
	}
	name := ""
	if f := n.Others()[id]; f != nil {
		name = f.Name
	}
	if err := n.Remove(id, direct.Hostname()); err != nil {
		return err
	}
	_ = s.c.DB.Audit(ctx, "sync.removed", name)
	err := s.c.Sync.pass(ctx, true)
	go s.c.Sync.Changed() // the others are told at once
	return err
}

// Reach sets the address of a computer that is not found by itself. "" is none.
func (s *SyncService) Reach(ctx context.Context, id, address string) error {
	if s.c.Locked() {
		return errLocked
	}
	n := s.c.Sync.node()
	if n == nil || n.Others()[id] == nil {
		return errSyncOff
	}
	if strings.TrimSpace(address) != "" {
		var err error
		if address, err = direct.Address(address); err != nil {
			return err
		}
	} else {
		address = ""
	}
	if err := n.Change(func(b *direct.Book) { reach(b, id, address) }); err != nil {
		return err
	}
	s.c.Sync.talk(ctx, true)
	return nil
}
