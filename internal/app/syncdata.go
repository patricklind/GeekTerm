package app

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/geekterm/geekterm/internal/cloud"
	"github.com/geekterm/geekterm/internal/credentials"
	"github.com/geekterm/geekterm/internal/sessions"
	"github.com/google/uuid"
)

// What is kept alike on several computers, and what is not:
//
//   - Sessions, folders, login profiles, templates, proxies, colour schemes,
//     layouts and scripts, each by itself. Commands, keys, the scratchpad and the
//     preferences, each as a whole.
//   - Passwords in the keychain stay where they are, and so does what is allowed
//     for a session: weak encryption, none, and a program that is started. The
//     others are told that it exists, and by which computer.
//   - Host keys are not sent. Each computer sees for itself whom it talks to.

// keptBy says which computers have something of their own that is not sent.
type keptBy map[string][]string

func (k keptBy) with(what, me string, have bool) {
	k[what] = slices.DeleteFunc(slices.Clone(k[what]), func(d string) bool { return d == me })
	if have {
		k[what] = append(k[what], me)
		slices.Sort(k[what])
	}
	if len(k[what]) == 0 {
		delete(k, what)
	}
}

// elsewhere tells whether another computer than me has it.
func (k keptBy) elsewhere(what, me string) bool {
	return slices.ContainsFunc(k[what], func(d string) bool { return d != me })
}

type sentSession struct {
	sessions.Session
	Kept                    keptBy `json:"kept,omitempty"`
	TerminalSettingsVersion int    `json:"terminalSettingsVersion,omitempty"`
}

type sentFolder struct {
	sessions.Folder
	TerminalSettingsVersion int `json:"terminalSettingsVersion,omitempty"`
}

// Versions before the terminal settings drop them from what they send. A record
// tells therefore when it comes from one that knows them: if it has some, or had
// some the last time. The others stay as they were, or an update of GeekTerm
// would look as if the user had changed every session.
const terminalSettingsSyncVersion = 1

func terminalVersion(s sessions.Settings, seen json.RawMessage) int {
	if s.HasTerminalSettings() || knowsTerminal(seen) {
		return terminalSettingsSyncVersion
	}
	return 0
}

func knowsTerminal(v json.RawMessage) bool {
	var x struct {
		TerminalSettingsVersion int `json:"terminalSettingsVersion"`
	}
	return json.Unmarshal(v, &x) == nil && x.TerminalSettingsVersion >= terminalSettingsSyncVersion
}

// lostTerminal tells whether this computer had the record when its version could
// not use the terminal settings in it.
func lostTerminal(e cloud.Entry, local json.RawMessage) bool {
	if e.Gone || e.Seen == nil || !bytes.Equal(e.Seen, local) || knowsTerminal(e.Seen) || !knowsTerminal(e.Value) {
		return false
	}
	var x struct {
		Settings sessions.Settings `json:"settings"`
	}
	return json.Unmarshal(e.Value, &x) == nil && x.Settings.HasTerminalSettings()
}

// lastTerminal finds, for each session and folder, the terminal settings in the
// newest record that tells about them. An older version may have sent a newer
// record without them. None in it means that they were cleared. Those that cannot
// be used here are left out: older ones must not be sent instead of them.
func lastTerminal(records []cloud.Record) map[string]sessions.Settings {
	newest := map[string]cloud.Record{}
	out := map[string]sessions.Settings{}
	for _, r := range records {
		if o, ok := newest[r.Key]; r.Gone || !knowsTerminal(r.Value) || ok && (o.At > r.At || o.At == r.At && o.By >= r.By) {
			continue
		}
		var x struct {
			Settings sessions.Settings `json:"settings"`
		}
		err := json.Unmarshal(r.Value, &x)
		only := sessions.Folder{ID: uuid.Nil.String(), Name: "x"}
		only.Settings.PreserveTerminalSettingsFrom(x.Settings)
		newest[r.Key], out[r.Key] = r, only.Settings
		if err != nil || only.Check() != nil { // from a newer version
			delete(out, r.Key)
		}
	}
	return out
}

