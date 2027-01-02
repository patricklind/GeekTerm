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
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/geekterm/geekterm/internal/configs"
	"github.com/geekterm/geekterm/internal/connection"
	"github.com/geekterm/geekterm/internal/credentials"
	"github.com/geekterm/geekterm/internal/database"
	"github.com/geekterm/geekterm/internal/files"
	"github.com/geekterm/geekterm/internal/script"
	"github.com/geekterm/geekterm/internal/security"
	"github.com/geekterm/geekterm/internal/sessions"
	"github.com/geekterm/geekterm/internal/terminal"
	"github.com/geekterm/geekterm/internal/transfer"
	"github.com/geekterm/geekterm/internal/update"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const Version = "0.18.0"

// leftoverSetting holds what uploads that were given up have left on servers.
// It stays on this computer, as the local files do.
const leftoverSetting = "upload-leftovers"

// resumeSetting stores resumable SFTP downloads on this computer.
const resumeSetting = "download-resumes-v1"

// Core wires the components together. It has no dependency on a window.
type Core struct {
	DB       *database.DB
	Sessions *sessions.Store
	Profiles *credentials.Store
	OP       credentials.OnePassword
	Secrets  *credentials.Registry
	Memory   *credentials.Memory
	desk     sync.Mutex // lists that are read and written back
	guard    guard
	HostKeys *security.HostKeys
	Engine   *terminal.Engine
	Files    *files.Manager
	Scripts  *script.Manager
	Configs  *configs.Store
	plans    schedules
	Sync     *syncer
	Dir      string
	prefs    atomic.Pointer[Preferences] // as they were last read or saved
	parts    running
}

// DataDir is the per-user application data directory. The data may be in another
// one; see Home.
func DataDir() (Home, error) {
	if d := os.Getenv("GEEKTERM_DATA_DIR"); d != "" {
		d, err := filepath.Abs(d)
		return Home{d, true}, err
	}
	base, err := os.UserConfigDir()
	if runtime.GOOS == "windows" {
		// Local, not roaming: a database must not be synchronised while open.
		base, err = os.UserCacheDir()
	}
	if err != nil {
		return Home{}, err
	}
	return Home{filepath.Join(base, "GeekTerm"), false}, nil
}

func NewCore(ctx context.Context, dir string) (*Core, error) {
	c := &Core{}
	return c, c.Load(ctx, dir)
}

