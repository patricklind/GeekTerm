package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// Scheme is a set of terminal colours that the user has made or imported.
type Scheme struct {
	ID         string   `json:"id"` // starts with "own-"
	Name       string   `json:"name"`
	Dark       bool     `json:"dark"`
	Background string   `json:"background"`
	Foreground string   `json:"foreground"`
	Cursor     string   `json:"cursor"`
	Selection  string   `json:"selection"`
	Colours    []string `json:"colours"` // the 16 of the terminal, bright ones last
}

const (
	maxSchemes    = 100
	maxSchemeFile = 1 << 20
)

var ownScheme = regexp.MustCompile(`^own-[a-z0-9]{8,28}$`)
var colour = regexp.MustCompile(`^#[0-9a-f]{6}$`)

func (x *Scheme) check() error {
	x.Name = strings.TrimSpace(x.Name)
	if err := plainText(x.Name, 64, false); err != nil {
		return err
	}
	if !ownScheme.MatchString(x.ID) {
		return errors.New("unknown colour scheme")
	}
	if len(x.Colours) != 16 {
		return errors.New("a colour scheme needs 16 colours")
	}
	for _, c := range append([]string{x.Background, x.Foreground, x.Cursor, x.Selection}, x.Colours...) {
		if !colour.MatchString(c) {
			return errors.New("a colour must be written as #rrggbb")
		}
	}
	return nil
}

func (s *SystemService) Schemes(ctx context.Context) ([]Scheme, error) {
	l, err := setting[Scheme](ctx, s.c, "schemes")
	return slices.DeleteFunc(l, func(x Scheme) bool { return x.check() != nil }), err
}

// SaveScheme adds a scheme, or replaces the one with the same id.
func (s *SystemService) SaveScheme(ctx context.Context, x Scheme) error {
	return s.addSchemes(ctx, x)
}

func (s *SystemService) addSchemes(ctx context.Context, add ...Scheme) error {
	s.c.desk.Lock()
	defer s.c.desk.Unlock()
	l, err := repair[Scheme](ctx, s.c, "schemes")
	if err != nil {
		return err
	}
	for _, x := range add {
		if err := x.check(); err != nil {
			return err
		}
		if i := slices.IndexFunc(l, func(y Scheme) bool { return y.ID == x.ID }); i >= 0 {
			l[i] = x
		} else {
			l = append(l, x)
		}
	}
	if len(l) > maxSchemes {
		return errors.New("too many colour schemes")
	}
	return s.put(ctx, "schemes", l)
}

// DeleteScheme removes a scheme. What used it gets the standard one.
func (s *SystemService) DeleteScheme(ctx context.Context, id string) error {
	s.c.desk.Lock()
	defer s.c.desk.Unlock()
	l, err := s.Schemes(ctx)
	if err != nil {
		return err
	}
	return s.put(ctx, "schemes", slices.DeleteFunc(l, func(x Scheme) bool { return x.ID == id }))
}

// ImportSchemes asks for files from other terminals and saves what is in
// them. It returns the names.
func (s *SystemService) ImportSchemes(ctx context.Context) ([]string, error) {
	home, _ := os.UserHomeDir()
	paths, err := dialogFor(ctx, application.Get().Dialog.OpenFile().CanChooseFiles(true).ShowHiddenFiles(true).SetDirectory(home)).PromptForMultipleSelection()
	if err != nil || len(paths) == 0 {
		return []string{}, err
	}
	return s.importSchemes(ctx, paths)
}

func (s *SystemService) importSchemes(ctx context.Context, paths []string) ([]string, error) {
	var all []Scheme
	for _, p := range paths {
		l, err := schemeFile(p)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Base(p), err)
		}
		if all = append(all, l...); len(all) > maxSchemes {
			return nil, errors.New("too many colour schemes")
		}
	}
	names := []string{}
	for i := range all {
		all[i].ID = "own-" + strings.ToLower(rand.Text())
		names = append(names, all[i].Name)
	}
	return names, s.addSchemes(ctx, all...)
}

func schemeFile(p string) ([]Scheme, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxSchemeFile+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxSchemeFile {
		return nil, errors.New("the file is too large")
	}
	name := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
	return readSchemes(b, name)
}

var errNoColours = errors.New("no colour scheme was found in the file")

// found gathers colours under our own names: background, foreground, cursor,
// selection and 0 to 15.
type found map[string]string