type sentProfile struct {
	credentials.Profile
	Kept keptBy `json:"kept,omitempty"`
}

const (
	keepLegacy  = "legacy"
	keepPlain   = "plaintext"
	keepCommand = "proxyCommand"
	keepPass    = "password"
	keepPhrase  = "passphrase"
)

// The preferences that belong to one computer: its screen, its fonts and disks,
// what it starts with, which functions are used, and how careful it is.
var ownPreferences = []string{"off", "logDir", "shell", "updates", "notices", "restore", "uiSize", "fontFamily", "fontSize", "language", "screenReader", "lockMinutes", "confirmPaste", "confirmClose"}

// dropOwn takes them out. Capital letters do not matter when it is read, so
// they do not here either.
func dropOwn[V any](m map[string]V) {
	maps.DeleteFunc(m, func(k string, _ V) bool {
		return slices.ContainsFunc(ownPreferences, func(own string) bool { return strings.EqualFold(own, k) })
	})
}

// lists are settings that hold several things, each with a name of its own.
var lists = map[string]struct {
	id    string // the field that tells them apart
	sort  bool   // by name
	check func(json.RawMessage) error
}{
	"templates": {"id", true, checkAs(func(x *Template) error { return x.clean() })},
	"proxies":   {"id", true, checkAs(func(x *sessions.Proxy) error { return x.Check() })},
	"schemes":   {"id", false, checkAs(func(x *Scheme) error { return x.check() })},
	"scripts":   {"id", false, checkAs(func(x *Script) error { return x.check() })},
	"layouts": {"name", false, checkAs(func(x *Layout) error {
		if len(x.Layout) > maxLayout || !json.Valid([]byte(x.Layout)) {
			return errors.New("the layout is not valid")
		}
		return plainText(x.Name, 64, false)
	})},
}

func checkAs[T any](check func(*T) error) func(json.RawMessage) error {
	return func(b json.RawMessage) error {
		x := new(T)
		if err := json.Unmarshal(b, x); err != nil {
			return err
		}
		return check(x)
	}
}

func readSetting(ctx context.Context, tx *sql.Tx, key string) (v string, err error) {
	err = tx.QueryRowContext(ctx, "SELECT value FROM app_settings WHERE key=?", key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return
}

func writeSetting(ctx context.Context, tx *sql.Tx, key, v string) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO app_settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", key, v)
	return err
}

// readList reads one of the lists. One that is damaged is an error: it must not look
// as if everything in it was deleted.
func readList(ctx context.Context, tx *sql.Tx, name string) (ids []string, by map[string]json.RawMessage, err error) {
	by = map[string]json.RawMessage{}
	v, err := readSetting(ctx, tx, name)
	if err != nil || v == "" {
		return nil, by, err
	}
	var all []json.RawMessage
	if err := json.Unmarshal([]byte(v), &all); err != nil {
		return nil, nil, fmt.Errorf("%s: %w", name, err)
	}
	for _, x := range all {
		var m map[string]json.RawMessage
		var id string
		if json.Unmarshal(x, &m) != nil || json.Unmarshal(m[lists[name].id], &id) != nil || id == "" {
			return nil, nil, fmt.Errorf("%s: the list is damaged", name)
		}
		if by[id] == nil {
			ids = append(ids, id)
		}
		by[id] = x
	}
	return ids, by, nil
}

// homely writes a path in the home folder so that it fits other computers.
func homely(p string) string {
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(p) {
		return p
	}
	if rel, err := filepath.Rel(home, p); err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "~/" + filepath.ToSlash(rel)
	}
	return p
}

