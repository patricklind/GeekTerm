package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"

	"github.com/geekterm/geekterm/internal/security"
	"github.com/geekterm/geekterm/internal/sessions"
	"github.com/google/uuid"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func (s *SystemService) HostKeys() ([]security.HostKeyEntry, error) { return s.c.HostKeys.List() }

func (s *SystemService) ForgetHostKey(ctx context.Context, e security.HostKeyEntry) error {
	if e.Revoked {
		_ = s.c.DB.Audit(ctx, "hostkey.unrevoked", e.Host+" "+e.Fingerprint)
		return s.c.HostKeys.Unrevoke(e)
	}
	_ = s.c.DB.Audit(ctx, "hostkey.forgotten", e.Host)
	return s.c.HostKeys.Forget(e.Host)
}

// ExportHostKeys asks for a destination. It returns the path, or "" when
// cancelled.
func (s *SystemService) ExportHostKeys(ctx context.Context) (string, error) {
	b, n, err := s.c.HostKeys.Export()
	if err != nil {
		return "", err
	}
	p, err := application.Get().Dialog.SaveFile().SetFilename("geekterm_known_hosts").PromptForSingleSelection()
	if err != nil || p == "" {
		return "", err
	}
	_ = s.c.DB.Audit(ctx, "hostkey.exported", fmt.Sprint(n))
	return p, s.c.replace(p, func(tmp string) error { return os.WriteFile(tmp, b, 0o600) })
}

// HostKeyPreview is what the user sees before anything is trusted.
type HostKeyPreview struct {
	ID   string `json:"id"`
	Path string `json:"path"`
	*security.Import
	More int `json:"more"` // new hosts that are not in the list
}

const shownHosts = 1000

// addresses are where the saved SSH sessions go, as in known_hosts.
func (c *Core) addresses(ctx context.Context) (out []string, err error) {
	list, err := c.Sessions.All(ctx)
	if err != nil {
		return nil, err
	}
	for _, s := range list {
		if s.Protocol != sessions.ProtocolSSH {
			continue
		}
		e, err := c.Sessions.Effective(ctx, s)
		if err != nil {
			return nil, err
		}
		out = append(out, net.JoinHostPort(s.Host, strconv.Itoa(e.Port)))
	}
	return out, nil
}

// ReadHostKeys reads a file that the user picks, and changes nothing. nil
// means cancelled.
func (s *SystemService) ReadHostKeys() (*HostKeyPreview, error) {
	p, err := application.Get().Dialog.OpenFile().ShowHiddenFiles(true).PromptForSingleSelection()
	if err != nil || p == "" {
		return nil, err
	}
	return s.readHostKeys(p)
}

func (s *SystemService) readHostKeys(path string) (*HostKeyPreview, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, errors.New("this is not an ordinary file")
	}
	if st.Size() > security.MaxKnownHosts {
		return nil, errors.New("the file is too large")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	known, err := s.c.addresses(context.Background())
	if err != nil {
		return nil, err
	}
	in, err := s.c.HostKeys.Read(b, known...)
	if err != nil {
		return nil, err
	}
	s.keysMu.Lock()
	defer s.keysMu.Unlock()
	s.keys, s.keysID = in, uuid.NewString()
	shown := *in
	v := &HostKeyPreview{ID: s.keysID, Path: path, Import: &shown}
	if n := len(shown.New) - shownHosts; n > 0 {
		shown.New, v.More = shown.New[:shownHosts], n
	}
	return v, nil
}

// ImportHostKeys records what was previewed as id. Hosts that are recorded with
// another key are replaced only when the user has named them.
func (s *SystemService) ImportHostKeys(ctx context.Context, id string, replace []string) (int, error) {
	s.keysMu.Lock()
	defer s.keysMu.Unlock()
	if s.keys == nil || s.keysID != id {
		return 0, errors.New("another file has been read since; choose the file again")
	}
	n, err := s.c.HostKeys.Add(s.keys, replace)
	if err != nil {
		return 0, err
	}
	s.keys = nil
	_ = s.c.DB.Audit(ctx, "hostkey.imported", fmt.Sprintf("%d hosts, %d replaced", n, len(replace)))
	for _, h := range replace {
		_ = s.c.DB.Audit(ctx, "hostkey.replaced", h)
	}
	changed("hostkeys")
	return n, nil
}
