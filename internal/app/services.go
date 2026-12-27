// Package app exposes the application core to the user interface. Everything
// here is reachable from the web view, so every method validates its input and
// no method returns a secret.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sync"
	"time"

	"github.com/geekterm/geekterm/internal/connection"
	"github.com/geekterm/geekterm/internal/credentials"
	"github.com/geekterm/geekterm/internal/database"
	"github.com/geekterm/geekterm/internal/files"
	"github.com/geekterm/geekterm/internal/security"
	"github.com/geekterm/geekterm/internal/sessions"
	"github.com/geekterm/geekterm/internal/terminal"
	"github.com/geekterm/geekterm/internal/transfer"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const Version = "0.1.0"

// Core wires the components together. It has no dependency on a window.
type Core struct {
	DB       *database.DB
	Sessions *sessions.Store
	Profiles *credentials.Store
	OP       credentials.OnePassword
	Secrets  *credentials.Registry
	Memory   *credentials.Memory
	desk     sync.Mutex // named layouts are read and written back
	HostKeys *security.HostKeys
	Engine   *terminal.Engine
	Files    *files.Manager
	Dir      string
}

// DataDir is the per-user application data directory.
func DataDir() (string, error) {
	if d := os.Getenv("GEEKTERM_DATA_DIR"); d != "" {
		return filepath.Abs(d)
	}
	base, err := os.UserConfigDir()
	if runtime.GOOS == "windows" {
		// Local, not roaming: a database must not be synchronised while open.
		base, err = os.UserCacheDir()
	}
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "GeekTerm"), nil
}

func NewCore(ctx context.Context, dir string) (*Core, error) {
	db, err := database.Open(ctx, filepath.Join(dir, "geekterm.db"))
	if err != nil {
		return nil, err
	}
	st, err := sessions.NewStore(ctx, db)
	if err != nil {
		db.Close()
		return nil, err
	}
	op := credentials.OnePassword{}
	reg := credentials.NewRegistry(op, credentials.Keychain{}, credentials.NewBitwarden(""), credentials.NewKeePassXC(""), credentials.Vault{})
	hk := &security.HostKeys{Path: filepath.Join(dir, "known_hosts")}
	if home, err := os.UserHomeDir(); err == nil {
		hk.ReadOnly = []string{filepath.Join(home, ".ssh", "known_hosts")}
	}
	c := &Core{DB: db, Sessions: st, Profiles: credentials.NewStore(db, reg), OP: op, Secrets: reg, Memory: &credentials.Memory{}, HostKeys: hk, Dir: dir}
	c.Engine = &terminal.Engine{
		Sessions: st, Profiles: c.Profiles, Secrets: reg, Memory: c.Memory, HostKeys: hk,
		Audit:  func(kind, detail string) { _ = db.Audit(context.Background(), kind, detail) },
		LogDir: func() string { return filepath.Join(dir, "logs") },
	}
	c.Files = &files.Manager{Client: c.Engine.SSH, Audit: c.Engine.Audit, Emit: func(t files.Transfer) {
		if a := application.Get(); a != nil {
			a.Event.Emit("transfer", t)
		}
	}}
	c.Engine.Ended = c.Files.End
	return c, nil
}

func (c *Core) Close() error {
	c.Engine.Close(2 * time.Second)
	c.Lock()
	return c.DB.Close()
}

// Lock closes the password managers and forgets passwords that were typed.
func (c *Core) Lock() {
	c.Secrets.Lock()
	c.Memory.Clear()
}

func changed(what string) {
	if a := application.Get(); a != nil {
		a.Event.Emit("changed", what)
	}
}

// ---- sessions ----

type SessionService struct {
	c *Core

	mu     sync.Mutex
	plan   *transfer.Plan // the file read last, waiting for the user's choices
	planID string
}

func NewSessionService(c *Core) *SessionService { return &SessionService{c: c} }

type Tree struct {
	Folders   []sessions.Folder `json:"folders"`
	RootCount int               `json:"rootCount"`
	Favorites []sessions.Item   `json:"favorites"`
	Recent    []sessions.Item   `json:"recent"`
}

func (s *SessionService) Tree(ctx context.Context) (t Tree, err error) {
	if t.Folders, err = s.c.Sessions.Folders(ctx); err != nil {
		return
	}
	if t.RootCount, err = s.c.Sessions.RootCount(ctx); err != nil {
		return
	}
	if t.Favorites, err = s.c.Sessions.Favorites(ctx); err != nil {
		return
	}
	t.Recent, err = s.c.Sessions.Recent(ctx)
	return
}

