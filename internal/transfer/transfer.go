// Package transfer brings sessions in from files and writes them out again.
//
// A file is not trusted to decide about security. What a session needs a
// person's consent for (old algorithms, no encryption, tunnels, a program on
// this computer, lending out the agent) is left out and listed. Imported
// sessions get a folder of their own, or go in one that is there, but then
// they only inherit its login when the user says so.
package transfer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/geekterm/geekterm/internal/connection"
	"github.com/geekterm/geekterm/internal/credentials"
	"github.com/geekterm/geekterm/internal/sessions"
)

const (
	maxFile     = 64 << 20
	maxSessions = 100_000
	maxFolders  = 10_000
	maxDepth    = 32
)

// Kinds of things that did not come along; the interface explains them.
const (
	NoLegacy    = "legacyAlgorithms"
	NoPlaintext = "allowPlaintext"
	NoForwards  = "forwards"
	NoCommand   = "proxyCommand"
	NoAgent     = "agentForwarding"
	NoMatch     = "match"         // conditions that cannot be evaluated
	NoOption    = "option"        // a setting without a counterpart
	NoKey       = "key"           // a key file that is missing or one too many
	NoLogin     = "login"         // a login profile that does not exist here
	NoJump      = "jumpHost"      // a loop of jump hosts; the last one is dropped
	NoRoute     = "route"         // sessions whose jump host is missing
	NoSecret    = "secret"        // a column with passwords
	NoSteps     = "loginSteps"    // would be sent to the equipment
	NoPager     = "noPager"       // the same
	NoKeys      = "maps"          // a key could send something else than the user thinks
	NoConfig    = "configCommand" // a command for reading the configuration
	NoIdle      = "antiIdle"      // text that would be sent by itself
	NoRemote    = "remoteCommand" // would be run on the server
	NoFirewall  = "firewall"      // sessions that go through a proxy that is not described
	NoRow       = "invalid"

	// These do come along, and the user should know.
	HasProxy = "proxy"
	HasLog   = "log"
	// The letters are read as Windows-1252, which can be wrong.
	HasCharset = "charset"
)

// maxShown is how many of each kind the preview lists; all are counted.
const maxShown = 200

// Left is one kind of things to tell the user about.
type Left struct {
	What  string `json:"what"`
	Count int    `json:"count"`
	Items []Item `json:"items"`
}

type Item struct {
	Name   string `json:"name"`   // the session, folder, line or option
	Detail string `json:"detail"` // more about it, or ""
}

// login is how a session or folder in the file logs in.
type login struct {
	profile, proxyProfile *string // names; "" chooses none
	key, agent            string
	proxy                 string // the name of a saved one
	own                   string // the key it has chosen itself
}

// Plan is a file that has been read but not imported. IDs are the file's own.
type Plan struct {
	Source   string // openssh, geekterm, putty, typed or csv
	Name     string // for the new folder
	Folders  []sessions.Folder
	Sessions []*sessions.Session
	Left     []*Left
	Columns  []string // of a table, that are not settings
	logins   map[string]login
}

func newPlan(source, name string) *Plan {
	return &Plan{Source: source, Name: name, logins: map[string]login{}}
}

func (p *Plan) left(what, name, detail string) {
	i := slices.IndexFunc(p.Left, func(l *Left) bool { return l.What == what })
	if i < 0 {
		i = len(p.Left)
		p.Left = append(p.Left, &Left{What: what})
	}
	l := p.Left[i]
	if l.Count++; len(l.Items) < maxShown {
		l.Items = append(l.Items, Item{shown(name), shown(detail)}) // shown in a dialog
	}
}

func readFile(path string) ([]byte, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, errors.New("this is not an ordinary file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err == nil && len(b) > maxFile {
		err = errors.New("the file is too large")
	}
	return b, err
}