// Load opens the data in dir. Until then nothing else may be used, although the
// services may have the core already.
func (c *Core) Load(ctx context.Context, dir string) error {
	db, err := openData(ctx, dir)
	if err != nil {
		return err
	}
	st, err := sessions.NewStore(ctx, db)
	if err != nil {
		db.Close()
		return err
	}
	op := credentials.OnePassword{}
	reg := credentials.NewRegistry(op, credentials.Keychain{}, credentials.NewBitwarden(""), credentials.NewKeePassXC(""), credentials.Vault{})
	hk := &security.HostKeys{Path: filepath.Join(dir, "known_hosts")}
	if home, err := os.UserHomeDir(); err == nil {
		hk.ReadOnly = []string{filepath.Join(home, ".ssh", "known_hosts")}
	}
	c.DB, c.Sessions, c.Profiles, c.OP, c.Secrets, c.Memory, c.HostKeys, c.Dir = db, st, credentials.NewStore(db, reg), op, reg, &credentials.Memory{}, hk, dir
	c.Engine = &terminal.Engine{
		Sessions: st, Profiles: c.Profiles, Secrets: reg, Memory: c.Memory, HostKeys: hk,
		Audit: func(kind, detail string) { _ = db.Audit(context.Background(), kind, detail) },
		LogDir: func() string {
			if d := c.prefs.Load().LogDir; d != "" {
				return d
			}
			return filepath.Join(dir, "logs")
		},
		Shell: func() string { return c.prefs.Load().Shell },
	}
	p := defaults()
	c.use(&p)
	if p, err = NewSystemService(c).Preferences(ctx); err == nil {
		c.use(&p)
	}
	st.Defaults = func() sessions.Settings { return c.prefs.Load().sessionDefaults() }
	c.Files = &files.Manager{Allowed: func() error { return c.on("files") }, Client: c.Engine.SSH, Place: c.Engine.Place, Audit: c.Engine.Audit, Emit: func(t files.Transfer) {
		if a := application.Get(); a != nil {
			a.Event.Emit("transfer", t)
		}
	}}
	c.Files.SaveResumes = func(records []files.ResumeRecord) error {
		b, err := json.Marshal(records)
		if err != nil {
			return err
		}
		return db.SetSetting(context.Background(), resumeSetting, string(b))
	}
	if v, err := db.Setting(ctx, resumeSetting); err == nil && v != "" {
		var records []files.ResumeRecord
		if json.Unmarshal([]byte(v), &records) == nil {
			c.Files.RestoreResumes(records)
		}
	}
	if v, err := db.Setting(ctx, leftoverSetting); err == nil && v != "" {
		_ = json.Unmarshal([]byte(v), &c.Files.Left)
	}
	c.Files.Keep = func(l []files.Leftover) {
		b, _ := json.Marshal(l)
		_ = db.SetSetting(context.Background(), leftoverSetting, string(b))
	}
	c.Engine.Ended = c.Files.End
	c.Engine.Locked = c.Locked
	c.Engine.Proxy = c.Proxy
	c.Profiles.Elsewhere = c.refUsed
	c.Configs = &configs.Store{DB: db, Vault: credentials.Keychain{}}
	c.Scripts = &script.Manager{Engine: c.Engine, Audit: c.Engine.Audit, Dir: func() string { return filepath.Join(dir, "output") }, Emit: func(e script.Event) {
		if a := application.Get(); a != nil {
			a.Event.Emit("script", e)
		}
	}}
	if err := c.startLock(ctx); err != nil {
		db.Close()
		return err
	}
	go c.watchLock()
	c.plans.start(c)
	c.Sync = newSyncer(c)
	c.Sync.start(ctx)
	return nil
}

func (c *Core) use(p *Preferences) {
	c.prefs.Store(p)
	credentials.SetOpenFor(time.Duration(p.LockMinutes) * time.Minute)
}

func (c *Core) Close() error {
	if c.Sync == nil { // it was never opened
		return nil
	}
	c.guard.once.Do(func() { close(c.guard.stop) })
	c.Sync.close()
	c.plans.close()
	c.Scripts.Stop()
	c.Files.Close()
	c.Engine.Close(2 * time.Second)
	c.Lock()
	c.discard(3 * time.Second)
	return c.DB.Close()
}

