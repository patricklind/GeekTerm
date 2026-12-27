package app

import (
	"context"
	"testing"

	"github.com/geekterm/geekterm/internal/credentials"
	"github.com/geekterm/geekterm/internal/sessions"
)

func TestTemplates(t *testing.T) {
	ctx, c := context.Background(), core(t)
	s := NewSystemService(c)
	login := &credentials.Profile{Name: "admin", Username: "root"}
	if err := c.Profiles.Save(ctx, login); err != nil {
		t.Fatal(err)
	}
	port := 2222
	x := sessions.Session{ID: "1", FolderID: "2", Name: "r1", Host: "10.0.0.1", Protocol: "ssh", Favorite: true, Tags: []string{"core"}, Meta: map[string]string{"rack": "4", sessions.InventoryField: "9"},
		Settings: sessions.Settings{Port: &port, CredentialID: &login.ID, LegacyAlgorithms: true}}
	if err := s.SaveTemplate(ctx, Template{Name: " Core ", Session: x}); err != nil {
		t.Fatal(err)
	}
	list, err := s.Templates(ctx)
	if err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	y := list[0].Session
	if list[0].Name != "Core" || y.ID != "" || y.FolderID != "" || y.Host != "" || y.Name != "" || y.Favorite || y.Settings.LegacyAlgorithms || y.Meta[sessions.InventoryField] != "" ||
		y.Meta["rack"] != "4" || *y.Settings.Port != 2222 || *y.Settings.CredentialID != login.ID || y.Tags[0] != "core" {
		t.Errorf("%+v", y)
	}
	if s.SaveTemplate(ctx, Template{Name: "CORE", Session: x}) == nil || s.SaveTemplate(ctx, Template{Name: "", Session: x}) == nil || s.SaveTemplate(ctx, Template{ID: "gone", Name: "b", Session: x}) == nil {
		t.Error("a bad template was saved")
	}
	bad := 99999
	if s.SaveTemplate(ctx, Template{Name: "bad", Session: sessions.Session{Protocol: "ssh", Settings: sessions.Settings{Port: &bad}}}) == nil {
		t.Error("a bad port")
	}
	for _, p := range []sessions.Session{{Protocol: "telnet", Settings: sessions.Settings{AllowPlaintext: true}}, {Protocol: "tcp"}, {Protocol: "serial", Host: "COM3"}, {Protocol: "local"}} {
		if err := s.SaveTemplate(ctx, Template{Name: p.Protocol, Session: p}); err != nil {
			t.Error(p.Protocol, err)
		}
	}
	gone := "gone"
	x.Settings.JumpHostID, x.Settings.Proxy, x.Settings.ProxyCredentialID = &gone, new("socks5://p:1"), &login.ID
	x.Settings.LoginSteps = []sessions.LoginStep{{Wait: "Password:", Send: sessions.SendPassword, CredentialID: login.ID}}
	if err := c.Profiles.Delete(ctx, login.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveTemplate(ctx, Template{ID: list[0].ID, Name: "Core 2", Session: x}); err != nil {
		t.Fatal(err)
	}
	list, _ = s.Templates(ctx)
	if len(list) != 5 || list[0].Name != "Core 2" || list[0].Session.Settings.CredentialID != nil {
		t.Errorf("%+v", list)
	}
	if y := list[0].Session.Settings; *y.JumpHostID != "?" || y.ProxyCredentialID != nil || y.LoginSteps[0].CredentialID != "" {
		t.Errorf("%+v", y)
	}
	for _, l := range list {
		if l.Session.Settings.AllowPlaintext || (l.Name == "serial") != (l.Session.Host == "COM3") {
			t.Errorf("%+v", l)
		}
		if err := s.DeleteTemplate(ctx, l.ID); err != nil {
			t.Error(err)
		}
	}
	if list, _ = s.Templates(ctx); len(list) != 0 {
		t.Error(list)
	}
}