// Read works out what kind of file it is and reads it. Nothing is changed.
func Read(path string) (*Plan, error) {
	if i, err := os.Stat(path); err == nil && i.IsDir() {
		return ReadFolder(path)
	}
	b, err := readFile(path)
	if err != nil {
		return nil, err
	}
	switch {
	case bytes.HasPrefix(b, []byte("SQLite format 3\x00")):
		return nil, errors.New("this is a database. If it is a backup from GeekTerm, use File > Put Back a Backup")
	case bytes.HasPrefix(b, []byte("PK\x03\x04")) && bytes.Contains(b, []byte("xl/")), bytes.HasPrefix(b, []byte("\xd0\xcf\x11\xe0")):
		return nil, errors.New("this is an Excel workbook. In Excel, choose Save As and “CSV UTF-8”, and choose that file here")
	case bytes.HasPrefix(b, []byte("PK\x03\x04")):
		return nil, errors.New("the file is packed. If it is a spreadsheet, save it as CSV; otherwise unpack it, and choose the file that was in it")
	}
	b = bytes.TrimPrefix(b, []byte("\ufeff"))
	registry := registryText(b)
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	var p *Plan
	switch text := xmlText(b); {
	case text != "":
		p, err = readXML(text, name)
	case registry != "":
		p, err = readRegistry(registry, name)
	case bytes.HasPrefix(bytes.TrimSpace(b), []byte("{")):
		p, err = readJSON(b, name)
	case strings.EqualFold(filepath.Ext(path), ".csv"), strings.EqualFold(filepath.Ext(path), ".tsv"), isTable(b):
		p, err = readCSV(b, name)
	default:
		p, err = readOpenSSH(path)
	}
	if err != nil {
		return nil, err
	}
	return p, p.finish()
}

// finish takes out what needs consent and what is not valid.
func (p *Plan) finish() error {
	for i := range p.Folders {
		f := &p.Folders[i]
		if v := f.Settings.AgentForwarding; v != nil && *v {
			p.left(NoAgent, f.Name, "")
			f.Settings.AgentForwarding = nil
		}
		p.ownKey(f.ID, f.Name, &f.Settings)
		p.quiet(f.Name, &f.Settings)
		p.tell(f.Name, f.Settings)
	}
	kept := p.Sessions[:0]
	for _, s := range p.Sessions {
		set := &s.Settings
		delete(s.Meta, sessions.InventoryField)
		p.ownKey(s.ID, s.Name, set)
		switch s.Protocol {
		case sessions.ProtocolTelnet, sessions.ProtocolTCP:
			p.left(NoPlaintext, s.Name, "")
		case sessions.ProtocolSSH, sessions.ProtocolTelnetTLS:
			if set.LegacyAlgorithms {
				p.left(NoLegacy, s.Name, "")
			}
		}
		if len(set.Forwards) > 0 {
			p.left(NoForwards, s.Name, strings.Join(set.Forwards, ", "))
		}
		if set.ProxyCommand != "" {
			p.left(NoCommand, s.Name, set.ProxyCommand)
		}
		if set.AgentForwarding != nil && *set.AgentForwarding {
			p.left(NoAgent, s.Name, "")
			set.AgentForwarding = nil
		}
		set.AllowPlaintext, set.LegacyAlgorithms, set.Forwards, set.ProxyCommand = false, false, nil, ""
		if err := s.Check(); err != nil {
			p.left(NoRow, s.Name, err.Error())
			continue
		}
		if c := set.RemoteCommand; c != "" {
			p.left(NoRemote, s.Name, c)
			set.RemoteCommand = ""
		}
		set.PromptNames = nil // a file does not choose what gives no warning
		if len(set.LoginSteps) > 0 {
			p.left(NoSteps, s.Name, "")
			set.LoginSteps = nil
		}
		p.quiet(s.Name, set)
		p.tell(s.Name, s.Settings)
		kept = append(kept, s)
	}
	p.Sessions = p.routed(kept)
	if p.Source == "putty" || p.Source == "typed" {
		p.prune()
	}
	switch {
	case len(p.Sessions) == 0:
		return errors.New("no sessions were found in the file")
	case len(p.Sessions) > maxSessions || len(p.Folders) > maxFolders:
		return errors.New("the file is too large")
	}
	return nil
}

