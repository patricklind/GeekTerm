// Package sessions implements the hierarchical session store, setting
// inheritance and search.
package sessions

import (
	"errors"
	"fmt"
	"net"
	"regexp"
	"strings"
	"unicode"

	"github.com/geekterm/geekterm/internal/connection"
)

const (
	ProtocolSSH   = "ssh"
	ProtocolLocal = "local"
	// Telnet and raw TCP send everything, passwords included, in the clear.
	ProtocolTelnet = "telnet"
	ProtocolTCP    = "tcp"
)

// Plaintext reports whether a protocol has no encryption.
func Plaintext(protocol string) bool { return protocol == ProtocolTelnet || protocol == ProtocolTCP }

// Settings are the inheritable options. nil means "inherit".
type Settings struct {
	Username          *string `json:"username,omitempty"`
	Port              *int    `json:"port,omitempty"`
	CredentialID      *string `json:"credentialId,omitempty"`
	JumpHostID        *string `json:"jumpHostId,omitempty"`
	KeepaliveSec      *int    `json:"keepaliveSec,omitempty"`
	ConnectTimeoutSec *int    `json:"connectTimeoutSec,omitempty"`
	TermType          *string `json:"termType,omitempty"`
	LogEnabled        *bool   `json:"logEnabled,omitempty"`
	AgentForwarding   *bool   `json:"agentForwarding,omitempty"`

	// These are deliberately not inherited: weakening or giving up the
	// encryption and opening tunnels must be decided for each session.
	LegacyAlgorithms bool     `json:"legacyAlgorithms,omitempty"`
	AllowPlaintext   bool     `json:"allowPlaintext,omitempty"`
	Forwards         []string `json:"forwards,omitempty"`
}

type Folder struct {
	ID           string   `json:"id"`
	ParentID     string   `json:"parentId"`
	Name         string   `json:"name"`
	Settings     Settings `json:"settings"`
	SessionCount int      `json:"sessionCount"`
}

type Session struct {
	ID          string            `json:"id"`
	FolderID    string            `json:"folderId"`
	Name        string            `json:"name"`
	Protocol    string            `json:"protocol"`
	Host        string            `json:"host"`
	Description string            `json:"description"`
	Tags        []string          `json:"tags"`
	Meta        map[string]string `json:"meta"`
	Settings    Settings          `json:"settings"`
	Favorite    bool              `json:"favorite"`
}

// Item is the light row used by lists and search.
type Item struct {
	ID       string `json:"id"`
	FolderID string `json:"folderId"`
	Name     string `json:"name"`
	Host     string `json:"host"`
	Protocol string `json:"protocol"`
	Favorite bool   `json:"favorite"`
}

// Effective is a session's settings after inheritance. Origin maps the JSON
// field name to where the value came from: "session", a folder name, "default".
type Effective struct {
	Username          string            `json:"username"`
	Port              int               `json:"port"`
	CredentialID      string            `json:"credentialId"`
	JumpHostID        string            `json:"jumpHostId"`
	KeepaliveSec      int               `json:"keepaliveSec"`
	ConnectTimeoutSec int               `json:"connectTimeoutSec"`
	TermType          string            `json:"termType"`
	LogEnabled        bool              `json:"logEnabled"`
	AgentForwarding   bool              `json:"agentForwarding"`
	LegacyAlgorithms  bool              `json:"legacyAlgorithms"`
	Forwards          []string          `json:"forwards"`
	Origin            map[string]string `json:"origin"`
	// ProfileFirst is set when the credential profile was chosen closer to the
	// session than the user name, so a name in the profile wins.
	ProfileFirst bool `json:"-"`
}

type layer struct {
	name string
	s    Settings
}

func pick[T any](dst *T, origin map[string]string, key string, layers []layer, get func(*Settings) *T) {
	for i := range layers {
		if v := get(&layers[i].s); v != nil {
			*dst, origin[key] = *v, layers[i].name
			return
		}
	}
	origin[key] = "default"
}

