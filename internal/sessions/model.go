// Package sessions implements the hierarchical session store, setting
// inheritance and search.
package sessions

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/geekterm/geekterm/internal/charset"
	"github.com/geekterm/geekterm/internal/connection"
	"maps"
	"reflect"
)

const (
	ProtocolSSH   = "ssh"
	ProtocolLocal = "local"
	// Telnet and raw TCP send everything, passwords included, in the clear.
	ProtocolTelnet = "telnet"
	ProtocolTCP    = "tcp"
	// Telnet inside TLS.
	ProtocolTelnetTLS = "telnets"
	// Host is the name of the port.
	ProtocolSerial = "serial"
)

// Plaintext reports whether a protocol has no encryption.
func Plaintext(protocol string) bool { return protocol == ProtocolTelnet || protocol == ProtocolTCP }

// defaultPort is the port of a protocol when the session has none. A folder's
// port is meant for SSH, which has 0 here.
func defaultPort(protocol string) int {
	switch protocol {
	case ProtocolTelnet, ProtocolTCP:
		return 23
	case ProtocolTelnetTLS:
		return 992
	}
	return 0
}

// Settings are the inheritable options. nil means "inherit".
type Settings struct {
	Username     *string `json:"username,omitempty"`
	Port         *int    `json:"port,omitempty"`
	CredentialID *string `json:"credentialId,omitempty"`
	// Key is the only SSH key that is offered: a file, or one in an agent; see
	// connection.CheckKey. "" leaves it to the credential profile. A profile
	// that is chosen closer to the session counts instead of a key further out.
	Key               *string `json:"key,omitempty"`
	JumpHostID        *string `json:"jumpHostId,omitempty"`
	KeepaliveSec      *int    `json:"keepaliveSec,omitempty"`
	ConnectTimeoutSec *int    `json:"connectTimeoutSec,omitempty"`
	TermType          *string `json:"termType,omitempty"`
	LogEnabled        *bool   `json:"logEnabled,omitempty"`
	AgentForwarding   *bool   `json:"agentForwarding,omitempty"`
	// Proxy is an address, "" for none, or names one of the saved proxies; see
	// ProxyRef. The login is inherited together with it, never alone: it must
	// not reach another proxy. A saved proxy has its own.
	Proxy             *string `json:"proxy,omitempty"`
	ProxyCredentialID *string `json:"proxyCredentialId,omitempty"`

	// The log. The texts may hold {name}, {host}, {date} and so on; see Fill.
	LogName   *string `json:"logName,omitempty"`
	LogAppend *bool   `json:"logAppend,omitempty"` // continue in a file that exists
	LogDaily  *bool   `json:"logDaily,omitempty"`  // a new file at midnight
	LogLine   *string `json:"logLine,omitempty"`   // before each line
	LogHeader *string `json:"logHeader,omitempty"`
	LogFooter *string `json:"logFooter,omitempty"`

	// How fast text is pasted. PastePrompt holds the characters a prompt may
	// end with; the next line waits for one of them.
	CharDelayMs *int    `json:"charDelayMs,omitempty"`
	LineDelayMs *int    `json:"lineDelayMs,omitempty"`
	PastePrompt *string `json:"pastePrompt,omitempty"`

	// Sent when nothing has been typed for a while; see Keys.
	AntiIdleSec  *int    `json:"antiIdleSec,omitempty"`
	AntiIdleText *string `json:"antiIdleText,omitempty"`

	// The kind of equipment, and a command of the user's own that shows its
	// configuration; see the package configs.
	DeviceKind    *string `json:"deviceKind,omitempty"`
	ConfigCommand *string `json:"configCommand,omitempty"`
	// NoPager sends the command of the equipment that shows long output without
	// pauses, when its first prompt comes.
	NoPager *bool `json:"noPager,omitempty"`

	// Maps are what keys do in its terminals. Those of a folder and of the
	// program count for the keys that are not here.
	Maps []Key `json:"maps,omitempty"`

	// Scheme is the colours of its terminals, "" for those of the settings.
	Scheme *string `json:"scheme,omitempty"`

	// Charset is what the equipment writes in, "" for UTF-8; see the package
	// charset.
	Charset *string `json:"charset,omitempty"`
	// Columns is the width of the terminal, 0 to follow the window.
	Columns *int `json:"columns,omitempty"`

	// Production marks equipment where a mistake is felt by others. Its
	// terminals have a frame, and tell when the prompt has another name.
	Production *bool `json:"production,omitempty"`

	// Per-terminal presentation and interaction preferences. Nil inherits from
	// the containing folder and then the user's global terminal preferences.
	FontFamily    *string  `json:"fontFamily,omitempty"`
	FontSize      *int     `json:"fontSize,omitempty"`
	Scrollback    *int     `json:"scrollback,omitempty"`
	ScreenReader  *bool    `json:"screenReader,omitempty"`
	LineHeight    *float64 `json:"lineHeight,omitempty"`
	LetterSpacing *int     `json:"letterSpacing,omitempty"`
	CursorStyle   *string  `json:"cursorStyle,omitempty"`
	CursorBlink   *bool    `json:"cursorBlink,omitempty"`
	BoldBright    *bool    `json:"boldBright,omitempty"`
	Contrast      *float64 `json:"contrast,omitempty"`
	Bell          *string  `json:"bell,omitempty"`
	Activity      *bool    `json:"activity,omitempty"`
	ScrollSpeed   *int     `json:"scrollSpeed,omitempty"`
	FastScroll    *int     `json:"fastScroll,omitempty"`
	TypeScrolls   *bool    `json:"typeScrolls,omitempty"`
	KeepErased    *bool    `json:"keepErased,omitempty"`
	Separators    *string  `json:"separators,omitempty"`
	RightClick    *string  `json:"rightClick,omitempty"`
	MiddlePaste   *bool    `json:"middlePaste,omitempty"`
	ConfirmPaste  *bool    `json:"confirmPaste,omitempty"`
	CopySelect    *bool    `json:"copySelect,omitempty"`
	LinkClick     *bool    `json:"linkClick,omitempty"`
	ForceSelect   *bool    `json:"forceSelect,omitempty"`
	Reconnect     *bool    `json:"reconnect,omitempty"`
	Retries       *int     `json:"retries,omitempty"`
	OptionMeta    *bool    `json:"optionMeta,omitempty"`

	// These are deliberately not inherited: weakening or giving up the
	// encryption, opening tunnels and running a program on this computer
	// must be decided for each session.
	LegacyAlgorithms bool     `json:"legacyAlgorithms,omitempty"`
	AllowPlaintext   bool     `json:"allowPlaintext,omitempty"`
	Forwards         []string `json:"forwards,omitempty"`
	ProxyCommand     string   `json:"proxyCommand,omitempty"`

	RemoteCommand string `json:"remoteCommand,omitempty"` // SSH: instead of a shell

	LoginSteps []LoginStep `json:"loginSteps,omitempty"` // answered after connecting

	Serial *connection.Serial `json:"serial,omitempty"` // this session's port only

	// PromptNames are what the equipment of this session calls itself in its
	// prompt, where that is not the name of the session; see KnowPrompt.
	PromptNames []string `json:"promptNames,omitempty"`

	unknown map[string]json.RawMessage // of a newer version
}