// ownKey sets a chosen key aside until the user has agreed to use it.
func (p *Plan) ownKey(id, name string, s *sessions.Settings) {
	k := s.Key
	if s.Key = nil; k == nil {
		return
	}
	if *k == "" {
		s.Key = k
	} else if connection.CheckKey(*k) != nil {
		p.left(NoKey, name, *k)
	} else {
		l := p.logins[id]
		l.own = *k
		p.logins[id] = l
	}
}

// quiet drops what would type by itself: a file must not send commands.
func (p *Plan) quiet(name string, s *sessions.Settings) {
	if s.AntiIdleSec != nil && *s.AntiIdleSec != 0 || s.AntiIdleText != nil {
		text := ""
		if s.AntiIdleText != nil {
			text = *s.AntiIdleText
		}
		p.left(NoIdle, name, text)
	}
	s.AntiIdleSec, s.AntiIdleText = nil, nil
	if s.ConfigCommand != nil && *s.ConfigCommand != "" {
		p.left(NoConfig, name, *s.ConfigCommand)
	}
	s.ConfigCommand = nil
	if s.NoPager != nil && *s.NoPager {
		p.left(NoPager, name, "")
	}
	s.NoPager = nil
	if len(s.Maps) > 0 {
		p.left(NoKeys, name, "")
	}
	s.Maps = nil
}

// tell lists settings that come along and that a person may want to know of.
func (p *Plan) tell(name string, s sessions.Settings) {
	if s.Proxy != nil && *s.Proxy != "" {
		p.left(HasProxy, name, *s.Proxy)
	}
	if s.LogEnabled != nil && *s.LogEnabled {
		p.left(HasLog, name, "")
	}
}

// routed leaves out sessions whose way goes through a jump host that did not
// come along. They would otherwise connect directly.
func (p *Plan) routed(list []*sessions.Session) (kept []*sessions.Session) {
	byID, folder := map[string]*sessions.Session{}, map[string]*sessions.Folder{}
	for _, s := range list {
		byID[s.ID] = s
	}
	for i := range p.Folders {
		folder[p.Folders[i].ID] = &p.Folders[i]
	}
	via := func(s *sessions.Session) string {
		if s.Protocol == sessions.ProtocolLocal || s.Protocol == sessions.ProtocolSerial {
			return ""
		}
		if j := s.Settings.JumpHostID; j != nil {
			return *j
		}
		f := folder[s.FolderID]
		for range maxDepth {
			if f == nil {
				break
			}
			if j := f.Settings.JumpHostID; j != nil && *j != s.ID {
				return *j
			}
			f = folder[f.ParentID]
		}
		return ""
	}
	good := map[string]bool{}
	for _, s := range list {
		var way []string
		ok := true
		for at := s; at != nil; {
			if v, seen := good[at.ID]; seen {
				ok = v
				break
			}
			good[at.ID] = true // a loop is found when connecting
			way = append(way, at.ID)
			j := via(at)
			if j == "" {
				break
			}
			if at = byID[j]; at == nil {
				ok = false
			}
		}
		for _, id := range way {
			good[id] = ok
		}
		if ok {
			kept = append(kept, s)
		} else {
			p.left(NoRoute, s.Name, "")
		}
	}
	return kept
}

func shown(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return '\ufffd'
		}
		return r
	}, s)
	if r := []rune(s); len(r) > 200 {
		s = string(r[:200]) + "…"
	}
	return s
}

// Preview is what the user sees before deciding.
type Preview struct {
	ID       string   `json:"id"`
	Source   string   `json:"source"`
	Name     string   `json:"name"`
	Sessions int      `json:"sessions"`
	Folders  int      `json:"folders"`
	Existing int      `json:"existing"` // sessions with the same name, protocol and host
	Profiles []string `json:"profiles"` // login profiles here that the file asks for by name
	Keys     []string `json:"keys"`     // key files and agents that would get a profile
	Columns  []string `json:"columns"`  // of a table, that would become fields
	Left     []*Left  `json:"left"`
}

