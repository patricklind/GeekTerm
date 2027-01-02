package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/geekterm/geekterm/internal/cloud"
	"github.com/geekterm/geekterm/internal/database"
	"github.com/geekterm/geekterm/internal/nettools"
	"github.com/geekterm/geekterm/internal/vault"
)

const (
	dbName       = "geekterm.db"
	locationFile = "location.json"
)

// ownFiles are what GeekTerm keeps in its folder and takes along to another.
// What belongs to this computer only is not among them.
var ownFiles = []string{dbName, dbName + "-wal", dbName + "-journal", vault.FileName, restoredFile, "known_hosts", syncFolder, nettools.MakersFile, "logs", "output"}

// location says where the data is, when that is not the standard folder. It is
// in the standard folder, as it must be found first.
type location struct {
	Dir    string `json:"dir,omitempty"`
	Next   string `json:"next,omitempty"`   // to move to when GeekTerm starts
	Old    string `json:"old,omitempty"`    // where the data was before
	Failed string `json:"failed,omitempty"` // why it could not be moved
}

// Home is where to look for the data.
type Home struct {
	Dir   string // the standard folder
	Fixed bool   // the environment has decided
}

func readLocation(home string) (l location, err error) {
	b, err := os.ReadFile(filepath.Join(home, locationFile))
	if errors.Is(err, fs.ErrNotExist) {
		return l, nil
	}
	if err == nil {
		if err = json.Unmarshal(b, &l); err != nil {
			err = fmt.Errorf("%s: %w", filepath.Join(home, locationFile), err)
		}
	}
	return l, err
}

func (l location) save(home string) error {
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(l, "", "  ")
	return vault.WriteFile(filepath.Join(home, locationFile), b)
}

func (l location) dir(home string) string {
	if l.Dir == "" {
		return home
	}
	return l.Dir
}

func hasData(dir string) bool {
	st, err := os.Stat(filepath.Join(dir, dbName))
	return err == nil && st.Mode().IsRegular()
}

// What is needed before the data can be opened.
const (
	needPlace = "place" // a new user, who has not chosen a folder
	needDrive = "drive" // the folder is not there
	needKey   = "key"   // the keychain does not have the key

	needRepair = "repair" // the data is there, but cannot be opened
)

// Find gives the folder, and what the user has to do first, if anything. A move
// that was chosen in the last run is made here, while nothing is open, and a
// backup is put back. When only that fails, there is a folder with the error.
func (p Home) Find() (dir, need string, err error) {
	if p.Fixed {
		return p.Dir, "", swap(p.Dir)
	}
	l, err := readLocation(p.Dir)
	if err != nil {
		return "", "", err
	}
	dir = l.dir(p.Dir)
	if dir != p.Dir {
		// A backup that was made ready here, before it was decided that the data
		// is here too. It would replace newer data if that is moved here later.
		_ = discard(p.Dir)
	}
	if err := swap(dir); err != nil {
		return dir, "", err
	}
	if l.Next != "" && hasData(dir) {
		next := l.Next
		l.Next, l.Failed = "", ""
		if err := moveData(dir, next); err != nil {
			l.Failed = err.Error()
		} else {
			l.Dir, l.Old, dir = next, dir, next
			if next == p.Dir {
				l.Dir = ""
			}
		}
		if err := l.save(p.Dir); err != nil {
			return "", "", err
		}
	}
	switch {
	case hasData(dir):
		return dir, "", nil
	case l.Dir != "":
		return dir, needDrive, nil
	}
	return dir, needPlace, nil
}

// moveData copies everything and compares it. The old files stay.
func moveData(from, to string) error {
	if err := checkPlace(to); err != nil {
		return err
	}
	if hasData(to) {
		return errors.New("there is GeekTerm data in the folder already")
	}
	if inside(from, to) || inside(to, from) {
		return errors.New("one of the folders is in the other")
	}
	if err := os.MkdirAll(to, 0o700); err != nil {
		return err
	}
	var made []string
	err := func() error {
		// The database comes last. Without it, the folder is not taken for one
		// with data if this is interrupted.
		names := ownIn(from)
		slices.Reverse(names)
		for _, n := range names {
			if err := copyTree(filepath.Join(from, n), filepath.Join(to, n), &made); err != nil {
				return err
			}
		}
		return nil
	}()
	if err != nil {
		for _, p := range slices.Backward(made) { // only what was made here
			_ = os.Remove(p)
		}
	}
	return err
}

