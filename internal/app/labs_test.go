package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/credentials"
	"github.com/geekterm/geekterm/internal/sessions"
	"github.com/geekterm/geekterm/internal/testssh"
	"github.com/zalando/go-keyring"
	"golang.org/x/crypto/ssh"
)

// The consoles of a lab become Telnet sessions, but only when the user agrees
// to that, and follow it when it gives them other ports.
func TestInventoryGNS3(t *testing.T) {
	keyring.MockInit()
	ctx := t.Context()
	c, err := NewCore(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	node := func(id string, port any, kind string) map[string]any {
		return map[string]any{"node_id": id, "name": "R" + id, "node_type": "iou", "status": "started", "console": port, "console_host": "0.0.0.0", "console_type": kind}
	}
	nodes := map[string][]map[string]any{"p1": {node("1", 5001, "telnet"), node("2", 5002, "telnet"), node("3", 5003, "vnc")}, "p2": {node("1", 5011, "telnet")}}
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var v any
		switch r.URL.Path {
		case "/v2/projects":
			v = []map[string]any{{"project_id": "p1", "name": "Campus", "status": "opened"}, {"project_id": "p2", "name": "WAN", "status": "opened"}}
		case "/v2/projects/p1/nodes", "/v2/projects/p2/nodes":
			v = nodes[strings.Split(r.URL.Path, "/")[3]]
		default:
			w.WriteHeader(404)
			return
		}
		json.NewEncoder(w).Encode(v)
	}))
	defer web.Close()
	s := NewInventoryService(c)
	open := "http" + "://gns3.example:3080"
	if _, err := s.Save(ctx, Inventory{Name: "x", Kind: "gns3", URL: open}, Inventory{}, false); err == nil {
		t.Error("a lab without encryption was saved without a yes")
	}
	x, err := s.Save(ctx, Inventory{Name: "x", Kind: "gns3", URL: open, Plain: true, User: " lab "}, Inventory{}, false)
	if err != nil || !x.Plain || x.User != "lab" {
		t.Fatal(x, err)
	}
	x, err = s.Save(ctx, Inventory{Name: "GNS3", Kind: "gns3", URL: web.URL, Group: "site", Plain: true, ByName: true}, Inventory{}, false)
	if err != nil || x.Plain || x.ByName {
		t.Fatal("a yes that is not needed was kept", x, err)
	}
	p, err := s.Fetch(ctx, x.ID, "")
	if err != nil || len(p.New) != 3 || len(p.Skipped) != 1 || !p.Plain || len(p.Logins) != 0 || p.New[0].Host != "127.0.0.1:5001" || p.New[0].Folder != "Campus" {
		t.Fatalf("%+v %v", p, err)
	}
	add := []string{p.New[0].Key, p.New[1].Key, p.New[2].Key}
	if _, err := s.Import(ctx, p.ID, InventoryChoices{Add: add}); err == nil || !strings.Contains(err.Error(), "no encryption") {
		t.Fatal(err)
	}
	if n, err := s.Import(ctx, p.ID, InventoryChoices{Add: add, Plain: true}); n != 3 || err != nil {
		t.Fatal(n, err)
	}
	get := func(key string) *sessions.Session {
		all, _ := c.Sessions.All(ctx)
		for _, v := range all {
			if v.Meta[linkField] == key {
				return v
			}
		}
		t.Fatal(key)
		return nil
	}
	if v := get(add[0]); v.Protocol != "telnet" || *v.Settings.Port != 5001 || !v.Settings.AllowPlaintext || *v.Settings.DeviceKind != "ios" {
		t.Errorf("%+v", v)
	}
	// The same again is no change. Then one moves, one stops and one is gone.
	if p, err = s.Fetch(ctx, x.ID, ""); err != nil || p.Same != 3 || p.Plain || len(p.Changed)+len(p.New)+len(p.Gone) != 0 {
		t.Fatalf("%+v %v", p, err)
	}
	nodes["p1"][0]["console"], nodes["p1"][1]["console"], nodes["p2"] = 5009, nil, []map[string]any{}
	if p, err = s.Fetch(ctx, x.ID, ""); err != nil || len(p.Changed) != 1 || p.Changed[0].NewHost != "127.0.0.1:5009" || !p.Plain || len(p.Gone) != 1 || len(p.Skipped) != 2 {
		t.Fatalf("%+v %v", p, err)
	}
	change := InventoryChoices{Change: []string{p.Changed[0].Session}}
	if _, err := s.Import(ctx, p.ID, change); err == nil {
		t.Error("it moved without a yes")
	}
	change.Plain = true
	if n, err := s.Import(ctx, p.ID, change); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	if v := get(add[0]); *v.Settings.Port != 5009 || v.Host != "127.0.0.1" {
		t.Errorf("%+v", v)
	}
}

