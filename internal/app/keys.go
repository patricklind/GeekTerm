package app

import (
	"bytes"
	"context"
	"crypto"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/geekterm/geekterm/internal/connection"
	"github.com/geekterm/geekterm/internal/keys"
	"github.com/geekterm/geekterm/internal/terminal"
	"github.com/google/uuid"
	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/crypto/ssh"
)

// KeyService manages SSH keys. The interface names a key by an id, so it can
// only reach files in ~/.ssh and files the user has chosen in a dialog.
type KeyService struct {
	c     *Core
	home  string // of the user; set by tests
	mu    sync.Mutex
	paths map[string]string
}

func NewKeyService(c *Core) *KeyService {
	home, _ := os.UserHomeDir()
	return &KeyService{c: c, home: home, paths: map[string]string{}}
}

func (s *KeyService) dir() string { return filepath.Join(s.home, ".ssh") }

func (s *KeyService) add(x *keys.Info) *keys.Info {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, p := range s.paths {
		if p == x.Path {
			x.ID = id
			return x
		}
	}
	x.ID = uuid.NewString()
	s.paths[x.ID] = x.Path
	return x
}

func (s *KeyService) path(id string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p, ok := s.paths[id]; ok {
		return p, nil
	}
	return "", errors.New("not found")
}