func (p *Plan) Preview(ctx context.Context, st *sessions.Store, prof *credentials.Store) (*Preview, error) {
	v := &Preview{Source: p.Source, Name: p.Name, Sessions: len(p.Sessions), Folders: len(p.Folders), Profiles: []string{}, Keys: []string{}, Columns: []string{}, Left: []*Left{}}
	for _, c := range p.Columns {
		v.Columns = append(v.Columns, shown(c))
	}
	unknown := &Plan{}
	known := st.Known()
	for _, s := range p.Sessions {
		if known(s) {
			v.Existing++
		}
	}
	have, err := byName(ctx, prof)
	if err != nil {
		return nil, err
	}
	seen, gone := map[string]bool{}, map[string]bool{}
	p.each(func(id, name string) {
		l := p.logins[id]
		for _, n := range []*string{l.profile, l.proxyProfile} {
			if n == nil || *n == "" {
				continue
			}
			if have[*n] == "" {
				if !gone[*n] {
					gone[*n] = true
					unknown.left(NoLogin, *n, "")
				}
			} else if !seen[*n] {
				seen[*n] = true
				v.Profiles = append(v.Profiles, *n)
			}
		}
		if t := l.title(); t != "" && !seen["\x00"+t] {
			seen["\x00"+t] = true
			v.Keys = append(v.Keys, shown(t))
		}
	})
	v.Left = append(append(v.Left, unknown.Left...), p.Left...)
	return v, nil
}

// each visits everything that can have a login, in the order of the file.
func (p *Plan) each(do func(id, name string)) {
	for _, f := range p.Folders {
		do(f.ID, f.Name)
	}
	for _, s := range p.Sessions {
		do(s.ID, s.Name)
	}
}

func (l login) title() string {
	switch {
	case l.own != "":
		return l.own
	case l.key != "" && l.agent != "":
		return l.key + " + " + l.agent
	case l.key != "":
		return l.key
	}
	return l.agent
}

// byName maps the names that exactly one profile has.
func byName(ctx context.Context, prof *credentials.Store) (map[string]string, error) {
	list, err := prof.List(ctx)
	if err != nil {
		return nil, err
	}
	out, twice := map[string]string{}, map[string]bool{}
	for _, x := range list {
		if out[x.Name] != "" {
			twice[x.Name] = true
		}
		out[x.Name] = x.ID
	}
	for n := range twice {
		delete(out, n)
	}
	return out, nil
}

// Choices are the user's answers to the preview.
type Choices struct {
	Folder       string `json:"folder"`  // the name of a new one
	Where        string `json:"where"`   // "" for a new folder, "top", or the ID of a folder that is there
	Inherit      bool   `json:"inherit"` // the login of that folder
	SkipExisting bool   `json:"skipExisting"`
	Profiles     bool   `json:"profiles"` // use profiles with the same name
	Keys         bool   `json:"keys"`     // make profiles for key files
	Columns      bool   `json:"columns"`  // keep the other columns of a table

	Proxies []sessions.Proxy `json:"-"` // the saved ones on this computer
}