// resolve applies layers in order, most specific first.
func resolve(layers []layer) Effective {
	e := Effective{Port: 22, KeepaliveSec: 30, ConnectTimeoutSec: 15, TermType: "xterm-256color", Origin: map[string]string{}}
	pick(&e.Username, e.Origin, "username", layers, func(s *Settings) *string { return s.Username })
	pick(&e.Port, e.Origin, "port", layers, func(s *Settings) *int { return s.Port })
	pick(&e.CredentialID, e.Origin, "credentialId", layers, func(s *Settings) *string { return s.CredentialID })
	pick(&e.JumpHostID, e.Origin, "jumpHostId", layers, func(s *Settings) *string { return s.JumpHostID })
	pick(&e.KeepaliveSec, e.Origin, "keepaliveSec", layers, func(s *Settings) *int { return s.KeepaliveSec })
	pick(&e.ConnectTimeoutSec, e.Origin, "connectTimeoutSec", layers, func(s *Settings) *int { return s.ConnectTimeoutSec })
	pick(&e.TermType, e.Origin, "termType", layers, func(s *Settings) *string { return s.TermType })
	pick(&e.LogEnabled, e.Origin, "logEnabled", layers, func(s *Settings) *bool { return s.LogEnabled })
	pick(&e.AgentForwarding, e.Origin, "agentForwarding", layers, func(s *Settings) *bool { return s.AgentForwarding })
	for i := range layers {
		if s := &layers[i].s; s.Username != nil || s.CredentialID != nil {
			e.ProfileFirst = s.Username == nil
			break
		}
	}
	return e
}

func cleanText(label, s string, max int) error {
	if len(s) > max {
		return fmt.Errorf("%s is too long", label)
	}
	for _, r := range s {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return fmt.Errorf("%s contains control characters", label)
		}
	}
	return nil
}

func (s *Settings) validate() error {
	if s.Username != nil {
		if err := cleanText("username", *s.Username, 256); err != nil {
			return err
		}
	}
	if s.Port != nil && (*s.Port < 1 || *s.Port > 65535) {
		return errors.New("port must be between 1 and 65535")
	}
	if s.KeepaliveSec != nil && (*s.KeepaliveSec < 0 || *s.KeepaliveSec > 3600) {
		return errors.New("keepalive must be between 0 and 3600 seconds")
	}
	if s.ConnectTimeoutSec != nil && (*s.ConnectTimeoutSec < 1 || *s.ConnectTimeoutSec > 600) {
		return errors.New("connect timeout must be between 1 and 600 seconds")
	}
	if s.TermType != nil {
		if err := cleanText("terminal type", *s.TermType, 64); err != nil {
			return err
		}
	}
	for _, f := range s.Forwards {
		if _, err := connection.ParseForward(f); err != nil {
			return err
		}
	}
	return nil
}

var ipZone = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// NormalizeHost trims whitespace and IPv6 brackets, and rejects values that
// cannot be a host name or address.
func NormalizeHost(h string) (string, error) {
	h = strings.TrimSpace(h)
	if strings.HasPrefix(h, "[") && strings.HasSuffix(h, "]") {
		h = h[1 : len(h)-1]
	}
	if h == "" {
		return "", errors.New("host is required")
	}
	if len(h) > 255 {
		return "", errors.New("host is too long")
	}
	// The zone names a network interface. It ends up in known_hosts, where a
	// comma or an asterisk would extend the entry to other hosts.
	if ip, zone, scoped := strings.Cut(h, "%"); net.ParseIP(ip) != nil && (!scoped || ipZone.MatchString(zone)) {
		return h, nil
	}
	if strings.HasPrefix(h, "-") {
		return "", errors.New("host must not start with a dash")
	}
	for _, r := range h {
		if !(unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("-._", r)) {
			return "", fmt.Errorf("host contains an invalid character: %q", r)
		}
	}
	return h, nil
}

func (s *Session) validate() error {
	s.Name = strings.TrimSpace(s.Name)
	switch s.Protocol {
	case ProtocolSSH, ProtocolTelnet, ProtocolTCP:
		h, err := NormalizeHost(s.Host)
		if err != nil {
			return err
		}
		s.Host = h
		if s.Protocol == ProtocolTCP && s.Settings.Port == nil {
			return errors.New("port is required for raw TCP")
		}
		if !Plaintext(s.Protocol) {
			s.Settings.AllowPlaintext = false
		}
	case ProtocolLocal:
		s.Host = ""
	default:
		return fmt.Errorf("unsupported protocol %q", s.Protocol)
	}
	if s.Name == "" {
		s.Name = s.Host
	}
	if s.Name == "" {
		return errors.New("name is required")
	}
	if err := cleanText("name", s.Name, 256); err != nil {
		return err
	}
	if err := cleanText("description", s.Description, 8192); err != nil {
		return err
	}
	if s.Tags == nil {
		s.Tags = []string{}
	}
	if s.Meta == nil {
		s.Meta = map[string]string{}
	}
	for _, t := range s.Tags {
		if err := cleanText("tag", t, 64); err != nil {
			return err
		}
	}
	for k, v := range s.Meta {
		if err := cleanText("field", k+v, 1024); err != nil {
			return err
		}
	}
	return s.Settings.validate()
}