// A console of Cisco Modeling Labs is a command on its SSH server.
func TestInventoryCML(t *testing.T) {
	x := newQuiet(t)
	ran := make(chan string, 4)
	srv := testssh.Start(t, testssh.Options{Password: x.pw, Exec: func(cmd string, c ssh.Channel) uint32 {
		ran <- cmd
		c.Write([]byte("Router#"))
		return 0
	}})
	title := "Lab 1"
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := map[string]any{
			"/api/v0/authenticate":              "tok",
			"/api/v0/labs":                      []string{"l1"},
			"/api/v0/labs/l1/topology":          map[string]any{"lab": map[string]any{"title": title}, "nodes": []any{map[string]any{"id": "n1", "label": "R 1", "node_definition": "iosv"}}},
			"/api/v0/labs/l1/lab_element_state": map[string]any{"nodes": map[string]any{"n1": "BOOTED"}},
		}[r.URL.Path]
		json.NewEncoder(w).Encode(v)
	}))
	defer web.Close()
	s := NewInventoryService(x.c)
	src, err := s.Save(x.ctx, Inventory{Name: "CML", Kind: "cml", URL: web.URL, User: "lab", Group: "site"}, Inventory{}, false)
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.Fetch(x.ctx, src.ID, "")
	if err != nil || len(p.New) != 1 || p.Plain || p.New[0].Host != "127.0.0.1 /Lab 1/R 1/0" {
		t.Fatalf("%+v %v", p, err)
	}
	if _, err := s.Import(x.ctx, p.ID, InventoryChoices{Add: []string{p.New[0].Key}}); err != nil {
		t.Fatal(err)
	}
	title = "Lab 2" // the lab gets another name
	if p, err = s.Fetch(x.ctx, src.ID, ""); err != nil || len(p.Changed) != 1 {
		t.Fatalf("%+v %v", p, err)
	}
	id := p.Changed[0].Session
	if _, err := s.Import(x.ctx, p.ID, InventoryChoices{Change: []string{id}}); err != nil {
		t.Fatal(err)
	}
	v, err := x.c.Sessions.Get(x.ctx, id)
	if err != nil || v.Protocol != "ssh" || *v.Settings.Username != "lab" || v.Settings.AllowPlaintext {
		t.Fatalf("%+v %v", v, err)
	}
	v.Settings.Port = &srv.Port // the test server is not on 22
	if err := x.c.Sessions.Save(x.ctx, v); err != nil {
		t.Fatal(err)
	}
	if w := x.open(id); w.failed != "" {
		t.Fatal(w.failed)
	}
	if got := <-ran; got != "open /Lab 2/R 1/0" {
		t.Errorf("%q", got)
	}
}

