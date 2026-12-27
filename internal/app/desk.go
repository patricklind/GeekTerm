package app

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// Layout is a named set of tabs. Like the workspace it says which sessions,
// never what was typed or shown in them.
type Layout struct {
	Name   string `json:"name"`
	Layout string `json:"layout"` // made and checked by the interface
}

// Key makes a key in a terminal send a text or choose something in the menu.
type Key struct {
	Key  string `json:"key"`  // such as Ctrl+Shift+KeyA, by the place on the keyboard
	Menu string `json:"menu"` // empty for a text
	Text string `json:"text"` // with \r, \n, \t, \e and \\
}

const maxScratchpad = 256 << 10

func setting[T any](ctx context.Context, c *Core, key string) ([]T, error) {
	out := []T{}
	v, err := c.DB.Setting(ctx, key)
	if err != nil || v == "" {
		return out, err
	}
	if err = json.Unmarshal([]byte(v), &out); out == nil { // a stored null
		out = []T{}
	}
	return out, err
}

// repair sets a list that cannot be read aside, so that a new one can be saved.
func repair[T any](ctx context.Context, c *Core, key string) ([]T, error) {
	list, err := setting[T](ctx, c, key)
	var bad *json.SyntaxError
	var kind *json.UnmarshalTypeError
	if errors.As(err, &bad) || errors.As(err, &kind) {
		v, _ := c.DB.Setting(ctx, key)
		return []T{}, c.DB.SetSetting(ctx, key+".damaged", v)
	}
	return list, err
}

func (s *SystemService) put(ctx context.Context, key string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := s.c.DB.SetSetting(ctx, key, string(b)); err != nil {
		return err
	}
	changed(key)
	return nil
}

func (s *SystemService) Layouts(ctx context.Context) ([]Layout, error) {
	return setting[Layout](ctx, s.c, "layouts")
}

// SaveLayout keeps a layout under a name. One with the same name is replaced
// only if the user has agreed to it.
func (s *SystemService) SaveLayout(ctx context.Context, l Layout, replace bool) error {
	l.Name = strings.TrimSpace(l.Name)
	if err := plainText(l.Name, 64, false); err != nil {
		return err
	}
	if len(l.Layout) > maxLayout || !json.Valid([]byte(l.Layout)) {
		return errors.New("the layout is not valid")
	}
	s.c.desk.Lock()
	defer s.c.desk.Unlock()
	list, err := repair[Layout](ctx, s.c, "layouts")
	if err != nil {
		return err
	}
	i := slices.IndexFunc(list, func(x Layout) bool { return strings.EqualFold(x.Name, l.Name) })
	switch {
	case i >= 0 && !replace:
		return errors.New("there is already a layout with that name")
	case i >= 0:
		list[i] = l
	case len(list) >= 100:
		return errors.New("too many layouts")
	default:
		list = append(list, l)
	}
	return s.put(ctx, "layouts", list)
}

func (s *SystemService) DeleteLayout(ctx context.Context, name string) error {
	s.c.desk.Lock()
	defer s.c.desk.Unlock()
	list, err := repair[Layout](ctx, s.c, "layouts")
	if err != nil {
		return err
	}
	return s.put(ctx, "layouts", slices.DeleteFunc(list, func(x Layout) bool { return x.Name == name }))
}

var (
	keyName  = regexp.MustCompile(`^(Ctrl\+)?(Alt\+)?(Shift\+)?(Meta\+)?[A-Za-z0-9]{1,20}$`)
	menuName = regexp.MustCompile(`^[a-z-]{1,30}$`)
)

func (s *SystemService) Keys(ctx context.Context) ([]Key, error) {
	return setting[Key](ctx, s.c, "keys")
}

// SaveKeys replaces the list that the user began with. If another window has
// changed it since, nothing is saved.
func (s *SystemService) SaveKeys(ctx context.Context, list, before []Key) error {
	if len(list) > 200 {
		return errors.New("too many keys")
	}
	seen := map[string]bool{}
	for _, k := range list {
		if !keyName.MatchString(k.Key) || (k.Menu != "" && !menuName.MatchString(k.Menu)) {
			return errors.New("the key is not valid")
		}
		if seen[k.Key] {
			return errors.New("the same key is used twice")
		}
		seen[k.Key] = true
		if k.Menu == "" {
			// A text of spaces is fine here.
			if k.Text == "" {
				return errors.New("a field is empty")
			}
			if err := plainText("x"+k.Text, 4096, false); err != nil {
				return err
			}
		}
	}
	if list == nil {
		list = []Key{}
	}
	s.c.desk.Lock()
	defer s.c.desk.Unlock()
	now, err := repair[Key](ctx, s.c, "keys")
	if err != nil {
		return err
	}
	if !slices.Equal(now, before) {
		return errors.New("the list was changed in another window; close it and open it again")
	}
	return s.put(ctx, "keys", list)
}

func (s *SystemService) Scratchpad(ctx context.Context) (string, error) {
	return s.c.DB.Setting(ctx, "scratchpad")
}

func (s *SystemService) SaveScratchpad(ctx context.Context, text string) error {
	if len(text) > maxScratchpad || !utf8.ValidString(text) {
		return errors.New("the scratchpad is too long")
	}
	if err := s.c.DB.SetSetting(ctx, "scratchpad", text); err != nil {
		return err
	}
	changed("scratchpad")
	return nil
}