func (s *SessionService) Children(ctx context.Context, folderID string, offset, limit int) ([]sessions.Item, error) {
	return s.c.Sessions.Children(ctx, folderID, offset, limit)
}

func (s *SessionService) Search(query string) []sessions.Item {
	return s.c.Sessions.Search(query, 200)
}

func (s *SessionService) Get(ctx context.Context, id string) (*sessions.Session, error) {
	return s.c.Sessions.Get(ctx, id)
}

// Inherited returns what a session in folderID would get from its folders.
func (s *SessionService) Inherited(ctx context.Context, folderID string) (sessions.Effective, error) {
	return s.c.Sessions.Effective(ctx, &sessions.Session{FolderID: folderID})
}

func (s *SessionService) Save(ctx context.Context, x sessions.Session) (*sessions.Session, error) {
	old, err := s.c.Sessions.Get(ctx, x.ID)
	if err != nil {
		old = &sessions.Session{}
	}
	if err := s.c.Sessions.Save(ctx, &x); err != nil {
		return nil, err
	}
	s.audit(ctx, old, &x)
	changed("sessions")
	return &x, nil
}

// audit records weakened security that is new, or that now covers another host.
func (s *SessionService) audit(ctx context.Context, old, x *sessions.Session) {
	moved := old.Host != x.Host
	if x.Settings.LegacyAlgorithms && (moved || !old.Settings.LegacyAlgorithms) {
		_ = s.c.DB.Audit(ctx, "session.legacy-algorithms", x.Name+" "+x.Host)
	}
	if x.Settings.AllowPlaintext && (moved || !old.Settings.AllowPlaintext) {
		_ = s.c.DB.Audit(ctx, "session.plaintext", x.Name+" "+x.Host)
	}
	if c := x.Settings.ProxyCommand; c != "" && c != old.Settings.ProxyCommand {
		_ = s.c.DB.Audit(ctx, "session.proxy-command", x.Name+" "+x.Host) // the command may be private
	}
}

func (s *SessionService) done(err error) error {
	if err == nil {
		changed("sessions")
	}
	return err
}

func (s *SessionService) Delete(ctx context.Context, ids []string) error {
	return s.done(s.c.Sessions.Delete(ctx, ids))
}

func (s *SessionService) Move(ctx context.Context, ids []string, folderID string) error {
	return s.done(s.c.Sessions.Move(ctx, ids, folderID))
}

// Edit changes several sessions at once.
func (s *SessionService) Edit(ctx context.Context, c sessions.Change) error {
	return s.done(s.c.Sessions.Edit(ctx, c))
}

// Below lists what "connect to all" in a folder opens, one more than it may.
func (s *SessionService) Below(ctx context.Context, folderID string) ([]sessions.Item, error) {
	return s.c.Sessions.Below(ctx, folderID, 101)
}

func (s *SessionService) Clone(ctx context.Context, id string) (*sessions.Session, error) {
	x, err := s.c.Sessions.Clone(ctx, id)
	if err == nil {
		s.audit(ctx, &sessions.Session{}, x)
	}
	return x, s.done(err)
}

func (s *SessionService) SaveFolder(ctx context.Context, f sessions.Folder) (*sessions.Folder, error) {
	x, err := s.c.Sessions.SaveFolder(ctx, f)
	return x, s.done(err)
}

func (s *SessionService) DeleteFolder(ctx context.Context, id string) error {
	return s.done(s.c.Sessions.DeleteFolder(ctx, id))
}

// ---- credentials ----

type CredentialService struct{ c *Core }

func NewCredentialService(c *Core) *CredentialService { return &CredentialService{c} }

func (s *CredentialService) List(ctx context.Context) ([]credentials.Profile, error) {
	return s.c.Profiles.List(ctx)
}

func (s *CredentialService) Save(ctx context.Context, p credentials.Profile) (*credentials.Profile, error) {
	if err := s.c.Profiles.Save(ctx, &p); err != nil {
		return nil, err
	}
	changed("credentials")
	return &p, nil
}

func (s *CredentialService) Delete(ctx context.Context, id string) error {
	err := s.c.Profiles.Delete(ctx, id)
	if err == nil {
		changed("credentials")
	}
	return err
}

// StoreInKeychain is write-only: the frontend can never read the value back.
func (s *CredentialService) StoreInKeychain(value string) (string, error) {
	if value == "" || len(value) > 4096 {
		return "", errors.New("the secret is empty or too long")
	}
	return credentials.Keychain{}.Store(value)
}

