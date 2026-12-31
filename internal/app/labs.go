package app

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/geekterm/geekterm/internal/inventory"
	"github.com/geekterm/geekterm/internal/sessions"
)

// labSeen is what a server of Cisco Modeling Labs last told about its nodes. It
// is kept in memory only: after a restart nothing is known until it is asked.
type labSeen struct {
	url   string
	at    time.Time
	nodes map[string]LabNode // by the key of the device
}

// LabNode is how a node was when the server was last asked.
type LabNode struct {
	State   string `json:"state"` // as the server says it, or "" when it has no such node
	Running bool   `json:"running"`
	At      int64  `json:"at"`
}

// LabFolder is the folder with the consoles of one server.
type LabFolder struct {
	Source string `json:"source"`
	Folder string `json:"folder"`
}

// Labs is what the session list shows about the nodes of Cisco Modeling Labs.
type Labs struct {
	Folders []LabFolder        `json:"folders"`
	Nodes   map[string]LabNode `json:"nodes"` // by session
}

// LabRefresh is what came of asking a server again. If the password manager is
// locked or the certificate is unknown, only that is told.
type LabRefresh struct {
	Unlock      string                 `json:"unlock"`
	Certificate *inventory.Certificate `json:"certificate"`
	Running     int                    `json:"running"` // nodes with a console
	Added       int                    `json:"added"`   // sessions
}

func (s *InventoryService) see(x *Inventory, devices []inventory.Device) {
	if x.Kind != inventory.CML {
		return
	}
	now := labSeen{url: x.URL, at: time.Now(), nodes: map[string]LabNode{}}
	for _, d := range devices {
		now.nodes[d.Key] = LabNode{State: d.Status, Running: d.Running, At: now.at.Unix()}
	}
	s.seenMu.Lock()
	if s.seen == nil {
		s.seen = map[string]labSeen{}
	}
	s.seen[x.ID] = now
	s.seenMu.Unlock()
	changed("labs")
}

// Labs tells what is known, and asks no server.
func (s *InventoryService) Labs(ctx context.Context) (*Labs, error) {
	out := &Labs{Folders: []LabFolder{}, Nodes: map[string]LabNode{}}
	list, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	known := []labSeen{}
	s.seenMu.Lock()
	for _, x := range list {
		if x.Kind != inventory.CML {
			continue
		}
		if x.FolderID != "" {
			out.Folders = append(out.Folders, LabFolder{x.ID, x.FolderID})
		}
		if v, ok := s.seen[x.ID]; ok && v.url == x.URL {
			known = append(known, v)
		}
	}
	s.seenMu.Unlock()
	if len(known) == 0 {
		return out, nil
	}
	all, err := s.c.Sessions.All(ctx)
	if err != nil {
		return nil, err
	}
	for _, v := range all {
		key := v.Meta[linkField]
		for _, k := range known {
			if n, ok := k.nodes[key]; ok {
				out.Nodes[v.ID] = n
				break
			}
			if strings.HasPrefix(key, k.url+"/lab/") {
				out.Nodes[v.ID] = LabNode{At: k.at.Unix()}
			}
		}
	}
	return out, nil
}

// Refresh asks a server of Cisco Modeling Labs which nodes run, and makes
// sessions of those that have none. Sessions are never removed. One whose lab
// or node has another name now gets the new command, on the same server only.
func (s *InventoryService) Refresh(ctx context.Context, id, master string) (*LabRefresh, error) {
	x, err := s.find(ctx, id)
	if err != nil {
		return nil, err
	}
	if x.Kind != inventory.CML {
		return nil, errors.New("unknown kind of server")
	}
	ctx, done, err := s.c.whileOpen(ctx) // to the end, so that nothing is saved after locking
	if err != nil {
		return nil, err
	}
	defer done()
	p, err := s.Fetch(ctx, id, master)
	if err != nil {
		return nil, err
	}
	out := &LabRefresh{Unlock: p.Unlock, Certificate: p.Certificate}
	if p.Unlock != "" || p.Certificate != nil {
		return out, nil
	}
	c := InventoryChoices{Add: []string{}, Change: s.renamed(p)}
	for _, d := range p.New {
		if !d.Off && !d.Known {
			c.Add = append(c.Add, d.Key)
		}
	}
	s.seenMu.Lock()
	for _, n := range s.seen[id].nodes {
		if n.Running {
			out.Running++
		}
	}
	s.seenMu.Unlock()
	if len(c.Add)+len(c.Change) == 0 {
		return out, nil
	}
	if _, err := s.Import(ctx, p.ID, c); err != nil {
		return nil, err
	}
	out.Added = len(c.Add)
	return out, nil
}

// renamed finds the sessions in a preview whose command has changed, and lets
// them keep a name that the user has given them.
func (s *InventoryService) renamed(p *InventoryPreview) []string {
	out := []string{}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.plan == nil || s.plan.id != p.ID {
		return out // Import tells
	}
	for _, c := range p.Changed {
		host, command, _ := strings.Cut(c.Host, " ")
		newHost, newCommand, _ := strings.Cut(c.NewHost, " ")
		if host != newHost || command == newCommand || !strings.HasSuffix(command, "/0") {
			continue // also a line of the node that the user has chosen
		}
		if !strings.HasSuffix(command, "/"+c.Name+"/0") {
			m := s.plan.changes[c.Session]
			to := *m.to // others can share it
			to.Name, m.to = c.Name, &to
			s.plan.changes[c.Session] = m
		}
		out = append(out, c.Session)
	}
	return out
}

// login is the credential profile for the folder of a source. A console of
// Cisco Modeling Labs is reached with the login of the server itself, so
// without a choice it is the one that the user has given a session to the same
// server, port and user. One that goes another way there does not count: the
// same address can be another computer without that way.
func (s *InventoryService) login(ctx context.Context, x *Inventory) (string, error) {
	if x.CredentialID != "" || x.Kind != inventory.CML || x.User == "" {
		return x.CredentialID, nil
	}
	at, err := url.Parse(x.URL)
	if err != nil {
		return "", err
	}
	all, err := s.c.Sessions.All(ctx)
	if err != nil {
		return "", err
	}
	found := []string{}
	for _, v := range all {
		if v.Protocol != sessions.ProtocolSSH || !strings.EqualFold(v.Host, at.Hostname()) || v.Settings.RemoteCommand != "" {
			continue
		}
		e, err := s.c.Sessions.Effective(ctx, v)
		if err != nil {
			return "", err
		}
		if e.CredentialID == "" || e.JumpHostID != "" || e.Proxy != "" || e.ProxyCommand != "" {
			continue
		}
		p, err := s.c.Profiles.Get(ctx, e.CredentialID)
		if err != nil {
			return "", err
		}
		user := e.Username
		if user == "" || e.ProfileFirst && (p.Username != "" || p.UsernameRef != "") {
			user = p.Username // "" when only the password manager knows it
		}
		if user == x.User && (e.Port == 0 || e.Port == 22) && !slices.Contains(found, e.CredentialID) {
			found = append(found, e.CredentialID)
		}
	}
	if len(found) != 1 { // none, or it is not known which
		return "", nil
	}
	return found[0], nil
}