// Refresh makes sessions of the nodes that run, tells how they all are, and
// removes nothing.
func TestLabRefresh(t *testing.T) {
	x := newQuiet(t)
	title, states := "Lab 1", map[string]any{"n1": "BOOTED", "n2": "STOPPED", "n3": "STARTED"}
	nodes := []any{}
	for id, name := range map[string]string{"n1": "R1", "n2": "R2", "n3": "R3"} {
		nodes = append(nodes, map[string]any{"id": id, "label": name, "node_definition": "iosv"})
	}
	var reads atomic.Int32
	web := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reads.Add(1)
		json.NewEncoder(w).Encode(map[string]any{
			"/api/v0/authenticate":              "tok",
			"/api/v0/labs":                      []string{"l1"},
			"/api/v0/labs/l1/topology":          map[string]any{"lab": map[string]any{"title": title}, "nodes": nodes},
			"/api/v0/labs/l1/lab_element_state": map[string]any{"nodes": states},
		}[r.URL.Path])
	}))
	defer web.Close()

	// The user has a session to the server itself, with a saved login.
	ref, err := NewCredentialService(x.c).StoreInKeychain(x.pw)
	if err != nil {
		t.Fatal(err)
	}
	login := credentials.Profile{Name: "CML login", Username: "lab", PasswordRef: ref}
	if err := x.c.Profiles.Save(x.ctx, &login); err != nil {
		t.Fatal(err)
	}
	x.session("CML2 Console Server", "ssh", "127.0.0.1", 22, func(s *sessions.Settings) { s.CredentialID = &login.ID })
	x.session("Something else there", "ssh", "127.0.0.1", 2222, nil)

	s := NewInventoryService(x.c)
	src, err := s.Save(x.ctx, Inventory{Name: "CML", Kind: "cml", URL: web.URL, User: "lab", Group: "site"}, Inventory{}, false)
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.Refresh(x.ctx, src.ID, "")
	if err != nil || r.Certificate == nil || reads.Load() != 0 {
		t.Fatalf("%+v %v", r, err)
	}
	trusted := *src
	trusted.Pin = r.Certificate.Fingerprint
	if _, err = s.Save(x.ctx, trusted, *src, false); err != nil {
		t.Fatal(err)
	}
	refresh := func(running, added int) map[string]LabNode {
		t.Helper()
		if r, err := s.Refresh(x.ctx, src.ID, ""); err != nil || r.Certificate != nil || r.Running != running || r.Added != added {
			t.Fatalf("%+v %v", r, err)
		}
		l, err := s.Labs(x.ctx)
		if err != nil || len(l.Folders) != 1 || l.Folders[0].Source != src.ID {
			t.Fatalf("%+v %v", l, err)
		}
		out := map[string]LabNode{}
		for id, n := range l.Nodes {
			v, err := x.c.Sessions.Get(x.ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			out[v.Name+" "+v.Settings.RemoteCommand] = n
			if e, err := x.c.Sessions.Effective(x.ctx, v); err != nil || e.CredentialID != login.ID || e.Username != "lab" {
				t.Errorf("%+v %v", e, err)
			}
		}
		return out
	}
	got := refresh(2, 2)
	if len(got) != 2 || !got["R1 open /Lab 1/R1/0"].Running || got["R3 open /Lab 1/R3/0"].State != "started" {
		t.Fatalf("%+v", got)
	}
	refresh(2, 0) // nothing twice

	// The user gives one another name, one is stopped, one is started and the
	// lab gets another name.
	all, _ := x.c.Sessions.All(x.ctx)
	for _, v := range all {
		if v.Name == "R1" {
			v.Name = "Mine"
			if err := x.c.Sessions.Save(x.ctx, v); err != nil {
				t.Fatal(err)
			}
		}
	}
	title, states["n2"], states["n3"] = "Lab 2", "BOOTED", "STOPPED"
	got = refresh(2, 1)
	if len(got) != 3 || !got["Mine open /Lab 2/R1/0"].Running || !got["R2 open /Lab 2/R2/0"].Running || got["R3 open /Lab 2/R3/0"].Running || got["R3 open /Lab 2/R3/0"].State != "stopped" {
		t.Fatalf("%+v", got)
	}

	nodes = nil // gone from the lab, but the sessions stay
	for k, n := range refresh(0, 0) {
		if n.State != "" || n.Running || n.At == 0 {
			t.Errorf("%s %+v", k, n)
		}
	}
	before := reads.Load()
	if l, err := NewInventoryService(x.c).Labs(x.ctx); err != nil || len(l.Nodes) != 0 || len(l.Folders) != 1 || reads.Load() != before {
		t.Errorf("%+v %v", l, err)
	}

	// A line that the user has chosen stays when the lab gets another name.
	nodes, title = []any{map[string]any{"id": "n1", "label": "R1", "node_definition": "iosv"}}, "Lab 3"
	all, _ = x.c.Sessions.All(x.ctx)
	for _, v := range all {
		if v.Name == "Mine" {
			v.Settings.RemoteCommand = "open /Lab 2/R1/1"
			if err := x.c.Sessions.Save(x.ctx, v); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, ok := refresh(1, 0)["Mine open /Lab 2/R1/1"]; !ok {
		t.Error("the command of the user was changed")
	}

	// Another way to the same address, or another user, gives no login.
	home, err := x.c.Sessions.Named(x.ctx, "CML2 Console Server")
	if err != nil {
		t.Fatal(err)
	}
	server, err := x.c.Sessions.Get(x.ctx, home.ID)
	if err != nil {
		t.Fatal(err)
	}
	was, proxy, other := server.Settings, "socks5://127.0.0.1:1", "root"
	for name, y := range map[string]struct {
		change func(*sessions.Settings)
		want   string
	}{
		"as it was":     {func(*sessions.Settings) {}, login.ID},
		"proxy":         {func(v *sessions.Settings) { v.Proxy = &proxy }, ""},
		"proxy command": {func(v *sessions.Settings) { v.ProxyCommand = "nc %h %p" }, ""},
		"another user":  {func(v *sessions.Settings) { v.Username = &other }, ""},
		"of the login":  {func(v *sessions.Settings) { v.Username = nil }, login.ID},
	} {
		server.Settings = was
		y.change(&server.Settings)
		if err := x.c.Sessions.Save(x.ctx, server); err != nil {
			t.Fatal(name, err)
		}
		if got, err := s.login(x.ctx, src); err != nil || got != y.want {
			t.Errorf("%s: %q %v", name, got, err)
		}
	}
	if gns, err := s.Save(x.ctx, Inventory{Name: "GNS3", Kind: "gns3", URL: web.URL}, Inventory{}, false); err != nil {
		t.Fatal(err)
	} else if _, err := s.Refresh(x.ctx, gns.ID, ""); err == nil {
		t.Error("only Cisco Modeling Labs can be asked again")
	}
}

// TestLabGNS3 opens a console on a real server with a VPCS node that runs:
// LAB_GNS3 is its address, and the login is lab with LAB_PASSWORD.
func TestLabGNS3(t *testing.T) {
	at, err := url.Parse(os.Getenv("LAB_GNS3"))
	if err != nil || at.Host == "" {
		t.Skip("LAB_GNS3 is not set")
	}
	x := newLab(t)
	ref, err := NewCredentialService(x.c).StoreInKeychain(x.pw)
	if err != nil {
		t.Fatal(err)
	}
	s := NewInventoryService(x.c)
	src, err := s.Save(x.ctx, Inventory{Name: "GNS3", Kind: "gns3", URL: at.String(), User: "lab", TokenRef: ref, Group: "site"}, Inventory{}, false)
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.Fetch(x.ctx, src.ID, "")
	if err != nil || len(p.New) == 0 {
		t.Fatalf("%+v %v", p, err)
	}
	if _, err := s.Import(x.ctx, p.ID, InventoryChoices{Add: []string{p.New[0].Key}, Plain: true}); err != nil {
		t.Fatal(err)
	}
	all, _ := x.c.Sessions.All(x.ctx)
	for _, v := range all {
		if v.Meta[linkField] != p.New[0].Key {
			continue
		}
		w := x.open(v.ID)
		if w.failed != "" {
			t.Fatal(w.failed)
		}
		w.typed("\r")
		w.until("> ")
		time.Sleep(300 * time.Millisecond) // VPCS loses what comes with its first prompt
		w.typed("show ip\r")
		w.until("IP/MASK")
	}
}
