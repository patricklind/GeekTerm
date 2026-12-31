package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/geekterm/geekterm/internal/credentials"
	"github.com/geekterm/geekterm/internal/inventory"
	"github.com/geekterm/geekterm/internal/sessions"
	"github.com/google/uuid"
)

const (
	inventoriesKey = "inventories"
	linkField      = sessions.InventoryField
)

// Inventory is a saved server.
type Inventory struct {
	ID           string `json:"id"`
	Kind         string `json:"kind"` // inventory.NMS, one of the labs, or "" for NetBox
	Name         string `json:"name"`
	URL          string `json:"url"`
	TokenRef     string `json:"tokenRef"` // where the token is, never the token
	Pin          string `json:"pin"`      // a certificate that the user has accepted
	Filter       string `json:"filter"`
	Machines     bool   `json:"machines"`
	Group        string `json:"group"`        // folders by "site", by "role", or "" for none
	ByName       bool   `json:"byName"`       // connect to the name, not the address
	CredentialID string `json:"credentialId"` // for the folder when it is made
	FolderID     string `json:"folderId"`     // where the sessions are, once there are some
	User         string `json:"user"`         // of a lab; TokenRef is then the password
	Plain        bool   `json:"plain"`        // the user has agreed to a lab without encryption
}

// InventoryDevice is one that may become a session.
type InventoryDevice struct {
	Key    string `json:"key"`
	Name   string `json:"name"`
	Host   string `json:"host"`
	Folder string `json:"folder"`
	Info   string `json:"info"`
	Known  bool   `json:"known"` // there is a session with that name and address
	Off    bool   `json:"off"`   // a node in Cisco Modeling Labs that does not run
}

// InventoryChange is a session that is not as the server has it.
type InventoryChange struct {
	Session string `json:"session"`
	Name    string `json:"name"`
	Host    string `json:"host"`
	NewName string `json:"newName"`
	NewHost string `json:"newHost"`
}

type InventoryLeft struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// InventoryPreview is what an import would do.
type InventoryPreview struct {
	ID          string                 `json:"id"`
	Unlock      string                 `json:"unlock"` // the password manager to open first
	Certificate *inventory.Certificate `json:"certificate"`
	Folder      string                 `json:"folder"` // that exists already
	New         []InventoryDevice      `json:"new"`
	Changed     []InventoryChange      `json:"changed"`
	Gone        []InventoryLeft        `json:"gone"`
	Skipped     []InventoryLeft        `json:"skipped"`
	Same        int                    `json:"same"`
	Logins      []string               `json:"logins"` // that new sessions offer the equipment
	Plain       bool                   `json:"plain"`  // some have a console without encryption
}

// InventoryChoices are what the user has ticked.
type InventoryChoices struct {
	Add    []string `json:"add"`    // keys of devices
	Change []string `json:"change"` // sessions
	Plain  bool     `json:"plain"`  // the user agrees to consoles without encryption
}

type inventoryPlan struct {
	id, source string
	list       map[string]*sessions.Session // by key, in no folder yet
	folder     map[string]string            // its name, by key
	changes    map[string]inventoryMove
}

type inventoryMove struct {
	InventoryChange
	to *sessions.Session
}

// InventoryService makes sessions from the devices in NetBox and LibreNMS,
// and from the consoles of labs.
// Nothing is ever written there.
type InventoryService struct {
	c    *Core
	mu   sync.Mutex
	plan *inventoryPlan // what the user saw last

	seenMu sync.Mutex
	seen   map[string]labSeen // by source; see labs.go
}

func NewInventoryService(c *Core) *InventoryService { return &InventoryService{c: c} }

func (s *InventoryService) List(ctx context.Context) ([]Inventory, error) {
	return setting[Inventory](ctx, s.c, inventoriesKey)
}

func (s *InventoryService) check(ctx context.Context, x *Inventory) (err error) {
	x.Name = strings.TrimSpace(x.Name)
	if err := plainText(x.Name, 64, false); err != nil {
		return err
	}
	lab := inventory.Lab(x.Kind)
	if x.Kind != "" && x.Kind != inventory.NMS && !lab {
		return errors.New("unknown kind of server")
	}
	if x.Kind == inventory.NMS {
		x.Machines = false // it has no other list
	}
	if lab {
		x.Machines, x.ByName, x.User = false, false, strings.TrimSpace(x.User)
		if x.User != "" {
			if err := plainText(x.User, 256, false); err != nil {
				return err
			}
		}
		x.URL, err = inventory.LabAddress(x.URL, x.Plain)
	} else {
		x.User = ""
		x.URL, err = inventory.Address(x.URL)
	}
	if err != nil {
		return err
	}
	x.Plain = x.Plain && inventory.Open(x.URL) // it is not kept for another address
	if x.Filter, err = inventory.Filter(x.Kind, x.Filter); err != nil {
		return err
	}
	if x.TokenRef != "" {
		if err := s.c.Secrets.Validate(x.TokenRef); err != nil {
			return err
		}
	}
	if x.Group != "" && x.Group != "site" && x.Group != "role" || len(x.Pin) > 100 {
		return errors.New("a field is too long or contains control characters")
	}
	if x.CredentialID != "" {
		if _, err := s.c.Profiles.Get(ctx, x.CredentialID); err != nil {
			return fmt.Errorf("credential profile: %w", err)
		}
	}
	return nil
}