func (s *CredentialService) OPInstalled() bool {
	_, err := s.c.OP.Binary()
	return err == nil
}

func (s *CredentialService) OPVaults(ctx context.Context) ([]credentials.OPEntry, error) {
	return s.c.OP.Vaults(ctx)
}

func (s *CredentialService) OPItems(ctx context.Context, vault string) ([]credentials.OPEntry, error) {
	return s.c.OP.Items(ctx, vault)
}

func (s *CredentialService) OPFields(ctx context.Context, vault, item string) ([]credentials.OPField, error) {
	return s.c.OP.Fields(ctx, vault, item)
}

// Search lists what a password manager has. It fails with ErrLocked until
// Unlock is called.
func (s *CredentialService) Search(ctx context.Context, scheme, place, q string) ([]credentials.OPEntry, error) {
	b, err := s.c.Secrets.Browser(scheme)
	if err != nil {
		return nil, err
	}
	return b.Search(ctx, place, q)
}

func (s *CredentialService) Fields(ctx context.Context, scheme, place, id string) ([]credentials.OPField, error) {
	b, err := s.c.Secrets.Browser(scheme)
	if err != nil {
		return nil, err
	}
	return b.Fields(ctx, place, id)
}

func (s *CredentialService) Unlock(ctx context.Context, scheme, place, password string) error {
	if len(password) > 4096 {
		return errors.New("the secret is empty or too long")
	}
	return s.c.Secrets.Unlock(ctx, scheme, place, credentials.NewSecret([]byte(password)))
}

// PickKeePass lets the user choose a database, or a key file for the one in
// place. It returns where to look, for Search.
func (s *CredentialService) PickKeePass(place string, key bool) (string, error) {
	k := &credentials.KeePassXC{}
	if !key {
		p, err := application.Get().Dialog.OpenFile().SetTitle("KeePassXC").AddFilter("KeePass (*.kdbx)", "*.kdbx").PromptForSingleSelection()
		if err != nil || p == "" {
			return "", err
		}
		return k.Place(p, "")
	}
	db, err := k.Database(place)
	if err != nil {
		return "", err
	}
	p, err := application.Get().Dialog.OpenFile().SetTitle("Key file").PromptForSingleSelection()
	if err != nil || p == "" {
		return "", err
	}
	return k.Place(db, p)
}

// ---- system ----

type SystemService struct{ c *Core }

func NewSystemService(c *Core) *SystemService { return &SystemService{c} }

type Info struct {
	Version string `json:"version"`
	OS      string `json:"os"`
	Arch    string `json:"arch"`
	DataDir string `json:"dataDir"`
}

func (s *SystemService) Info() Info { return Info{Version, runtime.GOOS, runtime.GOARCH, s.c.Dir} }

type Preferences struct {
	Theme      string `json:"theme"`    // system, dark, light
	Language   string `json:"language"` // da, en
	FontFamily string `json:"fontFamily"`
	FontSize   int    `json:"fontSize"`
	Scrollback int    `json:"scrollback"`
	CopySelect bool   `json:"copySelect"`
	// Option sends Esc first on macOS, and no longer types special letters.
	OptionMeta  bool   `json:"optionMeta"`
	RightClick  string `json:"rightClick"` // menu, paste
	MiddlePaste bool   `json:"middlePaste"`
	// ScreenReader lets assistive technology read terminal output.
	ScreenReader bool        `json:"screenReader"`
	CommandBar   bool        `json:"commandBar"`
	Highlight    bool        `json:"highlight"` // use the rules below
	Highlights   []Highlight `json:"highlights"`
	Reconnect    bool        `json:"reconnect"` // after a lost connection
	Restore      string      `json:"restore"`   // at start: off, tabs, connect
}

func defaults() Preferences {
	return Preferences{Theme: "system", Language: "da", FontFamily: "", FontSize: 13, Scrollback: 10_000, Reconnect: true, Restore: "tabs", RightClick: "menu", Highlights: []Highlight{
		{Pattern: `\b(administratively down|errors?|fail(ed|ure|s)?|down|denied|critical|err-disabled|notconnect|invalid|unreachable|timed out)\b`, Color: "red"},
		{Pattern: `\b(warnings?|disabled|deprecated|flapping)\b`, Color: "yellow"},
		{Pattern: `\b(up|ok|connected|established|success(ful)?|enabled)\b`, Color: "green"},
		{Pattern: `\b(\d{1,3}\.){3}\d{1,3}(/\d{1,2})?\b`, Color: "cyan"},
		{Pattern: `\b(GigabitEthernet|TenGigabitEthernet|TenGigE|FastEthernet|HundredGigE|Ethernet|Port-channel|Loopback|Vlan|Gi|Te|Fa|Eth|Po|Lo|Vl|[gx]e-|ae)\d+([/.:]\d+)*\b`, Color: "blue"},
	}}
}

