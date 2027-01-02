package app

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/geekterm/geekterm/internal/sessions"
	"github.com/google/uuid"
)

// Template is what new sessions can begin with.
type Template struct {
	ID      string           `json:"id"`
	Name    string           `json:"name"`
	Session sessions.Session `json:"session"`
}

// clean takes out what belongs to one session. Weak encryption, or none, is
// allowed for each session by itself.
func (t *Template) clean() error {
	t.Name = strings.TrimSpace(t.Name)
	if t.Name == "" || len(t.Name) > 128 || strings.ContainsFunc(t.Name, func(r rune) bool { return r < ' ' }) {
		return errors.New("a template needs a name of at most 128 characters")
	}
	s := &t.Session
	s.ID, s.FolderID, s.Name, s.Favorite = "", "", "", false
	s.Settings.LegacyAlgorithms, s.Settings.AllowPlaintext = false, false
	s.Settings.PromptNames = nil
	delete(s.Meta, sessions.InventoryField)
	if s.Protocol != sessions.ProtocolSerial && s.Protocol != sessions.ProtocolLocal {
		s.Host = ""
	}
	x := *s
	x.Name, x.Settings.AllowPlaintext = "x", sessions.Plaintext(x.Protocol)
	if x.Host == "" && x.Protocol != sessions.ProtocolLocal {
		x.Host = "x"
	}
	if x.Protocol == sessions.ProtocolTCP && x.Settings.Port == nil {
		one := 1
		x.Settings.Port = &one // chosen with the host
	}
	return x.Check()
}

// Templates lists them. A login profile that is gone is left out,
// and a jump host that is gone must be chosen again.
func (s *SystemService) Templates(ctx context.Context) ([]Template, error) {
	list, err := setting[Template](ctx, s.c, "templates")
	if err != nil {
		return nil, err
	}
	profiles, err := s.c.Profiles.List(ctx)
	if err != nil {
		return nil, err
	}
	have := map[string]bool{"": true}
	for _, p := range profiles {
		have[p.ID] = true
	}
	for i := range list {
		x := &list[i].Session.Settings
		x.LegacyAlgorithms, x.AllowPlaintext = false, false // see clean; the list can be from a backup
		for _, id := range []**string{&x.CredentialID, &x.ProxyCredentialID} {
			if *id != nil && !have[**id] {
				*id = nil
			}
		}
		for j := range x.LoginSteps {
			if !have[x.LoginSteps[j].CredentialID] {
				x.LoginSteps[j].CredentialID = ""
			}
		}
		if x.JumpHostID != nil && *x.JumpHostID != "" {
			if _, err := s.c.Sessions.Get(ctx, *x.JumpHostID); errors.Is(err, sessions.ErrNotFound) {
				ask := "?" // the user must choose, as it would connect directly without
				x.JumpHostID = &ask
			} else if err != nil {
				return nil, err
			}
		}
		if list[i].Session.Tags == nil {
			list[i].Session.Tags = []string{}
		}
		if list[i].Session.Meta == nil {
			list[i].Session.Meta = map[string]string{}
		}
	}
	return list, nil
}

// SaveTemplate adds a template, or replaces the one with the same ID.
func (s *SystemService) SaveTemplate(ctx context.Context, t Template) error {
	if err := t.clean(); err != nil {
		return err
	}
	s.c.desk.Lock()
	defer s.c.desk.Unlock()
	list, err := repair[Template](ctx, s.c, "templates")
	if err != nil {
		return err
	}
	if slices.ContainsFunc(list, func(x Template) bool { return x.ID != t.ID && strings.EqualFold(x.Name, t.Name) }) {
		return errors.New("there is already a template with that name")
	}
	i := slices.IndexFunc(list, func(x Template) bool { return x.ID == t.ID })
	switch {
	case t.ID == "" && len(list) >= 200:
		return errors.New("too many templates")
	case t.ID == "":
		t.ID = uuid.NewString()
		list = append(list, t)
	case i < 0:
		return errors.New("the template was deleted in another window")
	default:
		list[i] = t
	}
	slices.SortStableFunc(list, func(a, b Template) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return s.put(ctx, "templates", list)
}

func (s *SystemService) DeleteTemplate(ctx context.Context, id string) error {
	s.c.desk.Lock()
	defer s.c.desk.Unlock()
	list, err := repair[Template](ctx, s.c, "templates")
	if err != nil {
		return err
	}
	return s.put(ctx, "templates", slices.DeleteFunc(list, func(x Template) bool { return x.ID == id }))
}