// refUsed tells whether something else than a profile uses a reference. If that
// cannot be read, it does.
func (c *Core) refUsed(ctx context.Context, ref string) bool {
	key, err := c.DB.Setting(ctx, "configKey")
	list, err2 := setting[Inventory](ctx, c, inventoriesKey)
	return err != nil || err2 != nil || key == ref || slices.ContainsFunc(list, func(x Inventory) bool { return x.TokenRef == ref })
}

// sameServer compares two addresses that have been checked.
func sameServer(a, b string) bool {
	x, err := url.Parse(a)
	y, err2 := url.Parse(b)
	return err == nil && err2 == nil && x.Scheme == y.Scheme && x.Host == y.Host
}

// Save saves a source. follow says that the user knows that the token goes to
// another server than before.
func (s *InventoryService) Save(ctx context.Context, x, before Inventory, follow bool) (*Inventory, error) {
	if err := s.check(ctx, &x); err != nil {
		return nil, err
	}
	s.c.desk.Lock()
	defer s.c.desk.Unlock()
	list, err := repair[Inventory](ctx, s.c, inventoriesKey)
	if err != nil {
		return nil, err
	}
	old := ""
	i := slices.IndexFunc(list, func(y Inventory) bool { return y.ID == x.ID })
	switch {
	case x.ID == "" && len(list) >= 50:
		return nil, errors.New("too many sources")
	case x.ID == "":
		x.ID, x.FolderID = uuid.NewString(), ""
		list = append(list, x)
	case i < 0:
		return nil, errors.New("the source was deleted in another window")
	case list[i].Kind != x.Kind:
		return nil, errors.New("unknown kind of server")
	case list[i] != before:
		return nil, errors.New("the source was changed in another window; close it and open it again")
	default:
		old, x.FolderID = list[i].TokenRef, list[i].FolderID
		if !sameServer(x.URL, list[i].URL) {
			if old != "" && x.TokenRef == old && !follow {
				return nil, errors.New("the token would be sent to another server than before; agree to that first")
			}
			if x.Pin == list[i].Pin {
				x.Pin = "" // it was for the other server
			}
		}
		list[i] = x
	}
	if err := NewSystemService(s.c).put(ctx, inventoriesKey, list); err != nil {
		return nil, err
	}
	s.c.Profiles.Forget(ctx, old)
	_ = s.c.DB.Audit(ctx, "inventory.saved", x.Name+" "+x.URL)
	return &x, nil
}

// Delete forgets a source. The sessions stay.
func (s *InventoryService) Delete(ctx context.Context, id string) error {
	s.c.desk.Lock()
	defer s.c.desk.Unlock()
	list, err := repair[Inventory](ctx, s.c, inventoriesKey)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(list, func(x Inventory) bool { return x.ID == id })
	if i < 0 {
		return nil
	}
	old := list[i].TokenRef
	list = slices.Delete(list, i, i+1)
	if err := NewSystemService(s.c).put(ctx, inventoriesKey, list); err != nil {
		return err
	}
	s.c.Profiles.Forget(ctx, old)
	changed("labs")
	return nil
}

func (s *InventoryService) find(ctx context.Context, id string) (*Inventory, error) {
	list, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].ID == id {
			return &list[i], nil
		}
	}
	return nil, errors.New("the source was deleted in another window")
}

// token fetches it just before it is used. master opens the password manager
// if it is locked; without one, its name is returned.
func (s *InventoryService) token(ctx context.Context, ref, master string) (token, locked string, err error) {
	if ref == "" {
		return "", "", nil
	}
	ctx = credentials.WithAsk(ctx, func(_ context.Context, u credentials.Unlock) (*credentials.Secret, error) {
		if master == "" {
			locked = u.Name
			if u.Detail != "" {
				return nil, errors.New(u.Detail)
			}
			return nil, credentials.ErrLocked
		}
		pw := credentials.NewSecret([]byte(master))
		master = "" // once
		return pw, nil
	})
	v, err := s.c.Secrets.Resolve(ctx, ref)
	if err != nil {
		if errors.Is(err, credentials.ErrLocked) {
			return "", locked, nil
		}
		return "", "", err
	}
	defer v.Wipe()
	return strings.Trim(v.Reveal(), "\r\n"), "", nil
}