// List shows the private keys in ~/.ssh.
func (s *KeyService) List() ([]keys.Info, error) {
	out := []keys.Info{}
	all, err := os.ReadDir(s.dir())
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	for i, e := range all {
		if i == 1000 {
			break
		}
		if n := e.Name(); e.IsDir() || strings.HasSuffix(n, ".pub") || strings.HasPrefix(n, "known_hosts") || strings.HasPrefix(n, "authorized_keys") || n == "config" {
			continue
		}
		if x, err := keys.Look(filepath.Join(s.dir(), e.Name())); err == nil {
			out = append(out, *s.add(x))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

// InAgent lists the keys in an agent, "system" or "1password", so that one
// can be chosen for a session.
func (s *KeyService) InAgent(ctx context.Context, socket string) ([]connection.AgentKey, error) {
	list, err := connection.AgentKeys(ctx, socket)
	for i := range list {
		list[i].Comment = terminal.Printable(list[i].Comment)
	}
	return list, err
}

// Open lets the user choose a key file. It returns nil when cancelled.
func (s *KeyService) Open(ctx context.Context) (*keys.Info, error) {
	p, err := dialogFor(ctx, application.Get().Dialog.OpenFile().SetTitle("Private key").ShowHiddenFiles(true).SetDirectory(s.dir())).PromptForSingleSelection()
	if err != nil || p == "" {
		return nil, err
	}
	x, err := keys.Look(p)
	if err != nil {
		return nil, err
	}
	return s.add(x), nil
}

func checkSecrets(v ...string) error {
	for _, x := range v {
		if len(x) > 1024 {
			return errors.New("the secret is empty or too long")
		}
	}
	return nil
}

func (s *KeyService) load(id, pass string) (crypto.Signer, string, error) {
	p, err := s.path(id)
	if err != nil {
		return nil, "", err
	}
	b, err := keys.Read(p)
	if err != nil {
		return nil, "", err
	}
	defer clear(b)
	var pw []byte
	if pass != "" {
		pw = []byte(pass)
		defer clear(pw)
	}
	k, err := keys.Parse(b, pw)
	return k, p, err
}

// Generate makes a key and asks where to save it. It returns nil when
// cancelled.
func (s *KeyService) Generate(ctx context.Context, kind, comment, pass string) (*keys.Info, error) {
	if err := checkSecrets(comment, pass); err != nil {
		return nil, err
	}
	k, err := keys.Generate(kind)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(s.dir(), 0o700); err != nil {
		return nil, err
	}
	name := "id_" + strings.NewReplacer("ecdsa-256", "ecdsa", "rsa-3072", "rsa", "rsa-4096", "rsa").Replace(kind)
	return s.save(ctx, name, k, comment, pass)
}

// Convert saves a copy of a key in OpenSSH's format with a passphrase of its
// own. The original is left alone.
func (s *KeyService) Convert(ctx context.Context, id, pass, comment, newPass string) (*keys.Info, error) {
	if err := checkSecrets(pass, comment, newPass); err != nil {
		return nil, err
	}
	k, p, err := s.load(id, pass)
	if err != nil {
		return nil, err
	}
	name := filepath.Base(p)
	name = strings.TrimSuffix(name, filepath.Ext(name))
	if !strings.EqualFold(filepath.Ext(p), ".ppk") {
		name = filepath.Base(p) + "-new"
	}
	return s.save(ctx, name, k, comment, newPass)
}

func (s *KeyService) save(ctx context.Context, name string, k crypto.Signer, comment, pass string) (*keys.Info, error) {
	for i := 0; i < 100; i++ {
		if _, err := os.Lstat(filepath.Join(s.dir(), name)); err != nil {
			break
		}
		name += "-new"
	}
	d := application.Get().Dialog.SaveFile().SetFilename(name).SetDirectory(s.dir()).ShowHiddenFiles(true)
	if w, ok := ctx.Value(application.WindowKey).(application.Window); ok {
		d.AttachToWindow(w)
	}
	p, err := d.PromptForSingleSelection()
	if err != nil || p == "" {
		return nil, err
	}
	return s.write(p, k, comment, pass)
}

func (s *KeyService) write(p string, k crypto.Signer, comment, pass string) (*keys.Info, error) {
	pw := []byte(pass)
	defer clear(pw)
	if err := keys.Save(p, k, comment, pw); err != nil {
		return nil, err
	}
	s.c.Engine.Audit("key.saved", filepath.Base(p))
	x, err := keys.Look(p)
	if err != nil {
		return nil, err
	}
	return s.add(x), nil
}

// AddToAgent gives a key to the system's SSH agent, for hours hours or until
// the agent stops if that is 0.
func (s *KeyService) AddToAgent(ctx context.Context, id, pass string, hours int) error {
	if hours < 0 || hours > 24*7 {
		return errors.New("invalid time")
	}
	if err := checkSecrets(pass); err != nil {
		return err
	}
	k, p, err := s.load(id, pass)
	if err != nil {
		return err
	}
	x, err := keys.Look(p)
	if err != nil {
		return err
	}
	var cert *ssh.Certificate
	pub, err := ssh.NewPublicKey(k.Public())
	if err != nil {
		return err
	}
	if c, err := keys.Certificate(keys.CertFor(p)); err == nil && !keys.Expired(c, time.Now()) && bytes.Equal(c.Key.Marshal(), pub.Marshal()) {
		cert = c
	}
	comment := x.Comment
	if comment == "" {
		comment = filepath.Base(p)
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if err := connection.AddToAgent(ctx, "system", k, cert, comment, time.Duration(hours)*time.Hour); err != nil {
		return err
	}
	s.c.Engine.Audit("key.agent", x.Fingerprint)
	return nil
}

// Target identifies the account and remote address of an already connected SSH terminal.
type KeyTarget struct {
	User    string `json:"user"`
	Address string `json:"address"`
}

type KeyInstallResult struct {
	Added        bool   `json:"added"`
	SessionSaved bool   `json:"sessionSaved"`
	SaveError    string `json:"saveError"`
}

func (s *KeyService) Target(term string) (KeyTarget, error) {
	c, err := s.c.Engine.SSH(term)
	if err != nil {
		return KeyTarget{}, err
	}
	return KeyTarget{User: c.User(), Address: c.RemoteAddr().String()}, nil
}

// Install puts the public key on the server that a terminal is connected to.
// It reports whether the public key was added and whether the saved session
// choice was updated. A key that already exists still updates that choice.
func (s *KeyService) Install(ctx context.Context, id, term, sessionID string, expected KeyTarget) (KeyInstallResult, error) {
	var result KeyInstallResult
	if _, err := s.c.Engine.SSH(term); err != nil {
		return result, err
	}
	activeSession := s.c.Engine.SessionID(term)
	if sessionID != activeSession {
		return result, errors.New("the selected session does not match this terminal")
	}
	var line, fingerprint string
	if strings.HasPrefix(id, "agent:") {
		x, err := connection.PublicAgentKey(ctx, id)
		if err != nil {
			return result, err
		}
		line, fingerprint = x.Public, x.Fingerprint
	} else {
		p, err := s.path(id)
		if err != nil {
			return result, err
		}
		x, err := keys.Look(p)
		if err != nil {
			return result, err
		}
		if x.Public == "" {
			return result, errors.New("the public key is not known; open the key once and save a copy")
		}
		line, fingerprint = x.Public, x.Fingerprint
	}
	c, err := s.c.Engine.SSH(term)
	if err != nil {
		return result, err
	}
	address := c.RemoteAddr().String()
	if c.User() != expected.User || address != expected.Address {
		return result, errors.New("the connected server changed; reopen SSH keys to confirm the destination again")
	}
	result.Added, err = keys.Install(ctx, c, line, 30*time.Second)
	if err != nil {
		return result, err
	}
	if result.Added {
		s.c.Engine.Audit("key.installed", fingerprint+" "+c.User()+"@"+address)
	}
	if sessionID != "" {
		if s.c.Engine.SessionID(term) != sessionID {
			result.SaveError = "the terminal session changed before its key choice could be saved"
			return result, nil
		}
		if same, err := s.c.Engine.SameServer(ctx, term); err != nil || !same {
			result.SaveError = "the session now points to another server or user"
			if err != nil {
				result.SaveError = err.Error()
			}
			return result, nil
		}
		choice := id
		if !strings.HasPrefix(id, "agent:") {
			choice, err = s.path(id)
			if err != nil {
				result.SaveError = err.Error()
				return result, nil
			}
		}
		if err := s.c.Sessions.SetKey(ctx, sessionID, choice); err != nil {
			result.SaveError = err.Error()
			return result, nil
		}
		result.SessionSaved = true
		changed("sessions")
	}
	return result, nil
}
