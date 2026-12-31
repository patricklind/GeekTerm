package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/geekterm/geekterm/internal/sessions"
	"github.com/geekterm/geekterm/internal/transfer"
	"github.com/google/uuid"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// ReadImport reads sessions from a file the user picks, from a folder when from
// is "folder", or, when it is "openssh" or "putty", from what the user has there. It changes nothing. nil means cancelled.
func (s *SessionService) ReadImport(ctx context.Context, from string) (*transfer.Preview, error) {
	var path string
	var err error
	switch from {
	case "putty":
		p, err := transfer.ReadPuTTY()
		if err != nil {
			return nil, err
		}
		return s.show(ctx, p)
	case "openssh":
		if path, err = transfer.OpenSSHConfig(); err == nil {
			if _, e := os.Stat(path); errors.Is(e, os.ErrNotExist) {
				err = fmt.Errorf("there is no OpenSSH configuration at %s", path)
			}
		}
	case "folder":
		path, err = dialogFor(ctx, application.Get().Dialog.OpenFile().CanChooseDirectories(true).CanChooseFiles(false).ShowHiddenFiles(true)).PromptForSingleSelection()
	default:
		path, err = dialogFor(ctx, application.Get().Dialog.OpenFile().ShowHiddenFiles(true)).PromptForSingleSelection()
	}
	if err != nil || path == "" {
		return nil, err
	}
	return s.preview(ctx, path)
}

func (s *SessionService) preview(ctx context.Context, path string) (*transfer.Preview, error) {
	p, err := transfer.Read(path)
	if err != nil {
		return nil, err
	}
	return s.show(ctx, p)
}

func (s *SessionService) show(ctx context.Context, p *transfer.Plan) (*transfer.Preview, error) {
	v, err := p.Preview(ctx, s.c.Sessions, s.c.Profiles)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.plan, s.planID = p, uuid.NewString()
	v.ID = s.planID
	return v, nil
}

// Import carries out the import that was previewed as id.
func (s *SessionService) Import(ctx context.Context, id string, c transfer.Choices) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.plan == nil || s.planID != id {
		return 0, errors.New("another file has been read since; choose the file again")
	}
	var err error
	if c.Proxies, err = setting[sessions.Proxy](ctx, s.c, "proxies"); err != nil {
		return 0, err
	}
	n, err := s.plan.Apply(ctx, s.c.Sessions, s.c.Profiles, c)
	if err != nil {
		return 0, err
	}
	_ = s.c.DB.Audit(ctx, "sessions.imported", fmt.Sprintf("%d from %s", n, s.plan.Source))
	s.plan = nil
	changed("sessions")
	changed("credentials")
	return n, nil
}

// Export asks for a destination and writes a folder, or everything when
// folderID is "", as a file for GeekTerm or as a table for a spreadsheet. It
// returns the path, or "" when cancelled.
func (s *SessionService) Export(ctx context.Context, folderID string, table bool) (string, error) {
	if table {
		comma := ','
		if SystemLanguage() != "en" { // what a spreadsheet opens in columns where 1,5 is a number
			comma = ';'
		}
		b, _, err := transfer.Table(ctx, s.c.Sessions, folderID, comma)
		if err != nil {
			return "", err
		}
		return s.saveExport(b, "csv")
	}
	proxies, err := setting[sessions.Proxy](ctx, s.c, "proxies")
	if err != nil {
		return "", err
	}
	b, _, err := transfer.Export(ctx, s.c.Sessions, s.c.Profiles, proxies, folderID)
	if err != nil {
		return "", err
	}
	return s.saveExport(b, "json")
}

func (s *SessionService) saveExport(b []byte, ext string) (string, error) {
	p, err := application.Get().Dialog.SaveFile().
		SetFilename(fmt.Sprintf("geekterm-sessions-%s.%s", time.Now().Format("2006-01-02"), ext)).PromptForSingleSelection()
	if err != nil || p == "" {
		return "", err
	}
	return p, s.c.replace(p, func(tmp string) error { return os.WriteFile(tmp, b, 0o600) })
}