// settingNames are the names that this version knows.
var settingNames = func() (names []string) {
	for f := range reflect.TypeFor[Settings]().Fields() {
		if name, _, _ := strings.Cut(f.Tag.Get("json"), ","); f.IsExported() && name != "" {
			names = append(names, name)
		}
	}
	return
}()

// UnmarshalJSON keeps fields written by a newer version so ordinary session
// edits in this version do not silently erase settings it does not understand.
func (s *Settings) UnmarshalJSON(data []byte) error {
	type plain Settings
	var decoded plain
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	// A known name in other letters is read into its field too. Kept here as
	// well, it would bring back what is taken away later, such as a command
	// that is not accepted from other computers.
	maps.DeleteFunc(raw, func(key string, _ json.RawMessage) bool {
		return slices.ContainsFunc(settingNames, func(name string) bool { return strings.EqualFold(name, key) })
	})
	*s = Settings(decoded)
	if len(raw) != 0 {
		s.unknown = raw
	}
	return nil
}

// MarshalJSON writes supported fields and carries unknown fields through.
// Known fields win if a caller has since set one of the same names.
func (s Settings) MarshalJSON() ([]byte, error) {
	type plain Settings
	encoded, err := json.Marshal(plain(s))
	if err != nil || len(s.unknown) == 0 {
		return encoded, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &fields); err != nil {
		return nil, err
	}
	for key, value := range s.unknown {
		if _, present := fields[key]; !present {
			fields[key] = value
		}
	}
	return json.Marshal(fields)
}

// HasTerminalSettings tells whether something is chosen that a version before
// the terminal settings would lose.
func (s Settings) HasTerminalSettings() bool {
	var none Settings
	return none.PreserveTerminalSettingsFrom(s)
}