func pack(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

// localData is what this computer has, as it would be sent.
func localData(ctx context.Context, tx *sql.Tx, known map[string]cloud.Entry, me string) (map[string]json.RawMessage, error) {
	out := map[string]json.RawMessage{}
	folders, list, err := sessions.AllIn(ctx, tx)
	if err != nil {
		return nil, err
	}
	key := func(s *sessions.Settings) {
		if s.Key != nil {
			k := homely(*s.Key)
			s.Key = &k
		}
	}
	for _, f := range folders {
		key(&f.Settings)
		k := "folder/" + f.ID
		out[k] = pack(sentFolder{f, terminalVersion(f.Settings, known[k].Seen)})
	}
	for _, s := range list {
		k := "session/" + s.ID
		x := sendSession(*s, before(known[k].Value), me, key)
		x.TerminalSettingsVersion = terminalVersion(s.Settings, known[k].Seen)
		out[k] = pack(x)
	}
	profiles, err := credentials.AllIn(ctx, tx)
	if err != nil {
		return nil, err
	}
	for _, p := range profiles {
		k := "profile/" + p.ID
		x := sentProfile{p, before(known[k].Value)}
		for what, ref := range map[string]*string{keepPass: &x.PasswordRef, keepPhrase: &x.PassphraseRef} {
			mine := credentials.InKeychain(*ref)
			if !mine && *ref != "" { // of a password manager, for everyone
				delete(x.Kept, what)
				continue
			}
			x.Kept.with(what, me, mine)
			*ref = ""
		}
		x.KeyPath, x.CertPath, x.AgentSocket = homely(x.KeyPath), homely(x.CertPath), homely(x.AgentSocket)
		out[k] = pack(x)
	}
	for name := range lists {
		_, by, err := readList(ctx, tx, name)
		if err != nil {
			return nil, err
		}
		for id, v := range by {
			var one bytes.Buffer
			if err := json.Compact(&one, v); err != nil {
				return nil, err
			}
			out[name+"/"+id] = one.Bytes()
		}
	}
	// These are never deleted, only emptied.
	for _, name := range []string{"commands", "keys", "scratchpad", "preferences"} {
		v, err := readSetting(ctx, tx, name)
		if err != nil {
			return nil, err
		}
		e, ok := known[name]
		switch {
		case name == "scratchpad" && (v != "" || ok):
			out[name] = pack(v)
		case v == "" && ok:
			out[name] = e.Seen
			if e.Seen == nil {
				delete(out, name)
			}
		case v == "" || name == "scratchpad":
		case name == "preferences":
			var m map[string]json.RawMessage
			if json.Unmarshal([]byte(v), &m) != nil {
				continue // it is not used here either
			}
			dropOwn(m)
			out[name] = pack(m)
		default:
			if !json.Valid([]byte(v)) {
				continue
			}
			out[name] = pack(json.RawMessage(v))
		}
	}
	return out, nil
}

// before reads what the record said about who has something of its own.
func before(v json.RawMessage) keptBy {
	var x struct {
		Kept keptBy `json:"kept"`
	}
	_ = json.Unmarshal(v, &x)
	if x.Kept == nil {
		x.Kept = keptBy{}
	}
	return x.Kept
}

func sendSession(s sessions.Session, k keptBy, me string, key func(*sessions.Settings)) sentSession {
	set := &s.Settings
	k.with(keepLegacy, me, set.LegacyAlgorithms)
	k.with(keepPlain, me, set.AllowPlaintext)
	k.with(keepCommand, me, set.ProxyCommand != "")
	set.LegacyAlgorithms, set.AllowPlaintext, set.ProxyCommand = false, false, ""
	// Learned by itself, which must not win over what somebody has changed.
	set.PromptNames = nil
	s.Meta = maps.Clone(s.Meta)
	delete(s.Meta, sessions.InventoryField)
	key(set)
	return sentSession{Session: s, Kept: k}
}

var errLost = errors.New("some keys, commands, layouts or notes of this computer could not be kept together with those of the other one. They are in the copy of the data that was made before")

// joiner puts together what two computers had before they were kept alike.
type joiner struct {
	lost bool // something of this computer did not fit
}

func (j *joiner) join(key string, mine, theirs json.RawMessage) json.RawMessage {
	switch key {
	case "commands", "keys":
		var a, b []json.RawMessage
		if json.Unmarshal(theirs, &a) != nil || json.Unmarshal(mine, &b) != nil {
			j.lost = true
			return nil
		}
		// Theirs go first. Of a key that both use, there is room for one.
		both := slices.Clone(a)
		for _, x := range b {
			if slices.ContainsFunc(both, func(y json.RawMessage) bool { return bytes.Equal(x, y) }) {
				continue
			}
			if more := append(slices.Clone(both), x); checkWhole(key, pack(more)) == nil {
				both = more
			} else {
				j.lost = true
			}
		}
		return pack(both)
	case "scratchpad":
		var a, b string
		if json.Unmarshal(theirs, &a) != nil || json.Unmarshal(mine, &b) != nil || b == "" || strings.Contains(a, b) {
			return nil
		}
		if a != "" {
			b = a + "\n\n" + b
		}
		if len(b) > maxScratchpad {
			j.lost = true
			return nil
		}
		return pack(b)
	}
	return nil
}

// bothLayouts gives a layout of this computer another name when one with other
// content has the name on another computer, as the name is all that tells them
// apart.
func (j *joiner) bothLayouts(ctx context.Context, tx *sql.Tx, known map[string]cloud.Entry, others []cloud.Record) error {
	v, err := readSetting(ctx, tx, "layouts")
	if err != nil || v == "" {
		return err
	}
	var list []Layout
	if json.Unmarshal([]byte(v), &list) != nil {
		return nil // told about elsewhere
	}
	theirs := map[string]cloud.Record{}
	names := map[string]bool{}
	for _, r := range others {
		if id, ok := strings.CutPrefix(r.Key, "layouts/"); ok {
			names[strings.ToLower(id)] = true
			if o, ok := theirs[id]; !ok || r.At > o.At || r.At == o.At && r.By > o.By {
				theirs[id] = r
			}
		}
	}
	for _, x := range list {
		names[strings.ToLower(x.Name)] = true
	}
	changed := false
	for _, x := range slices.Clone(list) {
		r, there := theirs[x.Name]
		var y, seen Layout
		if !there || r.Gone || json.Unmarshal(r.Value, &y) != nil || y.Layout == x.Layout {
			continue
		}
		e, ok := known["layouts/"+x.Name]
		if json.Unmarshal(e.Seen, &seen) == nil && seen.Layout == x.Layout {
			continue // it was only changed there
		}
		if ok && (r.At < e.At || r.At == e.At && r.By <= e.By) {
			continue // it was only changed here
		}
		if len(list) >= 100 {
			j.lost = true
			continue
		}
		for n := 2; ; n++ {
			end := fmt.Sprintf(" (%d)", n)
			name := []rune(x.Name)
			for len(string(name))+len(end) > 64 {
				name = name[:len(name)-1]
			}
			if s := string(name) + end; !names[strings.ToLower(s)] {
				names[strings.ToLower(s)] = true
				list = append(list, Layout{Name: s, Layout: x.Layout})
				break
			}
		}
		changed = true
	}
	if !changed {
		return nil
	}
	return writeSetting(ctx, tx, "layouts", string(pack(list)))
}

func checkWhole(key string, v json.RawMessage) error {
	switch key {
	case "commands":
		return checkAs(func(l *[]Command) error { return checkCommands(*l) })(v)
	case "keys":
		return checkAs(func(l *[]Key) error { return sessions.CheckKeys(*l) })(v)
	case "scratchpad":
		return checkAs(func(s *string) error {
			if len(*s) > maxScratchpad || !utf8.ValidString(*s) {
				return errors.New("the scratchpad is too long")
			}
			return nil
		})(v)
	}
	return nil
}

// written is what came in, and what has to happen after it is saved.
type written struct {
	changed   []string
	forget    []string // references in the keychain
	skipped   []error
	preserved []string // sent again as they are here: terminal settings that an older version lacks, and logins that are used
	knowing   []string // records that are used here, and tell about terminal settings
}

// writeData carries out what other computers have changed. What cannot be used
// here is left out and told about. terminal has the settings that the records of
// an older version lack.
func (c *Core) writeData(ctx context.Context, tx *sql.Tx, todo []cloud.Record, terminal map[string]sessions.Settings) (w written, err error) {
	_, list, err := sessions.AllIn(ctx, tx)
	if err != nil {
		return w, err
	}
	mine := map[string]*sessions.Session{}
	for _, s := range list {
		mine[s.ID] = s
	}
	profiles, err := credentials.AllIn(ctx, tx)
	if err != nil {
		return w, err
	}
	have := map[string]credentials.Profile{}
	for _, p := range profiles {
		have[p.ID] = p
	}
	var tree sessions.Synced
	var logins []credentials.Profile
	var goneLogins []string
	byList := map[string][]cloud.Record{}
	bad := func(r cloud.Record, err error) {
		w.skipped = append(w.skipped, fmt.Errorf("%s: %w", r.Key, err))
	}
	note := func(what string) {
		if !slices.Contains(w.changed, what) {
			w.changed = append(w.changed, what)
		}
	}
	// keep adds the terminal settings that a record lacks. What it returns is
	// called when the record is used.
	keep := func(key string, version int, s *sessions.Settings) (used func()) {
		last, known := terminal[key]
		old := version < terminalSettingsSyncVersion
		if old && known {
			s.PreserveTerminalSettingsFrom(last)
		}
		return func() {
			if old && known {
				w.preserved = append(w.preserved, key)
			}
			if !old || known {
				w.knowing = append(w.knowing, key)
			}
		}
	}
	for _, r := range todo {
		kind, id, _ := strings.Cut(r.Key, "/")
		switch kind {
		case "folder":
			f := sentFolder{}
			if r.Gone {
				tree.GoneFolders = append(tree.GoneFolders, id)
			} else if err := errors.Join(json.Unmarshal(r.Value, &f), f.Check()); err != nil || f.ID != id {
				bad(r, err)
				continue
			} else {
				keep(r.Key, f.TerminalSettingsVersion, &f.Settings)()
				tree.Folders = append(tree.Folders, f.Folder)
			}
			note("sessions")
		case "session":
			x := sentSession{}
			if r.Gone {
				tree.GoneSessions = append(tree.GoneSessions, id)
			} else if err := json.Unmarshal(r.Value, &x); err != nil || x.ID != id {
				bad(r, err)
				continue
			} else {
				s := x.Session
				// Never from outside, whatever the record says.
				s.Settings.LegacyAlgorithms, s.Settings.AllowPlaintext, s.Settings.ProxyCommand = false, false, ""
				s.Settings.PromptNames = nil
				if s.Meta == nil {
					s.Meta = map[string]string{}
				}
				delete(s.Meta, sessions.InventoryField)
				used := keep(r.Key, x.TerminalSettingsVersion, &s.Settings)
				if old := mine[id]; old != nil {
					if v := old.Meta[sessions.InventoryField]; v != "" {
						s.Meta[sessions.InventoryField] = v
					}
					// It was allowed for that host, and for no other.
					if old.Host == s.Host && old.Protocol == s.Protocol {
						s.Settings.LegacyAlgorithms, s.Settings.AllowPlaintext, s.Settings.ProxyCommand = old.Settings.LegacyAlgorithms, old.Settings.AllowPlaintext, old.Settings.ProxyCommand
						s.Settings.PromptNames = old.Settings.PromptNames
					}
				}
				if err := s.CheckSaved(); err != nil {
					bad(r, err)
					continue
				}
				used()
				tree.Sessions = append(tree.Sessions, &s)
			}
			note("sessions")
		case "profile":
			x := sentProfile{}
			old := have[id]
			if r.Gone {
				goneLogins = append(goneLogins, id)
			} else if err := json.Unmarshal(r.Value, &x); err != nil || x.ID != id {
				bad(r, err)
				continue
			} else {
				p := x.Profile
				for _, f := range []struct {
					ref, mine *string
				}{{&p.PasswordRef, &old.PasswordRef}, {&p.PassphraseRef, &old.PassphraseRef}} {
					if credentials.InKeychain(*f.ref) {
						*f.ref = "" // it would be in another keychain
					}
					if !credentials.InKeychain(*f.mine) {
						continue
					}
					if *f.ref == "" { // each computer has its own
						*f.ref = *f.mine
					} else {
						w.forget = append(w.forget, *f.mine)
					}
				}
				if err := c.Profiles.CheckSaved(&p); err != nil {
					bad(r, err)
					continue
				}
				logins = append(logins, p)
			}
			note("credentials")
		case "commands", "keys", "scratchpad":
			if r.Gone || id != "" {
				continue
			}
			if err := checkWhole(kind, r.Value); err != nil {
				bad(r, err)
				continue
			}
			v := string(r.Value)
			if kind == "scratchpad" {
				_ = json.Unmarshal(r.Value, &v)
			}
			if err := writeSetting(ctx, tx, kind, v); err != nil {
				return w, err
			}
			note(kind)
		case "preferences":
			var m map[string]json.RawMessage
			if r.Gone || json.Unmarshal(r.Value, &m) != nil {
				continue
			}
			dropOwn(m)
			v, err := readSetting(ctx, tx, kind)
			if err != nil {
				return w, err
			}
			p := readPreferences(v)
			if p, err = p.with(m); err != nil {
				bad(r, err)
				continue
			}
			if err := writeSetting(ctx, tx, kind, string(pack(p))); err != nil {
				return w, err
			}
			note(kind)
		default:
			if _, ok := lists[kind]; !ok {
				continue // from a newer version; the others get it all the same
			}
			if !r.Gone {
				if err := errors.Join(lists[kind].check(r.Value), named(r.Value, lists[kind].id, id)); err != nil {
					bad(r, err)
					continue
				}
			}
			byList[kind] = append(byList[kind], r)
			note(kind)
		}
	}
	if err := sessions.Sync(ctx, tx, tree); err != nil {
		return w, err
	}
	// A profile cannot be deleted while something uses it. The other computer did
	// not know that something here does: the profile stays, and goes back there.
	if len(goneLogins) > 0 {
		used, err := usedLogins(ctx, tx, byList["proxies"])
		if err != nil {
			return w, err
		}
		goneLogins = slices.DeleteFunc(goneLogins, func(id string) bool {
			p, here := have[id]
			if !here || !used[id] {
				w.forget = append(w.forget, p.PasswordRef, p.PassphraseRef)
				return false
			}
			w.preserved = append(w.preserved, "profile/"+id)
			w.skipped = append(w.skipped, fmt.Errorf("%s: the profile was deleted on another computer, but it is used here, so it was kept", p.Name))
			return true
		})
	}
	if err := credentials.Sync(ctx, tx, logins, goneLogins); err != nil {
		return w, err
	}
	for name, rs := range byList {
		if err := writeList(ctx, tx, name, rs); err != nil {
			return w, err
		}
	}
	return w, nil
}

// usedLogins are the profiles that a session, a folder, a proxy or a server with
// equipment points at. proxies are changes to those that are not saved yet.
func usedLogins(ctx context.Context, tx *sql.Tx, proxies []cloud.Record) (map[string]bool, error) {
	folders, list, err := sessions.AllIn(ctx, tx)
	if err != nil {
		return nil, err
	}
	used := map[string]bool{}
	add := func(s sessions.Settings) {
		for _, id := range []*string{s.CredentialID, s.ProxyCredentialID} {
			if id != nil {
				used[*id] = true
			}
		}
		for _, x := range s.LoginSteps {
			used[x.CredentialID] = true
		}
	}
	for _, f := range folders {
		add(f.Settings)
	}
	for _, s := range list {
		add(s.Settings)
	}
	_, by, err := readList(ctx, tx, "proxies")
	if err != nil {
		return nil, err
	}
	for _, r := range proxies {
		_, id, _ := strings.Cut(r.Key, "/")
		if by[id] = r.Value; r.Gone {
			delete(by, id)
		}
	}
	for _, v := range by {
		var x sessions.Proxy
		if json.Unmarshal(v, &x) == nil {
			used[x.CredentialID] = true
		}
	}
	v, err := readSetting(ctx, tx, inventoriesKey)
	if err != nil {
		return nil, err
	}
	var sources []Inventory
	if v != "" && json.Unmarshal([]byte(v), &sources) != nil {
		slog.Warn("synchronisation: the list of servers with equipment cannot be read")
	}
	for _, x := range sources {
		used[x.CredentialID] = true
	}
	return used, nil
}

func named(v json.RawMessage, field, id string) error {
	var m map[string]json.RawMessage
	var is string
	if json.Unmarshal(v, &m) != nil || json.Unmarshal(m[field], &is) != nil || is != id {
		return errors.New("the record is damaged")
	}
	return nil
}

func writeList(ctx context.Context, tx *sql.Tx, name string, rs []cloud.Record) error {
	ids, by, err := readList(ctx, tx, name)
	if err != nil {
		return err
	}
	slices.SortFunc(rs, func(a, b cloud.Record) int { return strings.Compare(a.Key, b.Key) })
	for _, r := range rs {
		_, id, _ := strings.Cut(r.Key, "/")
		if r.Gone {
			delete(by, id)
			continue
		}
		if by[id] == nil {
			ids = append(ids, id)
		}
		by[id] = r.Value
	}
	out := []json.RawMessage{}
	for _, id := range ids {
		if v := by[id]; v != nil {
			out = append(out, v)
			delete(by, id)
		}
	}
	if lists[name].sort {
		title := func(v json.RawMessage) string {
			var x struct{ Name string }
			_ = json.Unmarshal(v, &x)
			return strings.ToLower(x.Name)
		}
		slices.SortStableFunc(out, func(a, b json.RawMessage) int { return strings.Compare(title(a), title(b)) })
	}
	return writeSetting(ctx, tx, name, string(pack(out)))
}

// SyncMissing is something that another computer has for itself, and that must
// be given here too before it works.
type SyncMissing struct {
	Name string `json:"name"`
	What string `json:"what"` // password, passphrase, proxyCommand, legacy, plaintext
}

func missing(local map[string]json.RawMessage, me string) []SyncMissing {
	out := []SyncMissing{}
	for k, v := range local {
		kind, _, _ := strings.Cut(k, "/")
		if kind != "session" && kind != "profile" {
			continue
		}
		var x struct {
			Name string `json:"name"`
			Kept keptBy `json:"kept"`
		}
		if json.Unmarshal(v, &x) != nil {
			continue
		}
		for _, what := range []string{keepPass, keepPhrase, keepCommand, keepLegacy, keepPlain} {
			if x.Kept.elsewhere(what, me) && !slices.Contains(x.Kept[what], me) {
				out = append(out, SyncMissing{x.Name, what})
			}
		}
	}
	slices.SortFunc(out, func(a, b SyncMissing) int { return strings.Compare(a.Name+a.What, b.Name+b.What) })
	return out
}
