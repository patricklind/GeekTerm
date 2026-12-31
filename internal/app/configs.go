package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/geekterm/geekterm/internal/configs"
	"github.com/geekterm/geekterm/internal/script"
	"github.com/geekterm/geekterm/internal/terminal"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// ConfigService saves the configurations of equipment and compares them. Only
// Send changes something on the equipment.
type ConfigService struct {
	c    *Core
	told func(Change) // instead of the event, in tests
}

func NewConfigService(c *Core) *ConfigService { return &ConfigService{c: c} }

// ConfigKind is a choice in the settings of a session.
type ConfigKind struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	configs.Profile
}

func (s *ConfigService) Kinds() []ConfigKind {
	var out []ConfigKind
	for _, k := range configs.Kinds {
		out = append(out, ConfigKind{k.ID, k.Name, configs.ProfileOf(k.ID)})
	}
	return out
}

func (s *ConfigService) emit(e script.Event) {
	if a := application.Get(); a != nil {
		a.Event.Emit("config", e)
	}
}

// Take saves the configuration of the equipment in each terminal. The event
// "config" tells how it went; its line is "first", "changed" or "same". Those
// where it could not start are returned with the reason.
func (s *ConfigService) Take(terms []string) map[string]string {
	failed := map[string]string{}
	for _, t := range terms {
		err := s.c.on("configs")
		if err == nil {
			_, err = s.c.Scripts.Do(t, "configuration", "config.read", s.emit, s.take)
		}
		if err != nil {
			failed[t] = err.Error()
		}
	}
	return failed
}

func (s *ConfigService) take(tap *terminal.Tap, print func(string)) error {
	if err := s.c.on("configs"); err != nil { // turned off meanwhile
		return err
	}
	_, state, err := s.read(tap)
	if err == nil {
		print(state)
	}
	return err
}

// deviceOf is what the versions of the equipment in a terminal are kept under.
func deviceOf(tap *terminal.Tap) (v configs.Version, err error) {
	v = configs.Version{Device: tap.Session, Name: tap.Name, Host: tap.Host}
	if v.Device == "" {
		if tap.Host == "" {
			return v, errors.New("the terminal on this computer has no configuration to save")
		}
		v.Device = "host:" + strings.ToLower(tap.Host)
		if tap.Port != 22 { // others may be behind the same address
			v.Device += fmt.Sprint(" ", tap.Port)
			v.Host += fmt.Sprint(" ", tap.Port)
		}
	}
	return v, nil
}

// read saves the configuration as it is now, and returns the newest version.
func (s *ConfigService) read(tap *terminal.Tap) (v configs.Version, state string, err error) {
	if v, err = deviceOf(tap); err != nil {
		return v, "", err
	}
	if err := tap.AtPrompt(); err != nil {
		return v, "", err
	}
	tap.Room(configs.MaxText)
	ctx, id := tap.Context(), tap.Kind
	if id == "" {
		id = s.c.Configs.Kind(ctx, v.Device)
	}
	text, id, err := configs.Fetch(tap, id, tap.ConfigCommand)
	var no *configs.Refused
	if errors.As(err, &no) && tap.Kind == "" { // it has become something else
		text, id, err = configs.Fetch(tap, "", "")
	}
	if err != nil {
		return v, "", err
	}
	v.Kind = id
	if state, err = s.c.Configs.Save(ctx, v, text); err != nil {
		return v, "", err
	}
	changed("configs")
	all, err := s.c.Configs.Versions(ctx, v.Device)
	if err != nil {
		return v, "", err
	}
	return all[0], state, nil
}

func (s *ConfigService) Stop(runs []string) {
	if len(runs) > 0 {
		s.c.Scripts.Stop(runs...)
	}
}

func (s *ConfigService) Devices(ctx context.Context) ([]configs.Device, error) {
	return s.c.Configs.Devices(ctx)
}

func (s *ConfigService) Versions(ctx context.Context, device string) ([]configs.Version, error) {
	return s.c.Configs.Versions(ctx, device)
}

func (s *ConfigService) Text(ctx context.Context, id string) (string, error) {
	_, text, err := s.c.Configs.Read(ctx, id)
	return text, err
}

func (s *ConfigService) Compare(ctx context.Context, a, b string) (*configs.Difference, error) {
	return s.c.Configs.Compare(ctx, a, b)
}

func (s *ConfigService) Find(ctx context.Context, text string) (*configs.Found, error) {
	return s.c.Configs.Find(ctx, text)
}

func (s *ConfigService) Delete(ctx context.Context, ids []string) error {
	if err := s.c.Configs.Delete(ctx, ids); err != nil {
		return err
	}
	_ = s.c.DB.Audit(ctx, "config.deleted", fmt.Sprint(len(ids)))
	changed("configs")
	return nil
}

// Export writes one version, readable, where the user chooses. It returns the
// path, or "" when cancelled.
func (s *ConfigService) Export(ctx context.Context, id string) (string, error) {
	v, text, err := s.c.Configs.Read(ctx, id)
	if err != nil {
		return "", err
	}
	p, err := application.Get().Dialog.SaveFile().SetFilename(terminal.FileName(v.Name+"_"+time.Unix(v.At, 0).Format("2006-01-02_1504")) + ".cfg").PromptForSingleSelection()
	if err != nil || p == "" {
		return "", err
	}
	_ = s.c.DB.Audit(ctx, "config.exported", v.Name+" "+v.Host)
	return p, s.c.replace(p, func(tmp string) error { return os.WriteFile(tmp, []byte(text), 0o600) })
}