var fontName = regexp.MustCompile(`^[\p{L}\p{N} ._-]{0,64}$`)

func (p Preferences) validate() error {
	switch {
	case p.Theme != "system" && p.Theme != "dark" && p.Theme != "light":
		return errors.New("unknown theme")
	case p.Language != "da" && p.Language != "en":
		return errors.New("unknown language")
	case !fontName.MatchString(p.FontFamily):
		return errors.New("invalid font name")
	case p.FontSize < 6 || p.FontSize > 72:
		return errors.New("font size must be between 6 and 72")
	case p.Scrollback < 0 || p.Scrollback > 1_000_000:
		return errors.New("scrollback must be between 0 and 1,000,000 lines")
	case p.RightClick != "menu" && p.RightClick != "paste":
		return errors.New("unknown choice for the right mouse button")
	case p.Restore != "off" && p.Restore != "tabs" && p.Restore != "connect":
		return errors.New("unknown choice for the start")
	}
	return validHighlights(p.Highlights)
}

func (s *SystemService) Preferences(ctx context.Context) (Preferences, error) {
	p := defaults()
	v, err := s.c.DB.Setting(ctx, "preferences")
	if err != nil || v == "" {
		return p, err
	}
	if json.Unmarshal([]byte(v), &p) != nil || p.validate() != nil {
		return defaults(), nil
	}
	return p, nil
}

func (s *SystemService) SavePreferences(ctx context.Context, p Preferences) error {
	if err := p.validate(); err != nil {
		return err
	}
	b, _ := json.Marshal(p)
	if err := s.c.DB.SetSetting(ctx, "preferences", string(b)); err != nil {
		return err
	}
	if p.Restore == "off" { // then nothing is kept either
		if err := s.c.DB.SetSetting(ctx, "workspace", ""); err != nil {
			return err
		}
	}
	changed("preferences")
	return nil
}

func (s *SystemService) SerialPorts() ([]string, error) { return connection.SerialPorts() }

func (s *SystemService) HostKeys() ([]security.HostKeyEntry, error) { return s.c.HostKeys.List() }

func (s *SystemService) ForgetHostKey(ctx context.Context, host string) error {
	_ = s.c.DB.Audit(ctx, "hostkey.forgotten", host)
	return s.c.HostKeys.Forget(host)
}

func checkURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errors.New("only http and https links can be opened")
	}
	return u.String(), nil
}

// OpenURL opens a link in the default browser. The text comes from remote
// terminal output, so other schemes are refused.
func (s *SystemService) OpenURL(raw string) error {
	u, err := checkURL(raw)
	if err != nil {
		return err
	}
	return application.Get().Browser.OpenURL(u)
}

func (s *SystemService) PickKeyFile() (string, error) {
	home, _ := os.UserHomeDir()
	return application.Get().Dialog.OpenFile().SetTitle("Private key").ShowHiddenFiles(true).
		SetDirectory(filepath.Join(home, ".ssh")).PromptForSingleSelection()
}

// Backup asks for a destination and writes a copy of the database. It returns
// the path, or "" when cancelled.
func (s *SystemService) Backup(ctx context.Context) (string, error) {
	p, err := application.Get().Dialog.SaveFile().
		SetFilename(fmt.Sprintf("geekterm-%s.db", time.Now().Format("2006-01-02"))).PromptForSingleSelection()
	if err != nil || p == "" {
		return "", err
	}
	return p, s.c.replace(p, func(tmp string) error { return s.c.DB.Backup(ctx, tmp) })
}

// replace writes a file the user has chosen in a save dialog, which has
// already asked about overwriting. It is written next to the target first, so
// a failure cannot destroy an older good one.
func (c *Core) replace(path string, write func(tmp string) error) error {
	if a, err := os.Stat(path); err == nil {
		if b, err := os.Stat(c.DB.Path); err == nil && os.SameFile(a, b) {
			return errors.New("the backup cannot replace the database in use")
		}
	}
	tmp := path + ".partial"
	os.Remove(tmp)
	if err := write(tmp); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}