// Apply adds the sessions in a new folder and returns how many there were.
func (p *Plan) Apply(ctx context.Context, st *sessions.Store, prof *credentials.Store, c Choices) (n int, err error) {
	folders, list := p.Folders, p.Sessions
	if c.SkipExisting {
		folders, list = p.without(st.Known())
	}
	if len(list) == 0 {
		return 0, errors.New("all the sessions exist already")
	}
	have, err := byName(ctx, prof)
	if err != nil {
		return 0, err
	}
	var made []string
	defer func() {
		if err != nil {
			for _, id := range made {
				_ = prof.Delete(context.WithoutCancel(ctx), id)
			}
		}
	}()
	keys := map[login]string{}
	ref := func(name *string) *string {
		if name == nil || *name == "" {
			return name // nothing, or no profile on purpose
		}
		if !c.Profiles {
			return nil
		}
		// "" when it does not exist here: never the login of the folder, which
		// the file did not choose for this host.
		id := have[*name]
		return &id
	}
	set := func(id string, s *sessions.Settings) error {
		l := p.logins[id]
		s.CredentialID, s.ProxyCredentialID = ref(l.profile), ref(l.proxyProfile)
		for _, x := range c.Proxies {
			// The same here only if both the name and the address are: its login
			// must not follow a file to another proxy.
			if c.Profiles && l.proxy != "" && s.Proxy != nil && x.Name == l.proxy && x.Address == *s.Proxy {
				saved := sessions.ProxyRef(x.ID)
				s.Proxy, s.ProxyCredentialID = &saved, nil
				break
			}
		}
		if !c.Keys || l.title() == "" {
			return nil
		}
		if l.own != "" {
			s.Key = &l.own
			return nil
		}
		k := login{key: l.key, agent: l.agent}
		if keys[k] == "" {
			x := &credentials.Profile{Name: profileName(l), KeyPath: l.key, AgentSocket: l.agent}
			if err := prof.Save(ctx, x); err != nil {
				return err
			}
			made, keys[k] = append(made, x.ID), x.ID
		}
		id = keys[k]
		s.CredentialID = &id
		return nil
	}
	// Copies: the plan can be used again if this fails.
	fs, ss := make([]sessions.Folder, len(folders)), make([]*sessions.Session, len(list))
	for i, f := range folders {
		if err := set(f.ID, &f.Settings); err != nil {
			return 0, err
		}
		fs[i] = f
	}
	for i, s := range list {
		x := *s
		if err := set(x.ID, &x.Settings); err != nil {
			return 0, err
		}
		if p.Source == "csv" && !c.Columns {
			x.Meta = nil
		}
		ss[i] = &x
	}
	name := strings.TrimSpace(c.Folder)
	if name == "" {
		name = p.Name
	}
	into := sessions.Into{Name: name, Inherit: c.Inherit, Nameless: map[string]bool{}}
	logins, err := prof.List(ctx)
	if err != nil {
		return 0, err
	}
	for _, x := range logins {
		if x.Username == "" && x.UsernameRef == "" {
			into.Nameless[x.ID] = true
		}
	}
	if c.Where != "" {
		into.Name = ""
		if c.Where != "top" {
			into.Folder = c.Where
		}
	}
	return len(ss), st.Import(ctx, into, fs, ss)
}

func profileName(l login) string {
	if l.key != "" {
		return filepath.Base(l.key)
	}
	if l.agent == "none" {
		return "No SSH agent"
	}
	return fmt.Sprintf("SSH agent (%s)", filepath.Base(filepath.Dir(l.agent)))
}

// without leaves out known sessions, except jump hosts that others go
// through, and folders that end up empty.
func (p *Plan) without(known func(*sessions.Session) bool) ([]sessions.Folder, []*sessions.Session) {
	byID, keep := map[string]*sessions.Session{}, map[string]bool{}
	folder := map[string]sessions.Folder{}
	for _, s := range p.Sessions {
		byID[s.ID] = s
	}
	for _, f := range p.Folders {
		folder[f.ID] = f
	}
	kept := map[string]bool{}
	var need func(s *sessions.Session)
	jump := func(set sessions.Settings) {
		if set.JumpHostID != nil && byID[*set.JumpHostID] != nil {
			need(byID[*set.JumpHostID])
		}
	}
	need = func(s *sessions.Session) {
		if keep[s.ID] {
			return
		}
		keep[s.ID] = true
		jump(s.Settings)
		for id := s.FolderID; folder[id].ID != "" && !kept[id]; id = folder[id].ParentID {
			kept[id] = true
			jump(folder[id].Settings)
		}
	}
	for _, s := range p.Sessions {
		if !known(s) {
			need(s)
		}
	}
	var fs []sessions.Folder
	var ss []*sessions.Session
	for _, f := range p.Folders {
		if kept[f.ID] {
			fs = append(fs, f)
		}
	}
	for _, s := range p.Sessions {
		if keep[s.ID] {
			ss = append(ss, s)
		}
	}
	return fs, ss
}
