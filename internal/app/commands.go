package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"
)

// Command is a saved text that a button sends to terminals.
type Command struct {
	Name    string `json:"name"`
	Text    string `json:"text"`
	Enter   bool   `json:"enter"`   // press Enter after the last line
	Confirm bool   `json:"confirm"` // always ask first
	Folder  string `json:"folder"`  // "" for none
}

// Highlight colours text in terminal output. Pattern is a JavaScript regular
// expression, matched in the interface and never by the core.
type Highlight struct {
	Pattern string `json:"pattern"`
	Color   string `json:"color"`
	Case    bool   `json:"case"`
}

func plainText(s string, max int, lines bool) error {
	if strings.TrimSpace(s) == "" {
		return errors.New("a field is empty")
	}
	if len(s) > max {
		return errors.New("a field is too long or contains control characters")
	}
	for _, r := range s {
		if unicode.IsControl(r) && !(lines && (r == '\n' || r == '\t')) {
			return errors.New("a field is too long or contains control characters")
		}
	}
	return nil
}

func validHighlights(list []Highlight) error {
	if len(list) > 100 {
		return errors.New("too many highlighting rules")
	}
	for _, h := range list {
		if err := plainText(h.Pattern, 1000, false); err != nil {
			return err
		}
		switch h.Color {
		case "red", "yellow", "green", "cyan", "blue", "magenta":
		default:
			return fmt.Errorf("unknown colour %q", h.Color)
		}
	}
	return nil
}

func (s *SystemService) Commands(ctx context.Context) ([]Command, error) {
	out := []Command{}
	v, err := s.c.DB.Setting(ctx, "commands")
	if err != nil || v == "" {
		return out, err
	}
	err = json.Unmarshal([]byte(v), &out)
	return out, err
}

func checkCommands(list []Command) error {
	if len(list) > 200 {
		return errors.New("too many commands")
	}
	for i := range list {
		c := &list[i]
		c.Text = strings.ReplaceAll(c.Text, "\r\n", "\n")
		if err := errors.Join(plainText(c.Name, 64, false), plainText(c.Text, 8192, true)); err != nil {
			return err
		}
		if c.Folder = strings.TrimSpace(c.Folder); c.Folder != "" {
			if err := plainText(c.Folder, 64, false); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *SystemService) SaveCommands(ctx context.Context, list []Command) error {
	if err := checkCommands(list); err != nil {
		return err
	}
	if list == nil {
		list = []Command{}
	}
	b, _ := json.Marshal(list)
	if err := s.c.DB.SetSetting(ctx, "commands", string(b)); err != nil {
		return err
	}
	changed("commands")
	return nil
}