// readSchemes knows the property list of iTerm2, the JSON of Windows Terminal,
// and lines of names and colours as kitty, Ghostty and X resources have them.
func readSchemes(b []byte, name string) ([]Scheme, error) {
	b = bytes.TrimSpace(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")))
	var out []Scheme
	add := func(f found, name string) error {
		x, err := f.scheme(name)
		if err == nil {
			out = append(out, x)
		}
		return err
	}
	switch {
	case bytes.HasPrefix(b, []byte("<")):
		f, err := plistColours(b)
		if err != nil {
			return nil, err
		}
		return out, errors.Join(add(f, name))
	case bytes.HasPrefix(b, []byte("{")), bytes.HasPrefix(b, []byte("[")):
		b = plainJSON(b)
		var l []map[string]any
		var one map[string]any
		if json.Unmarshal(b, &one) == nil {
			l = append(l, one)
			if in, ok := one["schemes"].([]any); ok {
				l = nil
				for _, x := range in {
					if x, ok := x.(map[string]any); ok {
						l = append(l, x)
					}
				}
			}
		} else if err := json.Unmarshal(b, &l); err != nil {
			return nil, errNoColours
		}
		for _, x := range l {
			f, n := found{}, name
			for k, v := range x {
				v, _ := v.(string)
				if k == "name" && strings.TrimSpace(v) != "" {
					n = v
				} else if to := jsonNames[strings.ToLower(k)]; to != "" {
					f.set(to, v)
				}
			}
			_ = add(f, n) // one that is not whole does not spoil the others
			if len(out) > maxSchemes {
				return nil, errors.New("too many colour schemes")
			}
		}
	default:
		if err := add(lineColours(string(b)), name); err != nil {
			return nil, err
		}
	}
	if len(out) == 0 {
		return nil, errNoColours
	}
	return out, nil
}

// plainJSON blanks the comments and last commas that Windows Terminal allows.
func plainJSON(b []byte) []byte {
	b = bytes.Clone(b)
	comma := -1
	for i := 0; i < len(b); i++ {
		switch c := b[i]; {
		case c == '"':
			for i++; i < len(b) && b[i] != '"'; i++ {
				if b[i] == '\\' {
					i++
				}
			}
			comma = -1
		case c == '/' && i+1 < len(b) && (b[i+1] == '/' || b[i+1] == '*'):
			end, long := []byte("\n"), b[i+1] == '*'
			if long {
				end = []byte("*/")
			}
			n := bytes.Index(b[i+2:], end)
			if n < 0 {
				n = len(b)
			} else if n += i + 2; long {
				n += 2
			}
			for ; i < n; i++ {
				b[i] = ' '
			}
			i--
		case c == ',':
			comma = i
		case (c == '}' || c == ']') && comma >= 0:
			b[comma], comma = ' ', -1
		case c != ' ' && c != '\t' && c != '\r' && c != '\n':
			comma = -1
		}
	}
	return b
}

var jsonNames = func() map[string]string {
	m := map[string]string{"background": "background", "foreground": "foreground", "cursorcolor": "cursor", "selectionbackground": "selection"}
	for i, n := range []string{"black", "red", "green", "yellow", "blue", "purple", "cyan", "white"} {
		m[n], m["bright"+n] = strconv.Itoa(i), strconv.Itoa(i+8)
	}
	return m
}()

// set takes #rgb, #rrggbb, rrggbb and 0xrrggbb.
func (f found) set(name, v string) {
	v = strings.ToLower(strings.Trim(strings.TrimSpace(v), `"'`))
	v = strings.TrimPrefix(strings.TrimPrefix(v, "0x"), "#")
	if len(v) == 3 {
		v = string([]byte{v[0], v[0], v[1], v[1], v[2], v[2]})
	}
	if v = "#" + v; colour.MatchString(v) {
		f[name] = v
	}
}

func (f found) scheme(name string) (Scheme, error) {
	x := Scheme{Name: strings.TrimSpace(clip(name)), Background: f["background"], Foreground: f["foreground"], Cursor: f["cursor"], Selection: f["selection"]}
	if x.Background == "" || x.Foreground == "" {
		return x, errNoColours
	}
	if x.Name == "" {
		x.Name = "Import"
	}
	for i := range 16 {
		c := f[strconv.Itoa(i)]
		if c == "" && i >= 8 {
			c = f[strconv.Itoa(i-8)]
		}
		if c == "" {
			return x, errNoColours
		}
		x.Colours = append(x.Colours, c)
	}
	x.Dark = luminance(x.Background) < luminance(x.Foreground)
	if x.Cursor == "" {
		x.Cursor = x.Foreground
	}
	if x.Selection == "" {
		x.Selection = mix(x.Background, x.Foreground, 0.25)
	}
	return x, nil
}

// clip makes a name from a file fit for us.
func clip(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f || r >= 0x80 && r < 0xa0 {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, ""))
	if len(s) > 64 {
		s = strings.ToValidUTF8(s[:64], "") // without a letter cut in half
	}
	return s
}