func inside(outer, inner string) bool {
	rel, err := filepath.Rel(outer, inner)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func copyTree(from, to string, made *[]string) error {
	st, err := os.Lstat(from)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	switch {
	case st.IsDir():
		if err := os.Mkdir(to, 0o700); err == nil {
			*made = append(*made, to)
		} else if !errors.Is(err, fs.ErrExist) {
			return err
		}
		list, err := os.ReadDir(from)
		if err != nil {
			return err
		}
		for _, e := range list {
			if err := copyTree(filepath.Join(from, e.Name()), filepath.Join(to, e.Name()), made); err != nil {
				return err
			}
		}
		return nil
	case !st.Mode().IsRegular():
		return nil // a link stays where it is
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if errors.Is(err, fs.ErrExist) && slices.Contains([]string{".log", ".txt"}, strings.ToLower(filepath.Ext(to))) && beginsWith(to, in) {
		return nil // the log folder stayed in use when the data was moved away, and now it comes back
	}
	if err != nil {
		return err
	}
	*made = append(*made, to)
	a, b := sha256.New(), sha256.New()
	_, err = io.Copy(io.MultiWriter(out, a), in)
	if err = errors.Join(err, out.Sync()); err == nil {
		if _, err = out.Seek(0, io.SeekStart); err == nil {
			_, err = io.Copy(b, out)
		}
	}
	if err = errors.Join(err, out.Close()); err != nil {
		return err
	}
	if !bytes.Equal(a.Sum(nil), b.Sum(nil)) {
		return fmt.Errorf("%s was not copied right", to)
	}
	return os.Chtimes(to, st.ModTime(), st.ModTime())
}

// beginsWith reports whether the file at path has all of in, and maybe more after it.
func beginsWith(path string, in io.Reader) bool {
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	a, b := make([]byte, 64<<10), make([]byte, 64<<10)
	for {
		n, err := io.ReadFull(in, a)
		if _, err := io.ReadFull(f, b[:n]); err != nil || !bytes.Equal(a[:n], b[:n]) {
			return false
		}
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return true
		}
		if err != nil {
			return false
		}
	}
}

// checkPlace refuses a folder where the database would be damaged sooner or
// later: a cloud program copies it while it is being written, and locks do not
// work on every network drive.
func checkPlace(dir string) error {
	if !filepath.IsAbs(dir) {
		return errors.New("choose a folder")
	}
	if n := cloud.In(dir); n != "" {
		return fmt.Errorf("the folder is in %s, which could damage the data while GeekTerm uses it. Choose a folder that is only on this computer, and use the synchronisation instead", n)
	}
	if onNetwork(dir) {
		return errors.New("the folder is on a network drive, where the data could be damaged. Choose one on this computer")
	}
	return nil
}

// existing is the folder itself, or the nearest above it that has been made.
func existing(dir string) string {
	for {
		if _, err := os.Stat(dir); err == nil {
			return dir
		}
		up := filepath.Dir(dir)
		if up == dir {
			return dir
		}
		dir = up
	}
}

// proper is the folder that GeekTerm uses when the user has picked one: that
// itself if it has the data or is empty, and otherwise a new one in it.
func proper(dir string) string {
	if hasData(dir) {
		return dir
	}
	if list, err := os.ReadDir(dir); err == nil && len(list) == 0 {
		return dir
	}
	return filepath.Join(dir, "GeekTerm")
}

func writable(dir string) error {
	made := existing(dir)
	f, err := os.CreateTemp(made, ".geekterm-*")
	if err != nil {
		return errors.New("GeekTerm may not write in this folder")
	}
	f.Close()
	return os.Remove(f.Name())
}

// ---- before the data is open ----

// SetupState is what the first window shows. Need is "" when nothing is needed.
type SetupState struct {
	Need     string `json:"need"`
	Dir      string `json:"dir"`
	Standard string `json:"standard"`
	Language string `json:"language"`
	Fixed    bool   `json:"fixed"`   // the environment has decided on the folder
	Problem  string `json:"problem"` // why it cannot be opened
}

// PlaceChoice is a folder that the user has picked.
type PlaceChoice struct {
	Dir   string `json:"dir"`
	Data  bool   `json:"data"` // there is GeekTerm data in it
	Error string `json:"error"`
}

func choice(dir string) PlaceChoice {
	x := PlaceChoice{Dir: proper(dir)}
	x.Data = hasData(x.Dir)
	err := checkPlace(x.Dir)
	if err == nil {
		err = writable(x.Dir)
	}
	if err != nil {
		x.Error = err.Error()
	}
	return x
}

// SetupService works before the data is open, when no other service does.
type SetupService struct {
	place Home
	open  func(dir string) (action string, err error)
	busy  chan struct{}
	dir   string
	need  string
	wrong error // with needRepair

	backup picked
}

// NewSetupService finds the data. open is called once, when it can be opened.
func NewSetupService(p Home, open func(dir string) (string, error)) (*SetupService, error) {
	s := &SetupService{place: p, open: open, busy: make(chan struct{}, 1)}
	var err error
	if s.dir, s.need, err = p.Find(); err != nil {
		if s.dir == "" {
			return nil, err
		}
		s.need, s.wrong = needRepair, err
	}
	return s, nil
}

// Begin opens the data. It says whether that was possible without the user.
func (s *SetupService) Begin(ctx context.Context) (action string, done bool, err error) {
	s.busy <- struct{}{}
	defer func() { <-s.busy }()
	if s.need != "" {
		return "", false, nil
	}
	return s.begin(ctx)
}

func (s *SetupService) begin(ctx context.Context) (action string, done bool, err error) {
	action, err = s.open(s.dir)
	if errors.Is(err, vault.ErrNoKey) {
		s.need = needKey
		return "", false, nil
	}
	if err != nil { // ending here would only end every start like this
		slog.Error("open the data", "error", err)
		s.need, s.wrong = needRepair, err
		return "", false, nil
	}
	s.need, s.wrong = "", nil
	return action, true, nil
}

func (s *SetupService) State() SetupState {
	s.busy <- struct{}{}
	defer func() { <-s.busy }()
	x := SetupState{Need: s.need, Dir: s.dir, Standard: s.place.Dir, Language: SystemLanguage(), Fixed: s.place.Fixed}
	if s.need == needRepair {
		x.Problem = s.wrong.Error()
	}
	return x
}

func (s *SetupService) Pick(ctx context.Context) (*PlaceChoice, error) {
	return pickPlace(ctx)
}

// SetupResult says what is needed next, or what the window is to do.
type SetupResult struct {
	Need   string `json:"need"`
	Action string `json:"action"`
}

func (s *SetupService) next(ctx context.Context) (SetupResult, error) {
	action, _, err := s.begin(ctx)
	return SetupResult{s.need, action}, err
}

// Use puts the data in dir, or opens what is there. "" is the standard folder.
func (s *SetupService) Use(ctx context.Context, dir string) (SetupResult, error) {
	s.busy <- struct{}{}
	defer func() { <-s.busy }()
	if s.need == "" || s.place.Fixed {
		return SetupResult{}, errors.New("the folder is chosen already")
	}
	l := location{}
	if dir != "" && dir != s.place.Dir {
		if x := choice(dir); x.Error != "" {
			return SetupResult{}, errors.New(x.Error)
		}
		l.Dir = dir
	}
	if err := l.save(s.place.Dir); err != nil {
		return SetupResult{}, err
	}
	s.dir = l.dir(s.place.Dir)
	return s.next(ctx)
}

// Again looks for the folder once more, when a drive has been connected, or
// tries to open what could not be opened.
func (s *SetupService) Again(ctx context.Context) (SetupResult, error) {
	s.busy <- struct{}{}
	defer func() { <-s.busy }()
	if s.need == needRepair {
		dir, need, err := s.place.Find()
		if err != nil {
			return SetupResult{}, err
		}
		if s.dir, s.need = dir, need; need != "" {
			return SetupResult{Need: need}, nil
		}
		x, err := s.next(ctx)
		if err == nil && x.Need == needRepair {
			err = s.wrong
		}
		return x, err
	}
	if s.need != needDrive {
		return SetupResult{Need: s.need}, nil
	}
	if !hasData(s.dir) {
		return SetupResult{}, errors.New("the folder is still not there")
	}
	return s.next(ctx)
}

// Unlock opens the data with the password when the keychain does not have the
// key, and puts it there again.
func (s *SetupService) Unlock(ctx context.Context, password string) (SetupResult, error) {
	s.busy <- struct{}{}
	defer func() { <-s.busy }()
	if s.need != needKey {
		return SetupResult{Need: s.need}, nil
	}
	if err := keeper(s.dir).Recover(password); err != nil {
		return SetupResult{}, err
	}
	return s.next(ctx)
}

// openData opens the database in dir, encrypted or not.
func openData(ctx context.Context, dir string) (*database.DB, error) {
	path := filepath.Join(dir, dbName)
	sealed, err := database.IsEncrypted(path)
	if err != nil {
		return nil, err
	}
	var key []byte
	if sealed {
		// A file that is neither has no key beside it, and is damaged.
		if _, err := os.Stat(filepath.Join(dir, vault.FileName)); err == nil {
			if key, err = keeper(dir).Key(ctx); err != nil {
				return nil, err
			}
			defer clear(key)
		}
	}
	db, err := database.OpenWith(ctx, path, key)
	if err != nil && sealed && key == nil {
		err = fmt.Errorf("%w. If the data was encrypted, %s is missing beside it", err, vault.FileName)
	}
	return db, err
}
