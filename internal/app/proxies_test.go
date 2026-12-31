package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/geekterm/geekterm/internal/credentials"
	"github.com/geekterm/geekterm/internal/sessions"
	"github.com/geekterm/geekterm/internal/transfer"
)

func TestSavedProxies(t *testing.T) {
	ctx := context.Background()
	c, err := NewCore(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	s := NewSystemService(c)
	login := &credentials.Profile{Name: "Proxy login", Username: "me"}
	if err := c.Profiles.Save(ctx, login); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []sessions.Proxy{{Name: "", Address: "socks5://p"}, {Name: "x", Address: "ftp://p"}, {Name: "x", Address: "http://me:secret@p"}, {Name: "x", Address: "socks5://p", CredentialID: "gone"}, {ID: "gone", Name: "x", Address: "socks5://p"}} {
		if _, err := s.SaveProxy(ctx, bad, sessions.Proxy{}); err == nil {
			t.Errorf("%+v was saved", bad)
		}
	}
	p, err := s.SaveProxy(ctx, sessions.Proxy{Name: " Office ", Address: "socks5://proxy.example:1080", CredentialID: login.ID}, sessions.Proxy{})
	if err != nil || p.Name != "Office" {
		t.Fatal(p, err)
	}
	if _, err := s.SaveProxy(ctx, sessions.Proxy{Name: "OFFICE", Address: "http://other"}, sessions.Proxy{}); err == nil {
		t.Error("two with one name")
	}

	// A folder can choose it for its sessions; a login of its own is dropped.
	ref := sessions.ProxyRef(p.ID)
	f, err := c.Sessions.SaveFolder(ctx, sessions.Folder{Name: "Far away", Settings: sessions.Settings{Proxy: &ref, ProxyCredentialID: &login.ID}})
	if err != nil || f.Settings.ProxyCredentialID != nil {
		t.Fatal(f, err)
	}
	x := &sessions.Session{Name: "sw1", Protocol: "ssh", Host: "10.0.0.1", FolderID: f.ID}
	if err := c.Sessions.Save(ctx, x); err != nil {
		t.Fatal(err)
	}
	if e, err := c.Sessions.Effective(ctx, x); err != nil || e.Proxy != ref {
		t.Error(e.Proxy, err)
	}
	if err := s.DeleteProxy(ctx, p.ID); err == nil || !strings.Contains(err.Error(), "used by 1") {
		t.Error(err)
	}
	if err := NewCredentialService(c).Delete(ctx, login.ID); err == nil || !strings.Contains(err.Error(), "Office") {
		t.Error(err)
	}

	// A file has the address, and the name to find it again here.
	list, _ := s.Proxies(ctx)
	b, _, err := transfer.Export(ctx, c.Sessions, c.Profiles, list, "")
	if err != nil || !strings.Contains(string(b), "socks5://proxy.example:1080") || !strings.Contains(string(b), `"proxyName": "Office"`) || !strings.Contains(string(b), `"proxyLogin": "Proxy login"`) || strings.Contains(string(b), p.ID) {
		t.Fatalf("%s %v", b, err)
	}
	in := func(mine []sessions.Proxy, profiles bool) sessions.Settings {
		t.Helper()
		path := t.TempDir() + "/x.json"
		if err := writeFile(path, b); err != nil {
			t.Fatal(err)
		}
		plan, err := transfer.Read(path)
		if err != nil {
			t.Fatal(err)
		}
		name := t.Name() + path
		if _, err := plan.Apply(ctx, c.Sessions, c.Profiles, transfer.Choices{Folder: name[max(0, len(name)-60):], Profiles: profiles, Proxies: mine}); err != nil {
			t.Fatal(err)
		}
		folders, _ := c.Sessions.Folders(ctx)
		var last sessions.Settings
		for _, f := range folders {
			if f.Name == "Far away" && f.ParentID != "" {
				last = f.Settings
				_ = c.Sessions.DeleteFolder(ctx, f.ParentID)
			}
		}
		return last
	}
	if got := in(list, true); got.Proxy == nil || *got.Proxy != ref || got.ProxyCredentialID != nil {
		t.Errorf("the same proxy was not found: %+v", got)
	}
	moved := []sessions.Proxy{{ID: p.ID, Name: "Office", Address: "socks5://elsewhere:1080", CredentialID: login.ID}}
	for _, got := range []sessions.Settings{in(moved, true), in(nil, true), in(list, false)} {
		if got.Proxy == nil || *got.Proxy != "socks5://proxy.example:1080" {
			t.Errorf("%+v", got)
		}
	}

	// One that is gone stops the session; it must not connect directly.
	if err := s.put(ctx, "proxies", []sessions.Proxy{}); err != nil {
		t.Fatal(err)
	}
	if err := c.Engine.Unattended(ctx, x.ID, nil); err == nil || err.Error() != sessions.ErrNoProxy.Error() {
		t.Error(err)
	}
	if _, err := c.Proxy(ctx, p.ID); !errors.Is(err, sessions.ErrNoProxy) {
		t.Error(err)
	}
}