// discard removes passwords of dialogs that went away with their window, and
// lets removals that are under way end. The keychain may be locked and wait for
// the user, but quitting does not: then they stay.
func (c *Core) discard(limit time.Duration) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	done := make(chan struct{})
	go func() { c.Profiles.Discard(ctx); c.Profiles.Wait(ctx); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

// Lock closes the password managers and forgets passwords that were typed.
func (c *Core) Lock() {
	if c.Engine != nil {
		c.Engine.DisableCLIAnalysis()
	}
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

// KnowPrompt remembers what the equipment of a session calls itself.
func (s *SessionService) KnowPrompt(ctx context.Context, id, name string) error {
	added, err := s.c.Sessions.KnowPrompt(ctx, id, name)
	if added && err == nil {
		changed("sessions")
	}
	return err
}

// Below lists what "connect to all" in a folder opens, one more than it may.
func (s *SessionService) Below(ctx context.Context, folderID string) ([]sessions.Item, error) {
	return s.c.Sessions.Below(ctx, folderID, 101)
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

// ProfileUses is what must be changed before a profile can be deleted.
type ProfileUses struct {
	Items []credentials.Use `json:"items"`
	Count int               `json:"count"`
}

func (s *CredentialService) Uses(ctx context.Context, id string) (x ProfileUses, err error) {
	const most = 10
	if x.Items, err = s.others(ctx, id); err != nil {
		return
	}
	x.Count = len(x.Items)
	x.Items = x.Items[:min(most, len(x.Items))]
	list, n, err := s.c.Profiles.Uses(ctx, id, most-len(x.Items))
	x.Items, x.Count = append(x.Items, list...), x.Count+n
	return
}

// others are the proxies and the servers with equipment that use a profile.
func (s *CredentialService) others(ctx context.Context, id string) ([]credentials.Use, error) {
	out := []credentials.Use{}
	proxies, err := setting[sessions.Proxy](ctx, s.c, "proxies")
	if err != nil {
		return nil, err
	}
	for _, p := range proxies {
		if p.CredentialID == id {
			out = append(out, credentials.Use{Kind: "proxy", Name: p.Name})
		}
	}
	sources, err := setting[Inventory](ctx, s.c, inventoriesKey)
	for _, x := range sources {
		if x.CredentialID == id {
			out = append(out, credentials.Use{Kind: "source", Name: x.Name})
		}
	}
	return out, err
}

func (s *CredentialService) Delete(ctx context.Context, id string) error {
	s.c.desk.Lock()
	defer s.c.desk.Unlock()
	others, err := s.others(ctx, id)
	if err != nil {
		return err
	}
	for _, x := range others {
		if x.Kind == "proxy" {
			return fmt.Errorf("the profile is used by the proxy %s", x.Name)
		}
		return fmt.Errorf("the profile is used by the server %s", x.Name)
	}
	err = s.c.Profiles.Delete(ctx, id)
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
	return s.c.Profiles.Keep(value)
}

// DiscardFromKeychain removes what StoreInKeychain has saved for a dialog that
// was cancelled. What is in use stays.
func (s *CredentialService) DiscardFromKeychain(ctx context.Context, refs []string) {
	if len(refs) > 0 {
		s.c.Profiles.Discard(ctx, refs...)
	}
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

type SystemService struct {
	c *Core

	keysMu sync.Mutex
	keys   *security.Import // the file read last, waiting for the user's choices
	keysID string
}

func NewSystemService(c *Core) *SystemService { return &SystemService{c: c} }

type Info struct {
	Version string `json:"version"`
	OS      string `json:"os"`
	Arch    string `json:"arch"`
	DataDir string `json:"dataDir"`
	LogDir  string `json:"logDir"` // when none is chosen
	// Language is what the interface uses when it follows the system: one of Languages.
	Language string `json:"language"`
	// Shells are those that a local terminal can run.
	Shells []connection.Shell `json:"shells"`
	// NoUpdate tells why this copy cannot replace itself with a new version.
	NoUpdate string `json:"noUpdate"`
}

func (s *SystemService) Info() Info {
	i := Info{Version, runtime.GOOS, runtime.GOARCH, s.c.Dir, filepath.Join(s.c.Dir, "logs"), SystemLanguage(), connection.Shells(), ""}
	if err := update.Place(); err != nil {
		i.NoUpdate = err.Error()
	}
	return i
}

// Forget closes the password managers and forgets passwords that were typed.
func (s *SystemService) Forget() { s.c.Lock() }

// ShowFolder opens the folder with the logs, the data or the files of scripts
// in the file manager.
func (s *SystemService) ShowFolder(what string) error {
	dir := map[string]string{"logs": s.c.Engine.LogDir(), "data": s.c.Dir, "scripts": s.c.Scripts.Dir()}[what]
	if dir == "" {
		return errors.New("unknown folder")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return application.Get().Env.OpenFileManager(dir, false)
}

type Preferences struct {
	Theme      string `json:"theme"`    // system, dark, light
	Language   string `json:"language"` // system, or one of Languages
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
	Updates      string      `json:"updates"`   // of GeekTerm: ask (nothing is chosen, so nothing is done), off, tell, fetch

	// How the terminal looks. A scheme the interface does not know is the
	// standard one.
	UISize        int     `json:"uiSize"` // per cent
	DarkScheme    string  `json:"darkScheme"`
	LightScheme   string  `json:"lightScheme"`
	LineHeight    float64 `json:"lineHeight"`
	LetterSpacing int     `json:"letterSpacing"`
	CursorStyle   string  `json:"cursorStyle"` // block, bar, underline
	CursorBlink   bool    `json:"cursorBlink"`
	BoldBright    bool    `json:"boldBright"`
	Contrast      float64 `json:"contrast"` // the least between text and background

	Bell         string `json:"bell"`     // off, mark, sound
	Activity     bool   `json:"activity"` // mark hidden tabs with new output
	Notices      bool   `json:"notices"`  // on the icon, when another program is used
	ScrollSpeed  int    `json:"scrollSpeed"`
	Separators   string `json:"separators"` // end a word at a double click
	Reuse        bool   `json:"reuse"`      // show a session that is already open
	TypeScrolls  bool   `json:"typeScrolls"`
	FastScroll   int    `json:"fastScroll"`  // with Alt held down
	KeepErased   bool   `json:"keepErased"`  // a cleared screen goes to the scrollback
	LinkClick    bool   `json:"linkClick"`   // without Cmd or Ctrl
	ForceSelect  bool   `json:"forceSelect"` // macOS: Option selects in programs that use the mouse
	Retries      int    `json:"retries"`
	ConfirmPaste bool   `json:"confirmPaste"`
	ConfirmClose bool   `json:"confirmClose"`

	LockMinutes int               `json:"lockMinutes"` // password managers
	LogDir      string            `json:"logDir"`      // "" is in the data folder
	Shell       string            `json:"shell"`       // for local terminals; "" is the standard one
	Defaults    sessions.Settings `json:"defaults"`    // for all sessions

	Off []string `json:"off"` // functions that are not used; see features.go
}

// sessionDefaults combines global terminal preferences with the shared
// connection defaults. Folder and session values resolve over this layer.
func (p Preferences) sessionDefaults() sessions.Settings {
	d := p.Defaults.Common()
	d.FontFamily, d.FontSize, d.Scrollback, d.ScreenReader = &p.FontFamily, &p.FontSize, &p.Scrollback, &p.ScreenReader
	d.LineHeight, d.LetterSpacing, d.CursorStyle, d.CursorBlink = &p.LineHeight, &p.LetterSpacing, &p.CursorStyle, &p.CursorBlink
	d.BoldBright, d.Contrast, d.Bell, d.Activity = &p.BoldBright, &p.Contrast, &p.Bell, &p.Activity
	d.ScrollSpeed, d.FastScroll, d.TypeScrolls, d.KeepErased = &p.ScrollSpeed, &p.FastScroll, &p.TypeScrolls, &p.KeepErased
	d.Separators, d.RightClick, d.MiddlePaste, d.ConfirmPaste = &p.Separators, &p.RightClick, &p.MiddlePaste, &p.ConfirmPaste
	d.CopySelect, d.LinkClick, d.ForceSelect = &p.CopySelect, &p.LinkClick, &p.ForceSelect
	d.Reconnect, d.Retries, d.OptionMeta = &p.Reconnect, &p.Retries, &p.OptionMeta
	return d
}

func defaults() Preferences {
	return Preferences{Theme: "system", Language: "system", FontFamily: "", FontSize: 13, Scrollback: 10_000, CopySelect: true, Reconnect: true, Restore: "tabs", Updates: "ask", RightClick: "menu",
		UISize: 100, LineHeight: 1, CursorStyle: "block", CursorBlink: true, BoldBright: true, Contrast: 3, Bell: "mark", Notices: true, ScrollSpeed: 1, FastScroll: 5, TypeScrolls: true, Retries: 30, Separators: " ()[]{}',\"`", ConfirmPaste: true, ConfirmClose: true, LockMinutes: 15, Off: []string{},
		Highlights: []Highlight{
			{Pattern: `\b(administratively down|errors?|fail(ed|ure|s)?|down|denied|critical|err-disabled|notconnect|invalid|unreachable|timed out)\b`, Color: "red"},
			{Pattern: `\b(warnings?|disabled|deprecated|flapping)\b`, Color: "yellow"},
			{Pattern: `\b(up|ok|connected|established|success(ful)?|enabled)\b`, Color: "green"},
			{Pattern: `\b(\d{1,3}\.){3}\d{1,3}(/\d{1,2})?\b`, Color: "cyan"},
			{Pattern: `\b(GigabitEthernet|TenGigabitEthernet|TenGigE|FastEthernet|HundredGigE|Ethernet|Port-channel|Loopback|Vlan|Gi|Te|Fa|Eth|Po|Lo|Vl|[gx]e-|ae)\d+([/.:]\d+)*\b`, Color: "blue"},
		}}
}

var schemeName = regexp.MustCompile(`^[a-z0-9-]{0,32}$`)
var fontName = regexp.MustCompile(`^[\p{L}\p{N} ._-]{0,64}$`)

func (p Preferences) validate() error {
	switch {
	case p.Theme != "system" && p.Theme != "dark" && p.Theme != "light":
		return errors.New("unknown theme")
	case p.Language != "system" && !slices.Contains(Languages, p.Language):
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
	case p.Updates != "ask" && p.Updates != "off" && p.Updates != "tell" && p.Updates != "fetch":
		return errors.New("unknown choice for updates")
	case !schemeName.MatchString(p.DarkScheme) || !schemeName.MatchString(p.LightScheme):
		return errors.New("unknown colour scheme")
	case p.UISize < 80 || p.UISize > 200:
		return errors.New("size must be between 80 and 200 per cent")
	case !(p.LineHeight >= 1 && p.LineHeight <= 2):
		return errors.New("line height must be between 1 and 2")
	case p.LetterSpacing < 0 || p.LetterSpacing > 10:
		return errors.New("letter spacing must be between 0 and 10")
	case p.CursorStyle != "block" && p.CursorStyle != "bar" && p.CursorStyle != "underline":
		return errors.New("unknown cursor")
	case !(p.Contrast >= 1 && p.Contrast <= 21):
		return errors.New("contrast must be between 1 and 21")
	case p.Bell != "off" && p.Bell != "mark" && p.Bell != "sound":
		return errors.New("unknown choice for the bell")
	case p.ScrollSpeed < 1 || p.ScrollSpeed > 10:
		return errors.New("scroll speed must be between 1 and 10")
	case p.FastScroll < 1 || p.FastScroll > 50:
		return errors.New("fast scroll speed must be between 1 and 50")
	case p.Retries < 1 || p.Retries > 1000:
		return errors.New("attempts must be between 1 and 1000")
	case len(p.Separators) > 64 || strings.ContainsFunc(p.Separators, unicode.IsControl):
		return errors.New("invalid characters between words")
	case p.LockMinutes < 1 || p.LockMinutes > 24*60:
		return errors.New("the time before locking must be between 1 and 1440 minutes")
	case len(p.Shell) > 256 || strings.ContainsFunc(p.Shell, unicode.IsControl):
		return errors.New("unknown shell")
	case p.LogDir != "" && !filepath.IsAbs(p.LogDir):
		return errors.New("the log folder must be a full path")
	}
	if !reflect.DeepEqual(p.Defaults, p.Defaults.Common()) {
		return errors.New("this cannot be chosen for all sessions")
	}
	if err := p.Defaults.Check(); err != nil {
		return err
	}
	if err := checkOff(p.Off); err != nil {
		return err
	}
	return validHighlights(p.Highlights)
}

func (s *SystemService) Preferences(ctx context.Context) (Preferences, error) {
	v, err := s.c.DB.Setting(ctx, "preferences")
	return readPreferences(v), err
}

func readPreferences(v string) Preferences {
	p := defaults()
	var m map[string]json.RawMessage
	if v == "" || json.Unmarshal([]byte(v), &m) != nil {
		return p
	}
	if q, err := p.with(m); err == nil {
		return q
	}
	// One that cannot be used must not take the others with it.
	for k, one := range m {
		if q, err := p.with(map[string]json.RawMessage{k: one}); err == nil {
			p = q
		}
	}
	return p
}

// with returns p with some of it replaced.
func (p Preferences) with(m map[string]json.RawMessage) (Preferences, error) {
	// Decoding into what is there would mix the old and the new.
	if _, ok := m["highlights"]; ok {
		p.Highlights = nil
	}
	if _, ok := m["defaults"]; ok {
		p.Defaults = sessions.Settings{}
	}
	if _, ok := m["off"]; ok {
		p.Off = nil
	}
	b, err := json.Marshal(m)
	if err == nil {
		err = json.Unmarshal(b, &p)
	}
	if p.Off == nil {
		p.Off = []string{}
	}
	if err == nil {
		err = p.validate()
	}
	return p, err
}

// ChangePreferences saves only what the user changed, so that a window does
// not undo what was chosen in another.
func (s *SystemService) ChangePreferences(ctx context.Context, m map[string]json.RawMessage) error {
	return s.change(ctx, func(p Preferences) (Preferences, error) { return p.with(m) })
}

func (s *SystemService) SavePreferences(ctx context.Context, p Preferences) error {
	return s.change(ctx, func(Preferences) (Preferences, error) { return p, p.validate() })
}

func (s *SystemService) change(ctx context.Context, to func(Preferences) (Preferences, error)) error {
	gone, err := s.keep(ctx, to)
	for _, name := range gone { // now that the lists are unlocked
		s.c.stop(name)
	}
	return err
}

// keep saves them, and returns the functions that were turned off.
func (s *SystemService) keep(ctx context.Context, to func(Preferences) (Preferences, error)) ([]string, error) {
	s.c.desk.Lock()
	defer s.c.desk.Unlock()
	p, err := s.Preferences(ctx)
	if err != nil {
		return nil, err
	}
	if p, err = to(p); err != nil {
		return nil, err
	}
	gone, back, err := s.c.turn(ctx, p.Off)
	if err != nil {
		return nil, err
	}
	b, _ := json.Marshal(p)
	if err := s.c.DB.SetSetting(ctx, "preferences", string(b)); err != nil {
		back()
		return nil, err
	}
	s.c.use(&p)
	if p.Restore == "off" { // then nothing is kept either
		if err := s.c.DB.SetSetting(ctx, "workspace", ""); err != nil {
			return gone, err
		}
	}
	changed("preferences")
	return gone, nil
}

// DefaultPreferences is what a new user has.
func (s *SystemService) DefaultPreferences() Preferences { return defaults() }

// PickLogDir asks for a folder. It returns "" when the user cancels.
func (s *SystemService) PickLogDir(ctx context.Context) (string, error) {
	return dialogFor(ctx, application.Get().Dialog.OpenFile().CanChooseDirectories(true).CanChooseFiles(false).CanCreateDirectories(true).SetDirectory(s.c.Engine.LogDir())).PromptForSingleSelection()
}

func (s *SystemService) SerialPorts() ([]string, error) { return connection.SerialPorts() }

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

func (s *SystemService) PickKeyFile(ctx context.Context) (string, error) {
	home, _ := os.UserHomeDir()
	return dialogFor(ctx, application.Get().Dialog.OpenFile()).SetTitle("Private key").ShowHiddenFiles(true).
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
	return p, s.c.backup(ctx, p)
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
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