// Fetch asks the server, and tells what an import would do. Nothing is changed.
func (s *InventoryService) Fetch(ctx context.Context, id, master string) (*InventoryPreview, error) {
	ctx, done, err := s.c.whileOpen(ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	v, err := s.fetch(ctx, id, master)
	if errors.Is(context.Cause(ctx), errLocked) {
		s.c.Lock() // if a password manager was being opened meanwhile
		return nil, errLocked
	}
	return v, err
}

func (s *InventoryService) fetch(ctx context.Context, id, master string) (*InventoryPreview, error) {
	if len(master) > 4096 {
		return nil, errors.New("the secret is empty or too long")
	}
	x, err := s.find(ctx, id)
	if err != nil {
		return nil, err
	}
	out := &InventoryPreview{New: []InventoryDevice{}, Changed: []InventoryChange{}, Gone: []InventoryLeft{}, Skipped: []InventoryLeft{}, Logins: []string{}}
	token, locked, err := s.token(ctx, x.TokenRef, master)
	if err != nil {
		return nil, err
	}
	if locked != "" {
		out.Unlock = locked
		return out, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if x.User == "" {
		token = strings.TrimSpace(token) // a password may begin or end with a space
	}
	_ = s.c.DB.Audit(ctx, "inventory.read", x.Name+" "+x.URL)
	devices, err := inventory.Fetch(ctx, inventory.Source{User: x.User, Plain: x.Plain, Kind: x.Kind, URL: x.URL, Filter: x.Filter, Machines: x.Machines, Pin: x.Pin}, token)
	if err != nil {
		if errors.As(err, &out.Certificate) {
			return out, nil
		}
		return nil, err
	}
	s.see(x, devices)
	folders, err := s.c.Sessions.Folders(ctx)
	if err != nil {
		return nil, err
	}
	for _, f := range folders {
		if f.ID == x.FolderID {
			out.Folder = f.Name
		}
	}
	all, err := s.c.Sessions.All(ctx)
	if err != nil {
		return nil, err
	}
	linked := map[string][]*sessions.Session{}
	for _, v := range all {
		if k := v.Meta[linkField]; k != "" {
			linked[k] = append(linked[k], v)
		}
	}
	known := s.c.Sessions.Known()
	consoles := map[[3]string]bool{} // all in a lab have the same address
	if inventory.Lab(x.Kind) {
		for _, v := range all {
			consoles[[3]string{v.Protocol, v.Name, x.place(v)}] = true
		}
		known = func(v *sessions.Session) bool { return consoles[[3]string{v.Protocol, v.Name, x.place(v)}] }
	}
	plan := &inventoryPlan{id: uuid.NewString(), source: id, list: map[string]*sessions.Session{}, folder: map[string]string{}, changes: map[string]inventoryMove{}}
	there := map[string]bool{}
	for _, d := range devices {
		there[d.Key] = true
		v := deviceSession(d, x.ByName)
		skip := func(why string) { out.Skipped = append(out.Skipped, InventoryLeft{d.Name, why}) }
		if d.Why != "" {
			skip(d.Why)
			continue
		}
		if v.Host == "" {
			skip("it has no primary address there")
			continue
		}
		if err := v.Check(); err != nil {
			skip(err.Error())
			continue
		}
		if have := linked[d.Key]; len(have) > 0 {
			for _, h := range have {
				if h.Name == v.Name && x.place(h) == x.place(v) {
					out.Same++
					continue
				}
				c := InventoryChange{h.ID, h.Name, x.place(h), v.Name, x.place(v)}
				plan.changes[h.ID] = inventoryMove{c, v}
				out.Changed = append(out.Changed, c)
				out.Plain = out.Plain || v.Protocol == sessions.ProtocolTelnet
			}
			continue
		}
		folder := map[string]string{"site": d.Site, "role": d.Role}[x.Group]
		plan.list[d.Key], plan.folder[d.Key] = v, folder
		info := []string{}
		for _, t := range []string{d.Site, d.Role, d.Model, d.Status} {
			if t != "" && t != folder {
				info = append(info, t)
			}
		}
		out.New = append(out.New, InventoryDevice{d.Key, v.Name, x.place(v), folder, strings.Join(info, " · "), known(v), x.Kind == inventory.CML && !d.Running})
		out.Plain = out.Plain || v.Protocol == sessions.ProtocolTelnet
	}
	for k, have := range linked {
		// The two kinds can have the same address, so each looks for its own.
		rest, ours := strings.CutPrefix(k, x.URL+"/")
		part := map[string]string{"": "dcim/", inventory.NMS: "device/", inventory.GNS3: "project/", inventory.EVE: "legacy/", inventory.CML: "lab/"}[x.Kind]
		if !ours || there[k] || !strings.HasPrefix(rest, part) && !(x.Machines && strings.HasPrefix(rest, "virtualization/")) {
			continue
		}
		for _, h := range have {
			out.Gone = append(out.Gone, InventoryLeft{h.Name, x.place(h)})
		}
	}
	slices.SortFunc(out.Gone, func(a, b InventoryLeft) int { return strings.Compare(a.Name, b.Name) })
	if out.Logins, err = s.logins(ctx, x, plan, folders); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.plan, out.ID = plan, plan.id
	return out, nil
}

// logins are what the new sessions will offer the equipment: the names of
// profiles and keys that their folders give them.
func (s *InventoryService) logins(ctx context.Context, x *Inventory, p *inventoryPlan, folders []sessions.Folder) ([]string, error) {
	out, names := []string{}, map[string]string{}
	profiles, err := s.c.Profiles.List(ctx)
	if err != nil {
		return nil, err
	}
	for _, v := range profiles {
		names[v.ID] = v.Name
	}
	login, err := s.login(ctx, x)
	if err != nil {
		return nil, err
	}
	add := func(t string) {
		if t != "" && !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	in := subfolders(x.FolderID, folders)
	seen := map[string]bool{}
	for k := range p.list {
		name := strings.ToLower(p.folder[k])
		if seen[name] || p.list[k].Protocol == sessions.ProtocolTelnet { // which offers none by itself
			continue
		}
		seen[name] = true
		at := in[name]
		if at == "" {
			at = in[""] // a new folder inherits
		}
		if at == "" {
			add(names[login])
		}
		e, err := s.c.Sessions.Effective(ctx, &sessions.Session{Protocol: sessions.ProtocolSSH, FolderID: at})
		if err != nil {
			return nil, err
		}
		if at != "" {
			add(names[e.CredentialID])
		}
		if _, print, ok := strings.Cut(e.Key, ":SHA256:"); ok {
			add("SSH SHA256:" + print)
		} else {
			add(e.Key)
		}
	}
	slices.Sort(out)
	return out, nil
}

// subfolders gives the folders of a source by name, with itself as "".
func subfolders(root string, folders []sessions.Folder) map[string]string {
	in := map[string]string{}
	for _, f := range folders {
		name := strings.ToLower(f.Name)
		switch {
		case root == "":
		case f.ID == root:
			in[""] = f.ID
		case f.ParentID == root && in[name] == "":
			in[name] = f.ID
		}
	}
	return in
}

// deviceSession decides as little as possible: SSH, with nothing that the
// user would have to agree to.
func deviceSession(d inventory.Device, byName bool) *sessions.Session {
	v := &sessions.Session{Name: d.Name, Protocol: sessions.ProtocolSSH, Host: d.Address, Tags: slices.Compact(slices.Sorted(slices.Values(d.Tags))), Meta: map[string]string{linkField: d.Key}}
	if byName {
		v.Host = d.Host
	}
	if d.Protocol != "" {
		v.Protocol, v.Settings.RemoteCommand = d.Protocol, d.Command
		if d.Port != 0 {
			v.Settings.Port = &d.Port
		}
		if d.User != "" {
			v.Settings.Username = &d.User
		}
	}
	about := []string{}
	for _, t := range []string{d.Model, d.Role} {
		if t != "" {
			about = append(about, t)
		}
	}
	v.Description = strings.Join(about, ", ")
	for k, t := range map[string]string{"site": d.Site, "platform": d.Platform, "rack": d.Rack} {
		if t != "" {
			v.Meta[k] = t
		}
	}
	if d.Kind != "" {
		v.Settings.DeviceKind = &d.Kind
	}
	return v
}

// place is where a session goes: its address, with what tells the consoles of a
// lab from each other.
func (x *Inventory) place(v *sessions.Session) string {
	switch {
	case !inventory.Lab(x.Kind):
	case v.Settings.RemoteCommand != "":
		return v.Host + " " + strings.TrimPrefix(v.Settings.RemoteCommand, "open ")
	case v.Settings.Port != nil:
		return net.JoinHostPort(v.Host, strconv.Itoa(*v.Settings.Port))
	}
	return v.Host
}

// allow marks a console without encryption as one that may be used, which the
// user must have agreed to.
func allow(v *sessions.Session, plain bool) error {
	if v.Protocol != sessions.ProtocolTelnet {
		return nil
	}
	if !plain {
		return errors.New("the consoles have no encryption; agree to that first")
	}
	v.Settings.AllowPlaintext = true
	return nil
}

// Import does what the user ticked in the preview called id. It returns how
// many sessions were made and changed.
func (s *InventoryService) Import(ctx context.Context, id string, c InventoryChoices) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.plan
	if p == nil || p.id != id {
		return 0, errors.New("the list has been fetched again since; look at it once more")
	}
	s.c.desk.Lock()
	defer s.c.desk.Unlock()
	x, err := s.find(ctx, p.source)
	if err != nil {
		return 0, err
	}
	var list []*sessions.Session
	var folders []sessions.Folder
	if len(c.Add) > 0 {
		have, err := s.c.Sessions.Folders(ctx)
		if err != nil {
			return 0, err
		}
		if !slices.ContainsFunc(have, func(f sessions.Folder) bool { return f.ID == x.FolderID }) {
			root := sessions.Folder{ID: uuid.NewString(), Name: x.Name}
			login, err := s.login(ctx, x)
			if err != nil {
				return 0, err
			}
			if login != "" {
				if _, err := s.c.Profiles.Get(ctx, login); err != nil {
					return 0, fmt.Errorf("credential profile: %w", err)
				}
				root.Settings.CredentialID = &login
			}
			x.FolderID, folders = root.ID, append(folders, root)
		}
		in := subfolders(x.FolderID, have)
		in[""] = x.FolderID
		all, err := s.c.Sessions.All(ctx)
		if err != nil {
			return 0, err
		}
		done := map[string]bool{} // also what has got a session since
		for _, v := range all {
			done[v.Meta[linkField]] = true
		}
		for _, k := range c.Add {
			v := p.list[k]
			if v == nil || done[k] {
				return 0, errors.New("the list has been fetched again since; look at it once more")
			}
			done[k] = true
			name := strings.ToLower(p.folder[k])
			if in[name] == "" {
				f := sessions.Folder{ID: uuid.NewString(), ParentID: x.FolderID, Name: p.folder[k]}
				in[name], folders = f.ID, append(folders, f)
			}
			one := *v
			one.FolderID = in[name]
			if err := allow(&one, c.Plain); err != nil {
				return 0, err
			}
			list = append(list, &one)
		}
	}
	for _, sid := range c.Change {
		n, ok := p.changes[sid]
		if !ok {
			return 0, errors.New("the list has been fetched again since; look at it once more")
		}
		v, err := s.c.Sessions.Get(ctx, sid)
		if err != nil {
			return 0, fmt.Errorf("%s: %w", n.Name, err)
		}
		if v.Name != n.Name || x.place(v) != n.Host {
			return 0, fmt.Errorf("%s was changed since; fetch the list again", n.Name)
		}
		v.Name, v.Host = n.to.Name, n.to.Host
		if inventory.Lab(x.Kind) {
			v.Protocol, v.Settings.RemoteCommand = n.to.Protocol, n.to.Settings.RemoteCommand
			if n.to.Settings.Port != nil {
				v.Settings.Port = n.to.Settings.Port
			}
			if err := allow(v, c.Plain); err != nil {
				return 0, err
			}
		}
		list = append(list, v)
	}
	if len(list) == 0 {
		return 0, errors.New("nothing is chosen")
	}
	if err := s.c.Sessions.Place(ctx, folders, list); err != nil {
		return 0, err
	}
	s.plan = nil // a second time would make them twice
	for _, v := range list {
		if v.Settings.AllowPlaintext {
			_ = s.c.DB.Audit(ctx, "session.plaintext", v.Name+" "+x.place(v))
		}
	}
	_ = s.c.DB.Audit(ctx, "inventory.imported", fmt.Sprintf("%d new, %d changed from %s", len(c.Add), len(c.Change), x.Name))
	changed("sessions")
	sources, err := repair[Inventory](ctx, s.c, inventoriesKey)
	if err != nil {
		return len(list), err
	}
	for i := range sources {
		if sources[i].ID == x.ID {
			sources[i].FolderID = x.FolderID
		}
	}
	if err := NewSystemService(s.c).put(ctx, inventoriesKey, sources); err != nil {
		return len(list), err
	}
	changed("labs") // the folder is known now
	return len(list), nil
}
