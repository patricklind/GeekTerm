package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/geekterm/geekterm/internal/cloud"
	"github.com/geekterm/geekterm/internal/credentials"
	"github.com/geekterm/geekterm/internal/database"
	"github.com/geekterm/geekterm/internal/vault"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func keeper(dir string) vault.Keeper { return vault.Keeper{Dir: dir, Chain: credentials.Keychain{}} }

// backup writes a copy of the database. One that is encrypted cannot be opened
// without its key, which is put beside it. Nothing is replaced when the key
// cannot be written there.
func (c *Core) backup(ctx context.Context, path string) error {
	copyDB := func(tmp string) error { return c.DB.Backup(ctx, tmp) }
	if !c.DB.Encrypted() {
		return c.replace(path, copyDB)
	}
	ext := filepath.Ext(path)
	if strings.EqualFold(ext, ".key") {
		return errors.New("the name of the backup cannot end with .key, as the file with its key does")
	}
	key := strings.TrimSuffix(path, ext) + ".key"
	if err := keeper(c.Dir).CanCopyTo(key); err != nil {
		return err
	}
	made := false
	err := c.replace(path, func(tmp string) error {
		err := copyDB(tmp)
		if err == nil {
			made, err = keeper(c.Dir).CopyTo(key)
		}
		return err
	})
	if err != nil && made {
		os.Remove(key) // there is no backup that it opens
	}
	return err
}

func pickPlace(ctx context.Context) (*PlaceChoice, error) {
	p, err := dialogFor(ctx, application.Get().Dialog.OpenFile().CanChooseDirectories(true).CanChooseFiles(false).CanCreateDirectories(true)).PromptForSingleSelection()
	if err != nil || p == "" {
		return nil, err
	}
	x := choice(p)
	return &x, nil
}

// DataState tells where the data is and how it is protected.
type DataState struct {
	Dir       string `json:"dir"`
	Standard  string `json:"standard"`
	Fixed     bool   `json:"fixed"` // the environment decides, so it cannot be moved
	Cloud     string `json:"cloud"` // the cloud program that carries it, which is not good
	Encrypted bool   `json:"encrypted"`
	Next      string `json:"next"` // it is moved when GeekTerm starts
	Old       string `json:"old"`  // the data is still there too
	Failed    string `json:"failed"`

	Ready    int64      `json:"ready"`    // a backup from then is put back at the next start
	Kept     []KeptData `json:"kept"`     // what was there before that was done
	Restored *Restored  `json:"restored"` // what the user has not been told yet
}

// DataService is about the data as a whole.
type DataService struct {
	c     *Core
	place Home
	mu    sync.Mutex

	backup picked
}

func NewDataService(c *Core, p Home) *DataService { return &DataService{c: c, place: p} }

func (s *DataService) State() (DataState, error) {
	x := DataState{Dir: s.c.Dir, Standard: s.place.Dir, Fixed: s.place.Fixed, Cloud: cloud.In(s.c.Dir), Encrypted: s.c.DB.Encrypted(), Kept: keptIn(s.c.Dir), Restored: readRestored(s.c.Dir)}
	if p := waiting(s.c.Dir); p != nil {
		x.Ready = p.At
	}
	if s.place.Fixed {
		return x, nil
	}
	l, err := readLocation(s.place.Dir)
	x.Next, x.Failed = l.Next, l.Failed
	if l.Old != "" && hasData(l.Old) {
		x.Old = l.Old
	}
	return x, err
}

// begin is for what changes the data as a whole.
func (s *DataService) begin() (func(), error) {
	if s.c.Locked() {
		return nil, errLocked
	}
	s.mu.Lock()
	return s.mu.Unlock, nil
}

// errWaiting is for changes that the backup would undo at the next start.
var errWaiting = errors.New("a backup is ready to be put back, and would undo this. Quit GeekTerm and open it again first, or choose not to put the backup back")

// Encrypt encrypts the database. The key goes to the keychain, and is also kept
// locked with the password, for the day the keychain is gone.
func (s *DataService) Encrypt(ctx context.Context, password string) error {
	end, err := s.begin()
	if err != nil {
		return err
	}
	defer end()
	if waiting(s.c.Dir) != nil {
		return errWaiting
	}
	if s.c.DB.Encrypted() {
		return errors.New("the data is encrypted already")
	}
	ctx = context.WithoutCancel(ctx) // closing the window is no reason to stop halfway
	key, undo, err := keeper(s.c.Dir).Make(password)
	if err != nil {
		return err
	}
	defer clear(key)
	if err := s.c.DB.Convert(ctx, key); err != nil {
		// Without the key the data would be lost, so the file itself is asked.
		if on, err2 := database.IsEncrypted(s.c.DB.Path); err2 == nil && !on {
			undo()
		}
		return err
	}
	_ = s.c.DB.Audit(ctx, "data.encrypted", "")
	changed("data")
	err = s.c.DB.RemoveCopies() // they are not encrypted
	for _, k := range keptIn(s.c.Dir) {
		if on, err2 := database.IsEncrypted(filepath.Join(k.Dir, dbName)); err2 == nil && !on {
			err = errors.Join(err, deleteKept(k.Dir))
		}
	}
	return err
}