// PreserveTerminalSettingsFrom carries newer terminal preferences, and the mark
// for production, through a session record written by a client that does not know
// those fields.
func (s *Settings) PreserveTerminalSettingsFrom(previous Settings) bool {
	changed := false
	if s.FontFamily == nil && previous.FontFamily != nil {
		s.FontFamily, changed = previous.FontFamily, true
	}
	if s.FontSize == nil && previous.FontSize != nil {
		s.FontSize, changed = previous.FontSize, true
	}
	if s.Scrollback == nil && previous.Scrollback != nil {
		s.Scrollback, changed = previous.Scrollback, true
	}
	if s.ScreenReader == nil && previous.ScreenReader != nil {
		s.ScreenReader, changed = previous.ScreenReader, true
	}
	if s.LineHeight == nil && previous.LineHeight != nil {
		s.LineHeight, changed = previous.LineHeight, true
	}
	if s.LetterSpacing == nil && previous.LetterSpacing != nil {
		s.LetterSpacing, changed = previous.LetterSpacing, true
	}
	if s.CursorStyle == nil && previous.CursorStyle != nil {
		s.CursorStyle, changed = previous.CursorStyle, true
	}
	if s.CursorBlink == nil && previous.CursorBlink != nil {
		s.CursorBlink, changed = previous.CursorBlink, true
	}
	if s.BoldBright == nil && previous.BoldBright != nil {
		s.BoldBright, changed = previous.BoldBright, true
	}
	if s.Contrast == nil && previous.Contrast != nil {
		s.Contrast, changed = previous.Contrast, true
	}
	if s.Bell == nil && previous.Bell != nil {
		s.Bell, changed = previous.Bell, true
	}
	if s.Activity == nil && previous.Activity != nil {
		s.Activity, changed = previous.Activity, true
	}
	if s.ScrollSpeed == nil && previous.ScrollSpeed != nil {
		s.ScrollSpeed, changed = previous.ScrollSpeed, true
	}
	if s.FastScroll == nil && previous.FastScroll != nil {
		s.FastScroll, changed = previous.FastScroll, true
	}
	if s.TypeScrolls == nil && previous.TypeScrolls != nil {
		s.TypeScrolls, changed = previous.TypeScrolls, true
	}
	if s.KeepErased == nil && previous.KeepErased != nil {
		s.KeepErased, changed = previous.KeepErased, true
	}
	if s.Separators == nil && previous.Separators != nil {
		s.Separators, changed = previous.Separators, true
	}
	if s.RightClick == nil && previous.RightClick != nil {
		s.RightClick, changed = previous.RightClick, true
	}
	if s.MiddlePaste == nil && previous.MiddlePaste != nil {
		s.MiddlePaste, changed = previous.MiddlePaste, true
	}
	if s.ConfirmPaste == nil && previous.ConfirmPaste != nil {
		s.ConfirmPaste, changed = previous.ConfirmPaste, true
	}
	if s.CopySelect == nil && previous.CopySelect != nil {
		s.CopySelect, changed = previous.CopySelect, true
	}
	if s.LinkClick == nil && previous.LinkClick != nil {
		s.LinkClick, changed = previous.LinkClick, true
	}
	if s.ForceSelect == nil && previous.ForceSelect != nil {
		s.ForceSelect, changed = previous.ForceSelect, true
	}
	if s.Reconnect == nil && previous.Reconnect != nil {
		s.Reconnect, changed = previous.Reconnect, true
	}
	if s.Retries == nil && previous.Retries != nil {
		s.Retries, changed = previous.Retries, true
	}
	if s.OptionMeta == nil && previous.OptionMeta != nil {
		s.OptionMeta, changed = previous.OptionMeta, true
	}
	if s.Production == nil && previous.Production != nil {
		s.Production, changed = previous.Production, true
	}
	if len(previous.unknown) != 0 {
		if s.unknown == nil {
			s.unknown = make(map[string]json.RawMessage, len(previous.unknown))
		}
		for key, value := range previous.unknown {
			if _, present := s.unknown[key]; !present {
				s.unknown[key] = value
				changed = true
			}
		}
	}
	return changed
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

// InventoryField is the field of a session that says which device in NetBox or
// LibreNMS it is. It never comes from a file, and is not put in one.
const InventoryField = "netbox"

// Effective is a session's settings after inheritance. Origin maps the JSON
// field name to where the value came from: "session", a folder name, "default".
type Effective struct {
	Username          string            `json:"username"`
	Port              int               `json:"port"`
	CredentialID      string            `json:"credentialId"`
	Key               string            `json:"key"`
	JumpHostID        string            `json:"jumpHostId"`
	KeepaliveSec      int               `json:"keepaliveSec"`
	ConnectTimeoutSec int               `json:"connectTimeoutSec"`
	TermType          string            `json:"termType"`
	LogEnabled        bool              `json:"logEnabled"`
	AgentForwarding   bool              `json:"agentForwarding"`
	Proxy             string            `json:"proxy"`
	ProxyCredentialID string            `json:"proxyCredentialId"`
	ProxyCommand      string            `json:"proxyCommand"`
	LegacyAlgorithms  bool              `json:"legacyAlgorithms"`
	Forwards          []string          `json:"forwards"`
	LogName           string            `json:"logName"`
	LogAppend         bool              `json:"logAppend"`
	LogDaily          bool              `json:"logDaily"`
	LogLine           string            `json:"logLine"`
	LogHeader         string            `json:"logHeader"`
	LogFooter         string            `json:"logFooter"`
	CharDelayMs       int               `json:"charDelayMs"`
	LineDelayMs       int               `json:"lineDelayMs"`
	PastePrompt       string            `json:"pastePrompt"`
	AntiIdleSec       int               `json:"antiIdleSec"`
	AntiIdleText      string            `json:"antiIdleText"`
	DeviceKind        string            `json:"deviceKind"`
	ConfigCommand     string            `json:"configCommand"`
	NoPager           bool              `json:"noPager"`
	Maps              []Key             `json:"maps"`
	Scheme            string            `json:"scheme"`
	Charset           string            `json:"charset"`
	Columns           int               `json:"columns"`
	Production        bool              `json:"production"`
	FontFamily        string            `json:"fontFamily"`
	FontSize          int               `json:"fontSize"`
	Scrollback        int               `json:"scrollback"`
	ScreenReader      bool              `json:"screenReader"`
	LineHeight        float64           `json:"lineHeight"`
	LetterSpacing     int               `json:"letterSpacing"`
	CursorStyle       string            `json:"cursorStyle"`
	CursorBlink       bool              `json:"cursorBlink"`
	BoldBright        bool              `json:"boldBright"`
	Contrast          float64           `json:"contrast"`
	Bell              string            `json:"bell"`
	Activity          bool              `json:"activity"`
	ScrollSpeed       int               `json:"scrollSpeed"`
	FastScroll        int               `json:"fastScroll"`
	TypeScrolls       bool              `json:"typeScrolls"`
	KeepErased        bool              `json:"keepErased"`
	Separators        string            `json:"separators"`
	RightClick        string            `json:"rightClick"`
	MiddlePaste       bool              `json:"middlePaste"`
	ConfirmPaste      bool              `json:"confirmPaste"`
	CopySelect        bool              `json:"copySelect"`
	LinkClick         bool              `json:"linkClick"`
	ForceSelect       bool              `json:"forceSelect"`
	Reconnect         bool              `json:"reconnect"`
	Retries           int               `json:"retries"`
	OptionMeta        bool              `json:"optionMeta"`
	RemoteCommand     string            `json:"remoteCommand"`
	LoginSteps        []LoginStep       `json:"loginSteps"`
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
	e := Effective{Port: 22, KeepaliveSec: 30, ConnectTimeoutSec: 15, TermType: "xterm-256color", LogName: "{name}_{date}_{time}", AntiIdleText: `\r`, Origin: map[string]string{}}
	pick(&e.Username, e.Origin, "username", layers, func(s *Settings) *string { return s.Username })
	pick(&e.Port, e.Origin, "port", layers, func(s *Settings) *int { return s.Port })
	pick(&e.CredentialID, e.Origin, "credentialId", layers, func(s *Settings) *string { return s.CredentialID })
	pick(&e.JumpHostID, e.Origin, "jumpHostId", layers, func(s *Settings) *string { return s.JumpHostID })
	pick(&e.KeepaliveSec, e.Origin, "keepaliveSec", layers, func(s *Settings) *int { return s.KeepaliveSec })
	pick(&e.ConnectTimeoutSec, e.Origin, "connectTimeoutSec", layers, func(s *Settings) *int { return s.ConnectTimeoutSec })
	pick(&e.TermType, e.Origin, "termType", layers, func(s *Settings) *string { return s.TermType })
	pick(&e.LogEnabled, e.Origin, "logEnabled", layers, func(s *Settings) *bool { return s.LogEnabled })
	pick(&e.AgentForwarding, e.Origin, "agentForwarding", layers, func(s *Settings) *bool { return s.AgentForwarding })
	pick(&e.LogName, e.Origin, "logName", layers, func(s *Settings) *string { return s.LogName })
	pick(&e.LogAppend, e.Origin, "logAppend", layers, func(s *Settings) *bool { return s.LogAppend })
	pick(&e.LogDaily, e.Origin, "logDaily", layers, func(s *Settings) *bool { return s.LogDaily })
	pick(&e.LogLine, e.Origin, "logLine", layers, func(s *Settings) *string { return s.LogLine })
	pick(&e.LogHeader, e.Origin, "logHeader", layers, func(s *Settings) *string { return s.LogHeader })
	pick(&e.LogFooter, e.Origin, "logFooter", layers, func(s *Settings) *string { return s.LogFooter })
	pick(&e.CharDelayMs, e.Origin, "charDelayMs", layers, func(s *Settings) *int { return s.CharDelayMs })
	pick(&e.LineDelayMs, e.Origin, "lineDelayMs", layers, func(s *Settings) *int { return s.LineDelayMs })
	pick(&e.PastePrompt, e.Origin, "pastePrompt", layers, func(s *Settings) *string { return s.PastePrompt })
	pick(&e.AntiIdleSec, e.Origin, "antiIdleSec", layers, func(s *Settings) *int { return s.AntiIdleSec })
	pick(&e.AntiIdleText, e.Origin, "antiIdleText", layers, func(s *Settings) *string { return s.AntiIdleText })
	pick(&e.DeviceKind, e.Origin, "deviceKind", layers, func(s *Settings) *string { return s.DeviceKind })
	pick(&e.ConfigCommand, e.Origin, "configCommand", layers, func(s *Settings) *string { return s.ConfigCommand })
	pick(&e.NoPager, e.Origin, "noPager", layers, func(s *Settings) *bool { return s.NoPager })
	e.Maps = []Key{}
	for i := range layers {
		for _, k := range layers[i].s.Maps {
			if !slices.ContainsFunc(e.Maps, func(x Key) bool { return x.Key == k.Key }) {
				e.Maps = append(e.Maps, k)
			}
		}
	}
	pick(&e.Scheme, e.Origin, "scheme", layers, func(s *Settings) *string { return s.Scheme })
	pick(&e.Columns, e.Origin, "columns", layers, func(s *Settings) *int { return s.Columns })
	pick(&e.Production, e.Origin, "production", layers, func(s *Settings) *bool { return s.Production })
	pick(&e.Charset, e.Origin, "charset", layers, func(s *Settings) *string { return s.Charset })
	pick(&e.FontFamily, e.Origin, "fontFamily", layers, func(s *Settings) *string { return s.FontFamily })
	pick(&e.FontSize, e.Origin, "fontSize", layers, func(s *Settings) *int { return s.FontSize })
	pick(&e.Scrollback, e.Origin, "scrollback", layers, func(s *Settings) *int { return s.Scrollback })
	pick(&e.ScreenReader, e.Origin, "screenReader", layers, func(s *Settings) *bool { return s.ScreenReader })
	pick(&e.LineHeight, e.Origin, "lineHeight", layers, func(s *Settings) *float64 { return s.LineHeight })
	pick(&e.LetterSpacing, e.Origin, "letterSpacing", layers, func(s *Settings) *int { return s.LetterSpacing })
	pick(&e.CursorStyle, e.Origin, "cursorStyle", layers, func(s *Settings) *string { return s.CursorStyle })
	pick(&e.CursorBlink, e.Origin, "cursorBlink", layers, func(s *Settings) *bool { return s.CursorBlink })
	pick(&e.BoldBright, e.Origin, "boldBright", layers, func(s *Settings) *bool { return s.BoldBright })
	pick(&e.Contrast, e.Origin, "contrast", layers, func(s *Settings) *float64 { return s.Contrast })
	pick(&e.Bell, e.Origin, "bell", layers, func(s *Settings) *string { return s.Bell })
	pick(&e.Activity, e.Origin, "activity", layers, func(s *Settings) *bool { return s.Activity })
	pick(&e.ScrollSpeed, e.Origin, "scrollSpeed", layers, func(s *Settings) *int { return s.ScrollSpeed })
	pick(&e.FastScroll, e.Origin, "fastScroll", layers, func(s *Settings) *int { return s.FastScroll })
	pick(&e.TypeScrolls, e.Origin, "typeScrolls", layers, func(s *Settings) *bool { return s.TypeScrolls })
	pick(&e.KeepErased, e.Origin, "keepErased", layers, func(s *Settings) *bool { return s.KeepErased })
	pick(&e.Separators, e.Origin, "separators", layers, func(s *Settings) *string { return s.Separators })
	pick(&e.RightClick, e.Origin, "rightClick", layers, func(s *Settings) *string { return s.RightClick })
	pick(&e.MiddlePaste, e.Origin, "middlePaste", layers, func(s *Settings) *bool { return s.MiddlePaste })
	pick(&e.ConfirmPaste, e.Origin, "confirmPaste", layers, func(s *Settings) *bool { return s.ConfirmPaste })
	pick(&e.CopySelect, e.Origin, "copySelect", layers, func(s *Settings) *bool { return s.CopySelect })
	pick(&e.LinkClick, e.Origin, "linkClick", layers, func(s *Settings) *bool { return s.LinkClick })
	pick(&e.ForceSelect, e.Origin, "forceSelect", layers, func(s *Settings) *bool { return s.ForceSelect })
	pick(&e.Reconnect, e.Origin, "reconnect", layers, func(s *Settings) *bool { return s.Reconnect })
	pick(&e.Retries, e.Origin, "retries", layers, func(s *Settings) *int { return s.Retries })
	pick(&e.OptionMeta, e.Origin, "optionMeta", layers, func(s *Settings) *bool { return s.OptionMeta })
	pick(&e.Proxy, e.Origin, "proxy", layers, func(s *Settings) *string { return s.Proxy })
	for i := range layers {
		if s := &layers[i].s; s.Proxy != nil {
			if s.ProxyCredentialID != nil {
				e.ProxyCredentialID = *s.ProxyCredentialID
			}
			break
		}
	}
	e.Origin["key"] = "default"
	for i := range layers {
		s := &layers[i].s
		if s.Key != nil {
			e.Key, e.Origin["key"] = *s.Key, layers[i].name
		}
		if s.Key != nil || s.CredentialID != nil {
			break
		}
	}
	for i := range layers {
		if s := &layers[i].s; s.Username != nil || s.CredentialID != nil {
			e.ProfileFirst = s.Username == nil
			break
		}
	}
	return e
}

// Common keeps what may be chosen for all sessions at once.
func (s Settings) Common() Settings {
	return Settings{Username: s.Username, KeepaliveSec: s.KeepaliveSec, ConnectTimeoutSec: s.ConnectTimeoutSec, TermType: s.TermType,
		LogEnabled: s.LogEnabled, LogName: s.LogName, LogAppend: s.LogAppend, LogDaily: s.LogDaily, LogLine: s.LogLine, AntiIdleSec: s.AntiIdleSec,
		FontFamily: s.FontFamily, FontSize: s.FontSize, Scrollback: s.Scrollback, ScreenReader: s.ScreenReader, LineHeight: s.LineHeight,
		LetterSpacing: s.LetterSpacing, CursorStyle: s.CursorStyle, CursorBlink: s.CursorBlink, BoldBright: s.BoldBright, Contrast: s.Contrast,
		Bell: s.Bell, Activity: s.Activity, ScrollSpeed: s.ScrollSpeed, FastScroll: s.FastScroll, TypeScrolls: s.TypeScrolls,
		KeepErased: s.KeepErased, Separators: s.Separators, RightClick: s.RightClick, MiddlePaste: s.MiddlePaste,
		ConfirmPaste: s.ConfirmPaste, CopySelect: s.CopySelect, LinkClick: s.LinkClick, ForceSelect: s.ForceSelect,
		Reconnect: s.Reconnect, Retries: s.Retries, OptionMeta: s.OptionMeta, unknown: s.unknown}
}

func (s *Settings) Check() error { return s.validate() }

var schemeName = regexp.MustCompile(`^[a-z0-9-]{0,32}$`)
var fontName = regexp.MustCompile(`^[\p{L}\p{N} ._-]{0,64}$`)

var promptName = regexp.MustCompile(`^[A-Za-z0-9][\w.-]{0,63}$`)

const maxPromptNames = 10

// A kind that a newer version knows is kept, and looked for when it is used.
var deviceKind = regexp.MustCompile(`^[a-z0-9]{0,16}$`)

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
	if s.Key != nil && *s.Key != "" {
		if err := connection.CheckKey(*s.Key); err != nil {
			return err
		}
	}
	saved := false
	if s.Proxy != nil && *s.Proxy != "" {
		if _, saved = SavedProxy(*s.Proxy); !saved {
			if _, err := connection.ParseProxy(*s.Proxy); err != nil {
				return err
			}
		}
	}
	if s.Proxy == nil || *s.Proxy == "" || saved {
		s.ProxyCredentialID = nil
	}
	if s.ProxyCommand != "" {
		if err := cleanText("proxy command", s.ProxyCommand, 2048); err != nil {
			return err
		}
		if _, err := connection.ParseCommand(s.ProxyCommand, "h", "1", "r"); err != nil {
			return err
		}
		if s.Proxy != nil && *s.Proxy != "" {
			return errors.New("choose either a proxy or a proxy command")
		}
	}
	for _, x := range []struct {
		what string
		v    *string
	}{{"log file name", s.LogName}, {"log text", s.LogLine}, {"log text", s.LogHeader}, {"log text", s.LogFooter}, {"prompt", s.PastePrompt}} {
		if x.v != nil {
			if err := cleanText(x.what, *x.v, 256); err != nil {
				return err
			}
		}
	}
	if s.DeviceKind != nil && !deviceKind.MatchString(*s.DeviceKind) {
		return errors.New("unknown kind of equipment")
	}
	if s.Scheme != nil && !schemeName.MatchString(*s.Scheme) {
		return errors.New("unknown colours")
	}
	if s.Columns != nil && *s.Columns != 0 && (*s.Columns < 20 || *s.Columns > 500) {
		return errors.New("the number of columns must be 20 to 500, or 0 to follow the window")
	}
	if len(s.PromptNames) > maxPromptNames || slices.ContainsFunc(s.PromptNames, func(n string) bool { return !promptName.MatchString(n) }) {
		return errors.New("invalid name in the prompt")
	}
	if s.Charset != nil && !charset.Known(*s.Charset) {
		return errors.New("unknown character set")
	}
	if s.FontFamily != nil {
		if !fontName.MatchString(*s.FontFamily) {
			return errors.New("invalid font name")
		}
	}
	if s.FontSize != nil && (*s.FontSize < 6 || *s.FontSize > 72) {
		return errors.New("font size must be between 6 and 72")
	}
	if s.Scrollback != nil && (*s.Scrollback < 0 || *s.Scrollback > 1_000_000) {
		return errors.New("scrollback must be between 0 and 1,000,000 lines")
	}
	if s.LineHeight != nil && (*s.LineHeight < 1 || *s.LineHeight > 2) {
		return errors.New("line height must be between 1 and 2")
	}
	if s.LetterSpacing != nil && (*s.LetterSpacing < 0 || *s.LetterSpacing > 10) {
		return errors.New("letter spacing must be between 0 and 10")
	}
	if s.CursorStyle != nil && *s.CursorStyle != "block" && *s.CursorStyle != "bar" && *s.CursorStyle != "underline" {
		return errors.New("unknown cursor")
	}
	if s.Contrast != nil && (*s.Contrast < 1 || *s.Contrast > 21) {
		return errors.New("contrast must be between 1 and 21")
	}
	if s.Bell != nil && *s.Bell != "off" && *s.Bell != "mark" && *s.Bell != "sound" {
		return errors.New("unknown choice for the bell")
	}
	if s.ScrollSpeed != nil && (*s.ScrollSpeed < 1 || *s.ScrollSpeed > 10) {
		return errors.New("scroll speed must be between 1 and 10")
	}
	if s.FastScroll != nil && (*s.FastScroll < 1 || *s.FastScroll > 50) {
		return errors.New("fast scroll speed must be between 1 and 50")
	}
	if s.Separators != nil && (len(*s.Separators) > 64 || strings.ContainsFunc(*s.Separators, unicode.IsControl)) {
		return errors.New("invalid characters between words")
	}
	if s.RightClick != nil && *s.RightClick != "menu" && *s.RightClick != "paste" {
		return errors.New("unknown choice for the right mouse button")
	}
	if s.Retries != nil && (*s.Retries < 1 || *s.Retries > 1000) {
		return errors.New("attempts must be between 1 and 1000")
	}
	if err := CheckKeys(s.Maps); err != nil {
		return err
	}
	if s.ConfigCommand != nil {
		if err := cleanText("command", *s.ConfigCommand, 256); err != nil {
			return err
		}
		if strings.ContainsAny(*s.ConfigCommand, "\n\t") {
			return errors.New("the command must be one line")
		}
	}
	for _, x := range []struct {
		v   *int
		max int
	}{{s.CharDelayMs, 1000}, {s.LineDelayMs, 60_000}} {
		if x.v != nil && (*x.v < 0 || *x.v > x.max) {
			return errors.New("the delay is too long")
		}
	}
	if s.AntiIdleSec != nil && *s.AntiIdleSec != 0 && (*s.AntiIdleSec < 5 || *s.AntiIdleSec > 86400) {
		return errors.New("anti-idle must be 0 or between 5 and 86400 seconds")
	}
	if s.AntiIdleText != nil {
		if len(*s.AntiIdleText) > 256 {
			return errors.New("the anti-idle text is too long")
		}
		if _, err := Keys(*s.AntiIdleText); err != nil {
			return err
		}
	}
	if err := cleanText("command", s.RemoteCommand, 4096); err != nil {
		return err
	}
	if len(s.LoginSteps) > maxLoginSteps {
		return errors.New("there can be at most 20 login steps")
	}
	for i := range s.LoginSteps {
		if err := s.LoginSteps[i].validate(); err != nil {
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

// console keeps the settings that do not need a network.
func (s *Settings) console() Settings {
	return Settings{LogEnabled: s.LogEnabled, LogName: s.LogName, LogAppend: s.LogAppend, LogDaily: s.LogDaily, LogLine: s.LogLine, LogHeader: s.LogHeader, LogFooter: s.LogFooter,
		CharDelayMs: s.CharDelayMs, LineDelayMs: s.LineDelayMs, PastePrompt: s.PastePrompt, AntiIdleSec: s.AntiIdleSec, AntiIdleText: s.AntiIdleText,
		DeviceKind: s.DeviceKind, ConfigCommand: s.ConfigCommand, NoPager: s.NoPager, Maps: s.Maps, Charset: s.Charset, Columns: s.Columns,
		Production: s.Production, PromptNames: s.PromptNames,
		Scheme: s.Scheme, FontFamily: s.FontFamily, FontSize: s.FontSize, Scrollback: s.Scrollback, ScreenReader: s.ScreenReader, LineHeight: s.LineHeight, LetterSpacing: s.LetterSpacing,
		CursorStyle: s.CursorStyle, CursorBlink: s.CursorBlink, BoldBright: s.BoldBright, Contrast: s.Contrast, Bell: s.Bell, Activity: s.Activity,
		ScrollSpeed: s.ScrollSpeed, FastScroll: s.FastScroll, TypeScrolls: s.TypeScrolls, KeepErased: s.KeepErased, Separators: s.Separators,
		RightClick: s.RightClick, MiddlePaste: s.MiddlePaste, ConfirmPaste: s.ConfirmPaste, CopySelect: s.CopySelect, LinkClick: s.LinkClick, ForceSelect: s.ForceSelect,
		Reconnect: s.Reconnect, Retries: s.Retries, OptionMeta: s.OptionMeta}
}

var variable = regexp.MustCompile(`\{[a-z]+\}`)

// Fill puts values into a text with {names}. Unknown names stay as they are.
func Fill(text string, values map[string]string) string {
	return variable.ReplaceAllStringFunc(text, func(m string) string {
		if v, ok := values[m[1:len(m)-1]]; ok {
			return v
		}
		return m
	})
}

// Keys turns \r, \n, \t, \e, \\ and \x00 in a text into what they stand for.
func Keys(text string) ([]byte, error) {
	bad := errors.New(`only \r, \n, \t, \e, \\ and \x with two digits can follow a backslash`)
	var out []byte
	for i := 0; i < len(text); i++ {
		if text[i] != '\\' {
			out = append(out, text[i])
			continue
		}
		if i++; i == len(text) {
			return nil, bad
		}
		switch text[i] {
		case 'r':
			out = append(out, '\r')
		case 'n':
			out = append(out, '\n')
		case 't':
			out = append(out, '\t')
		case 'e':
			out = append(out, 27)
		case '\\':
			out = append(out, '\\')
		case 'x':
			if i+3 > len(text) {
				return nil, bad
			}
			n, err := strconv.ParseUint(text[i+1:i+3], 16, 8)
			if err != nil {
				return nil, bad
			}
			out, i = append(out, byte(n)), i+2
		default:
			return nil, bad
		}
	}
	return out, nil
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

// Check tidies a session and reports whether it can be saved.
func (s *Session) Check() error { return s.validate() }

func (s *Session) validate() error {
	s.Name = strings.TrimSpace(s.Name)
	switch s.Protocol {
	case ProtocolSSH, ProtocolTelnet, ProtocolTCP, ProtocolTelnetTLS:
		h, err := NormalizeHost(s.Host)
		if err != nil {
			return err
		}
		s.Host = h
		if s.Protocol == ProtocolTCP && s.Settings.Port == nil {
			return errors.New("port is required for raw TCP")
		}
		// What a protocol does not use is dropped. It could not be seen, and an
		// old permission would come back with the next change of protocol.
		if Plaintext(s.Protocol) {
			s.Settings.LegacyAlgorithms, s.Settings.Forwards, s.Settings.RemoteCommand = false, nil, ""
		} else {
			s.Settings.AllowPlaintext = false
		}
		if s.Protocol == ProtocolTelnetTLS {
			s.Settings.Forwards, s.Settings.RemoteCommand = nil, ""
		}
		s.Settings.Serial = nil
	case ProtocolLocal:
		s.Host, s.Settings = "", s.Settings.console()
	case ProtocolSerial:
		s.Host = strings.TrimSpace(s.Host)
		line, steps := s.Settings.Serial, s.Settings.LoginSteps
		s.Settings = s.Settings.console()
		s.Settings.LoginSteps = steps
		if s.Settings.Serial = line; line == nil {
			s.Settings.Serial = &connection.Serial{}
		}
		if err := connection.CheckSerial(s.Host, *s.Settings.Serial); err != nil {
			return err
		}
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
