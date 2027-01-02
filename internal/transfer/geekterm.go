package transfer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"

	"github.com/geekterm/geekterm/internal/credentials"
	"github.com/geekterm/geekterm/internal/sessions"
)

const (
	format  = "geekterm-sessions"
	version = 1
)

// file is GeekTerm's own format. Logins are the names of profiles; neither
// the profiles nor their references are in it.
type file struct {
	Format   string        `json:"format"`
	Version  int           `json:"version"`
	Folders  []fileFolder  `json:"folders"`
	Sessions []fileSession `json:"sessions"`
}

type fileLogin struct {
	Login      *string `json:"login,omitempty"`
	ProxyLogin *string `json:"proxyLogin,omitempty"`
	ProxyName  string  `json:"proxyName,omitempty"` // of a saved one; its address is in the settings
}

type fileFolder struct {
	ID       string            `json:"id"`
	ParentID string            `json:"parentId,omitempty"`
	Name     string            `json:"name"`
	Settings sessions.Settings `json:"settings"`
	fileLogin
}

type fileSession struct {
	sessions.Session
	fileLogin
	// HadProxyCommand tells that there was one. The command itself can hold a
	// password and stays here.
	HadProxyCommand bool `json:"hadProxyCommand,omitempty"`
	// HadLoginSteps tells the same of the login steps.
	HadLoginSteps bool `json:"hadLoginSteps,omitempty"`
}

// Export writes a folder with everything below it, or all sessions when
// folderID is "". What the sessions need from outside the folder, inherited
// settings and jump hosts, comes along.
func Export(ctx context.Context, st *sessions.Store, prof *credentials.Store, proxies []sessions.Proxy, folderID string) ([]byte, int, error) {
	folders, all, err := below(ctx, st, folderID)
	if err != nil {
		return nil, 0, err
	}
	list, err := prof.List(ctx)
	if err != nil {
		return nil, 0, err
	}
	names := map[string]string{}
	for _, p := range list {
		names[p.ID] = p.Name
	}
	logins := func(s *sessions.Settings) fileLogin {
		name := func(id *string) *string {
			if id == nil {
				return nil
			}
			n := names[*id]
			return &n
		}
		l := fileLogin{Login: name(s.CredentialID)}
		if s.Proxy != nil {
			// The address goes along, as the other computer does not have the
			// saved one. One that is gone stays as it is, and stops there too.
			id, saved := sessions.SavedProxy(*s.Proxy)
			for i := range proxies {
				if x := proxies[i]; saved && x.ID == id {
					s.Proxy, s.ProxyCredentialID, l.ProxyName = &x.Address, nil, x.Name
					if x.CredentialID != "" {
						s.ProxyCredentialID = &x.CredentialID
					}
				}
			}
		}
		l.ProxyLogin = name(s.ProxyCredentialID)
		s.CredentialID, s.ProxyCredentialID = nil, nil
		return l
	}
	out := file{Format: format, Version: version, Folders: []fileFolder{}, Sessions: []fileSession{}}
	for _, f := range folders {
		l := logins(&f.Settings)
		out.Folders = append(out.Folders, fileFolder{f.ID, f.ParentID, f.Name, f.Settings, l})
	}
	for _, s := range all {
		x := fileSession{Session: *s, HadProxyCommand: s.Settings.ProxyCommand != "", HadLoginSteps: len(s.Settings.LoginSteps) > 0}
		x.Meta = maps.Clone(x.Meta) // the store has the same map
		delete(x.Meta, sessions.InventoryField)
		x.fileLogin = logins(&x.Settings)
		x.Settings.ProxyCommand, x.Settings.LoginSteps, x.Settings.PromptNames = "", nil, nil
		out.Sessions = append(out.Sessions, x)
	}
	b, err := json.MarshalIndent(out, "", "  ")
	return append(b, '\n'), len(all), err
}

// below gives a folder with everything in it and what that needs, or all when
// folderID is "".
func below(ctx context.Context, st *sessions.Store, folderID string) ([]sessions.Folder, []*sessions.Session, error) {
	folders, err := st.Folders(ctx)
	if err != nil {
		return nil, nil, err
	}
	all, err := st.All(ctx)
	if err != nil {
		return nil, nil, err
	}
	if folderID != "" {
		parent := map[string]string{}
		for _, f := range folders {
			parent[f.ID] = f.ParentID
		}
		if _, ok := parent[folderID]; !ok {
			return nil, nil, fmt.Errorf("folder: %w", sessions.ErrNotFound)
		}
		inside := func(id string) bool {
			for ; id != ""; id = parent[id] {
				if id == folderID {
					return true
				}
			}
			return false
		}
		p := &Plan{Folders: folders, Sessions: all}
		folders, all = p.without(func(s *sessions.Session) bool { return !inside(s.FolderID) })
	}
	if len(all) == 0 {
		return nil, nil, errors.New("there are no sessions to export")
	}
	return folders, all, nil
}

func readJSON(b []byte, name string) (*Plan, error) {
	var in file
	if err := json.Unmarshal(b, &in); err != nil || in.Format != format {
		return nil, errors.New("this file was not exported from GeekTerm")
	}
	if in.Version != version {
		return nil, errors.New("the file was made by a newer version of GeekTerm")
	}
	p := newPlan("geekterm", name)
	for _, f := range in.Folders {
		p.logins[f.ID] = login{profile: f.Login, proxyProfile: f.ProxyLogin, proxy: f.ProxyName}
		p.Folders = append(p.Folders, sessions.Folder{ID: f.ID, ParentID: f.ParentID, Name: f.Name, Settings: f.Settings})
	}
	for i := range in.Sessions {
		s := &in.Sessions[i]
		p.logins[s.ID] = login{profile: s.Login, proxyProfile: s.ProxyLogin, proxy: s.ProxyName}
		if s.HadProxyCommand && s.Settings.ProxyCommand == "" {
			p.left(NoCommand, s.Name, "")
		}
		if s.HadLoginSteps && len(s.Settings.LoginSteps) == 0 {
			p.left(NoSteps, s.Name, "")
		}
		p.Sessions = append(p.Sessions, &s.Session)
	}
	return p, nil
}