// Decrypt takes the encryption away again.
func (s *DataService) Decrypt(ctx context.Context, password string) error {
	end, err := s.begin()
	if err != nil {
		return err
	}
	defer end()
	if waiting(s.c.Dir) != nil {
		return errWaiting
	}
	if !s.c.DB.Encrypted() {
		return nil
	}
	if err := keeper(s.c.Dir).Check(password); err != nil {
		return err
	}
	ctx = context.WithoutCancel(ctx)
	if err := s.c.DB.Convert(ctx, nil); err != nil {
		return err
	}
	_ = s.c.DB.RemoveCopies() // nobody could open them without the key
	_ = keeper(s.c.Dir).Forget()
	_ = s.c.DB.Audit(ctx, "data.decrypted", "")
	changed("data")
	return nil
}

// Password changes the password. The data is not encrypted again.
func (s *DataService) Password(ctx context.Context, now, next string) error {
	end, err := s.begin()
	if err != nil {
		return err
	}
	defer end()
	if waiting(s.c.Dir) != nil {
		return errWaiting
	}
	if !s.c.DB.Encrypted() {
		return errors.New("the data is not encrypted")
	}
	if err := keeper(s.c.Dir).Password(now, next); err != nil {
		return err
	}
	_ = s.c.DB.Audit(ctx, "data.password", "")
	return nil
}

func (s *DataService) Pick(ctx context.Context) (*PlaceChoice, error) { return pickPlace(ctx) }

// Move moves the data when GeekTerm starts the next time. "" is the standard
// folder, and the folder it is in changes nothing.
func (s *DataService) Move(ctx context.Context, dir string) error {
	end, err := s.begin()
	if err != nil {
		return err
	}
	defer end()
	if s.place.Fixed {
		return errors.New("the environment variable GEEKTERM_DATA_DIR decides where the data is")
	}
	if dir == "" {
		dir = s.place.Dir
	}
	l, err := readLocation(s.place.Dir)
	if err != nil {
		return err
	}
	l.Next, l.Failed = "", ""
	if dir != s.c.Dir {
		if x := choice(dir); x.Error != "" && dir != s.place.Dir {
			return errors.New(x.Error)
		}
		if hasData(dir) {
			return errors.New("there is GeekTerm data in the folder already")
		}
		if inside(s.c.Dir, dir) || inside(dir, s.c.Dir) {
			return errors.New("one of the folders is in the other")
		}
		l.Next = dir
	}
	if err := l.save(s.place.Dir); err != nil {
		return err
	}
	changed("data")
	return nil
}

// DeleteOld removes the data from where it was before it was moved.
func (s *DataService) DeleteOld(ctx context.Context) error {
	end, err := s.begin()
	if err != nil {
		return err
	}
	defer end()
	l, err := readLocation(s.place.Dir)
	if err != nil || l.Old == "" {
		return err
	}
	if l.Old == s.c.Dir || inside(l.Old, s.c.Dir) || inside(s.c.Dir, l.Old) {
		return errors.New("one of the folders is in the other")
	}
	copies, _ := filepath.Glob(filepath.Join(l.Old, dbName+".pre-v*.bak"))
	for _, p := range copies {
		err = errors.Join(err, os.Remove(p))
	}
	logs := s.c.Engine.LogDir()
	for _, n := range ownIn(l.Old) {
		p := filepath.Join(l.Old, n)
		if contains(p, logs) {
			continue // the user has chosen it for the logs, which are still written there
		}
		err = errors.Join(err, os.RemoveAll(p))
	}
	err = errors.Join(err, os.RemoveAll(filepath.Join(l.Old, dbName+"-shm")))
	if err != nil {
		return err
	}
	if l.Old != s.place.Dir {
		_ = os.Remove(l.Old) // only when it is empty
	}
	l.Old = ""
	_ = s.c.DB.Audit(ctx, "data.old-deleted", "")
	changed("data")
	return l.save(s.place.Dir)
}

// contains reports whether dir is path or a folder above it, also when one of them
// is written in another way, as through a link.
func contains(dir, path string) bool {
	if inside(dir, path) {
		return true
	}
	a, err := os.Stat(dir)
	if err != nil {
		return false
	}
	for {
		if b, err := os.Stat(path); err == nil && os.SameFile(a, b) {
			return true
		}
		up := filepath.Dir(path)
		if up == path {
			return false
		}
		path = up
	}
}

const welcomeKey = "welcome"

// Welcome tells whether this is a new user, who has not seen the welcome.
func (s *DataService) Welcome(ctx context.Context) (bool, error) {
	var n int
	err := s.c.DB.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM sessions)+(SELECT COUNT(*) FROM folders)+(SELECT COUNT(*) FROM credential_profiles)
		+(SELECT COUNT(*) FROM app_settings WHERE key IN ('preferences','workspace','sync',?) AND value<>'')`, welcomeKey).Scan(&n)
	return n == 0, err
}

func (s *DataService) WelcomeSeen(ctx context.Context) error {
	return s.c.DB.SetSetting(ctx, welcomeKey, "1")
}