func parts(c string) (out [3]float64) {
	for i := range out {
		n, _ := strconv.ParseUint(c[1+2*i:3+2*i], 16, 8)
		out[i] = float64(n) / 255
	}
	return
}

func luminance(c string) float64 {
	p := parts(c)
	for i, v := range p {
		if v <= 0.04045 {
			p[i] = v / 12.92
		} else {
			p[i] = math.Pow((v+0.055)/1.055, 2.4)
		}
	}
	return 0.2126*p[0] + 0.7152*p[1] + 0.0722*p[2]
}

func mix(a, b string, part float64) string {
	x, y := parts(a), parts(b)
	return hex(x[0]+(y[0]-x[0])*part, x[1]+(y[1]-x[1])*part, x[2]+(y[2]-x[2])*part)
}

func hex(r, g, b float64) string {
	n := func(v float64) int { return int(math.Round(min(1, max(0, v)) * 255)) }
	return fmt.Sprintf("#%02x%02x%02x", n(r), n(g), n(b))
}

var line = regexp.MustCompile(`^(?:[A-Za-z0-9_*?-]*[*.])?([A-Za-z_-]+)(\d*)\s*[:= \t]\s*(.+)$`)

func lineColours(s string) found {
	f := found{}
	for _, l := range strings.Split(s, "\n") {
		m := line.FindStringSubmatch(strings.TrimSpace(l))
		if m == nil {
			continue
		}
		name, n, v := strings.ToLower(m[1]), m[2], strings.TrimSpace(m[3])
		switch name {
		case "color", "palette":
			if name == "palette" { // palette = 0=#112233
				n, v, _ = strings.Cut(v, "=")
				n = strings.TrimSpace(n)
			}
			if i, err := strconv.Atoi(n); err == nil && i < 16 {
				f.set(strconv.Itoa(i), v)
			}
		case "background", "foreground":
			f.set(name, v)
		case "cursor", "cursor-color", "cursorcolor":
			f.set("cursor", v)
		case "selection_background", "selection-background":
			f.set("selection", v)
		}
	}
	return f
}

// plistColours reads the dictionaries of red, green and blue.
func plistColours(b []byte) (found, error) {
	names := map[string]string{"Background Color": "background", "Foreground Color": "foreground", "Cursor Color": "cursor", "Selection Color": "selection"}
	for i := range 16 {
		names[fmt.Sprintf("Ansi %d Color", i)] = strconv.Itoa(i)
	}
	f, d := found{}, xml.NewDecoder(bytes.NewReader(b))
	depth, outer, key := 0, "", ""
	var rgb map[string]float64
	for {
		t, err := d.Token()
		if err == io.EOF {
			return f, nil
		} else if err != nil {
			return nil, errNoColours
		}
		switch t := t.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "dict":
				if depth++; depth == 2 {
					outer, rgb = key, map[string]float64{}
				}
			case "key", "real", "integer":
				var v string
				if d.DecodeElement(&v, &t) != nil {
					return nil, errNoColours
				}
				if v = strings.TrimSpace(v); t.Name.Local == "key" {
					key = v
				} else if n, err := strconv.ParseFloat(v, 64); err == nil && depth == 2 {
					rgb[key] = n
				}
			}
		case xml.EndElement:
			if t.Name.Local != "dict" {
				continue
			}
			if to := names[outer]; depth == 2 && to != "" && len(rgb) >= 3 {
				f[to] = hex(rgb["Red Component"], rgb["Green Component"], rgb["Blue Component"])
			}
			depth--
		}
	}
}

// ExportScheme writes a scheme as JSON that this program and Windows Terminal
// can read. It returns the path, or "" when cancelled.
func (s *SystemService) ExportScheme(ctx context.Context, id string) (string, error) {
	l, err := s.Schemes(ctx)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(l, func(x Scheme) bool { return x.ID == id })
	if i < 0 {
		return "", errors.New("unknown colour scheme")
	}
	safe := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\:*?"<>|`, r) {
			return '-'
		}
		return r
	}, l[i].Name)
	p, err := application.Get().Dialog.SaveFile().SetFilename(safe + ".json").PromptForSingleSelection()
	if err != nil || p == "" {
		return "", err
	}
	return p, os.WriteFile(p, l[i].json(), 0o644)
}

func (x Scheme) json() []byte {
	m := map[string]string{"name": x.Name, "background": x.Background, "foreground": x.Foreground, "cursorColor": x.Cursor, "selectionBackground": x.Selection}
	for i, n := range []string{"black", "red", "green", "yellow", "blue", "purple", "cyan", "white"} {
		m[n], m["bright"+strings.ToUpper(n[:1])+n[1:]] = x.Colours[i], x.Colours[i+8]
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	return append(b, '\n')
}
