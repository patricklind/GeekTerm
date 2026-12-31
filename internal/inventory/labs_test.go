package inventory

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
)

// answers serves fixed answers, and writes down what it was asked.
type answers struct {
	t     *testing.T
	login func(r *http.Request, body string) bool // of what is not the login itself
	of    map[string]any                          // by method and address
	asked []string
	head  map[string]string
}

func (a *answers) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	at := r.Method + " " + r.URL.RequestURI()
	a.asked = append(a.asked, at)
	v, ok := a.of[at]
	if !ok {
		w.WriteHeader(404)
		fmt.Fprint(w, "{}")
		return
	}
	if !a.login(r, string(body)) {
		w.WriteHeader(401)
		fmt.Fprint(w, `{"status":"unauthorized","message":"s3cret p&ss"}`)
		return
	}
	for k, h := range a.head {
		w.Header().Set(k, h)
	}
	json.NewEncoder(w).Encode(v)
}

type m = map[string]any

const pass = `s3cret "p&ss`

func find(t *testing.T, l []Device, name string) Device {
	t.Helper()
	i := slices.IndexFunc(l, func(d Device) bool { return d.Name == name })
	if i < 0 {
		t.Fatal(name, "is not in", l)
	}
	return l[i]
}

func TestGNS3(t *testing.T) {
	for _, api := range []string{"/v2", "/v3"} {
		a := &answers{t: t, of: m{
			"GET " + api + "/projects": []m{{"project_id": "p1", "name": "Campus", "status": "opened"}, {"project_id": "p2", "name": "Old", "status": "closed"}},
			"GET " + api + "/projects/p1/nodes": []m{
				{"node_id": "n1", "name": "R1\x1b[2J", "node_type": "dynamips", "status": "started", "console": 5000, "console_host": "0.0.0.0", "console_type": "telnet"},
				{"node_id": "n2", "name": "PC", "node_type": "qemu", "status": "started", "console": 5001, "console_host": "0.0.0.0", "console_type": "vnc"},
				{"node_id": "n3", "name": "SW", "node_type": "ethernet_switch", "status": "started", "console": nil, "console_host": "0.0.0.0", "console_type": "none"},
				{"node_id": "n4", "name": "R4", "node_type": "iou", "status": "stopped", "console": 5004, "console_host": "192.0.2.9", "console_type": "telnet"},
				{"node_id": "n5", "name": "R5", "node_type": "vpcs", "status": "stopped", "console": nil, "console_host": "::", "console_type": "telnet"},
			},
			"GET " + api + "/projects/p2/nodes": []m{{"node_id": "n1", "name": "Old1", "node_type": "vpcs", "status": "stopped", "console": 5000, "console_host": "0.0.0.0", "console_type": "telnet"}},
		}}
		if api == "/v3" {
			a.of["GET /v3/version"] = m{"version": "3.1.0"}
			a.of["POST /v3/access/users/authenticate"] = m{"access_token": "ey.J.x", "token_type": "bearer"}
		}
		a.login = func(r *http.Request, body string) bool {
			u, p, basic := r.BasicAuth()
			switch {
			case r.URL.Path == "/v3/version":
				return r.Header.Get("Authorization") == ""
			case r.Method == "POST":
				var c struct{ Username, Password string }
				return json.Unmarshal([]byte(body), &c) == nil && c.Username == "admin" && c.Password == pass
			case api == "/v3":
				return r.Header.Get("Authorization") == "Bearer ey.J.x" || r.Header.Get("Authorization") == "Bearer gns3_key"
			}
			return basic && u == "admin" && p == pass
		}
		s := httptest.NewServer(a)
		defer s.Close()
		src := Source{Kind: GNS3, URL: s.URL, User: "admin"}
		l, err := Fetch(t.Context(), src, pass)
		if err != nil || len(l) != 6 {
			t.Fatal(api, l, err)
		}
		if d := l[0]; d.Name != "R1[2J" || d.Address != "127.0.0.1" || d.Port != 5000 || d.Protocol != "telnet" || d.Site != "Campus" || d.Role != "dynamips" || d.Kind != "ios" || d.Why != "" || d.Key != s.URL+"/project/p1/node/n1" {
			t.Errorf("%s %+v", api, d)
		}
		if d := find(t, l, "R4"); d.Address != "192.0.2.9" || d.Port != 5004 {
			t.Errorf("%+v", d)
		}
		for _, n := range []string{"PC", "SW", "R5", "Old1"} {
			if d := find(t, l, n); d.Why == "" || d.Port != 0 {
				t.Errorf("%+v", d)
			}
		}
		if src.Filter = "CAMP"; true {
			if l, err = Fetch(t.Context(), src, pass); err != nil || len(l) != 5 {
				t.Error(l, err)
			}
		}
		if _, err = Fetch(t.Context(), src, "wrong"); err == nil || !strings.Contains(err.Error(), "did not accept the login") {
			t.Error(err)
		}
		if api == "/v3" {
			if l, err = Fetch(t.Context(), Source{Kind: GNS3, URL: s.URL}, "gns3_key"); err != nil || len(l) != 6 {
				t.Error(l, err)
			}
		}
		if _, err = Fetch(t.Context(), Source{Kind: GNS3, URL: s.URL}, ""); err == nil || !strings.Contains(err.Error(), "wants a user name") {
			t.Error(err)
		}
	}
}

func TestEVE(t *testing.T) {
	ok := func(v any) m { return m{"code": 200, "status": "success", "data": v} }
	a := &answers{t: t, head: map[string]string{"Set-Cookie": "unetlab_session=abc-1; Path=/api/; Secure; HttpOnly; SameSite=Strict"}, of: m{
		"POST /api/auth/login": ok(nil),
		"GET /api/auth/logout": ok(nil),
		"GET /api/folders/": ok(m{"folders": []m{{"name": "My labs", "path": "/My labs"}, {"name": "Bad", "path": "//evil"}},
			"labs": []m{{"file": "Core.unl", "path": "/Core.unl"}}}),
		"GET /api/folders/My%20labs": ok(m{"folders": []m{{"name": "..", "path": "/"}}, "labs": []m{{"file": "A?b.unl", "path": "/My labs/A?b.unl"}}}),
		"GET /api/folders//evil":     ok(m{"folders": []m{{"name": "again", "path": "/My labs"}}, "labs": []m{}}),
		"GET /api/labs/Core.unl/nodes": ok(m{
			"10": m{"id": 10, "name": "R10", "template": "vios", "image": "vios-adventerprisek9", "status": 2, "console": "telnet", "url": "telnet://eve.example:32778"},
			"2":  m{"id": "2", "name": "R2", "template": "veos", "status": "0", "console": "telnet", "url": "telnet://eve.example:0"},
			"3":  m{"id": 3, "name": "Win", "template": "win", "status": 2, "console": "rdp", "url": "rdp://eve.example:32771"},
			"4":  m{"id": 4, "name": "R4", "template": "iol", "status": 2, "console": "", "url": "telnet://_:32772"},
			"5":  m{"id": 5, "name": "R5", "template": "iol", "status": 2, "console": "telnet", "url": "/html5/#/client/abc"},
		}),
		"GET /api/labs/My%20labs/A%3Fb.unl/nodes": ok([]m{}),
	}}
	a.login = func(r *http.Request, body string) bool {
		if r.Method == "POST" {
			var c struct {
				Username, Password string
				HTML5              int
			}
			return json.Unmarshal([]byte(body), &c) == nil && c.Username == "admin" && c.Password == pass && c.HTML5 == -1
		}
		return r.Header.Get("Cookie") == "unetlab_session=abc-1"
	}
	s := httptest.NewServer(a)
	defer s.Close()
	src := Source{Kind: EVE, URL: s.URL, User: "admin"}
	l, err := Fetch(t.Context(), src, pass)
	if err != nil || len(l) != 5 {
		t.Fatal(l, err, a.asked)
	}
	if l[0].Name != "R2" || l[4].Name != "R10" {
		t.Error("the order of the nodes", l)
	}
	if d := find(t, l, "R10"); d.Address != "eve.example" || d.Port != 32778 || d.Site != "Core" || d.Kind != "ios" || d.Status != "started" || d.Why != "" || d.Key != s.URL+"/legacy/Core.unl#10" {
		t.Errorf("%+v", d)
	}
	if d := find(t, l, "R4"); d.Address != "127.0.0.1" || d.Port != 32772 {
		t.Errorf("%+v", d)
	}
	for _, n := range []string{"R2", "Win", "R5"} {
		if d := find(t, l, n); d.Why == "" || d.Port != 0 {
			t.Errorf("%+v", d)
		}
	}
	if last := a.asked[len(a.asked)-1]; last != "GET /api/auth/logout" {
		t.Error("it did not log out:", last)
	}
	for _, q := range a.asked {
		if !strings.HasPrefix(q, "GET ") && q != "POST /api/auth/login" {
			t.Error("it did more than read:", q)
		}
	}
	a.asked, src.Filter = nil, "my LABS"
	if l, err = Fetch(t.Context(), src, pass); err != nil || len(l) != 0 || slices.Contains(a.asked, "GET /api/labs/Core.unl/nodes") {
		t.Error(l, err, a.asked)
	}
	if _, err = Fetch(t.Context(), src, "wrong"); err == nil || !strings.Contains(err.Error(), "did not accept the login") || strings.Contains(err.Error(), "s3cret") {
		t.Error(err)
	}
	if _, err = Fetch(t.Context(), Source{Kind: EVE, URL: s.URL + "/other", User: "admin"}, pass); err == nil {
		t.Error("another server was taken for EVE-NG")
	}
}

func TestCML(t *testing.T) {
	a := &answers{t: t, of: m{
		"POST /api/v0/authenticate": "ey.J.x",
		"GET /api/v0/labs":          []string{"l1", "l2", "l3"},
		"GET /api/v0/labs/l1/topology?exclude_configurations=true": m{"lab": m{"title": "Lab at Wed 22:21"}, "nodes": []m{
			{"id": "n0", "label": "iosv-0", "node_definition": "iosv"}, {"id": "n1", "label": "ext", "node_definition": "external_connector"}, {"id": "n2", "label": "a/b", "node_definition": "iosxrv9000"}, {"id": "n3", "label": "x\ny", "node_definition": "iosv"}, {"id": "n4", "label": "stopped", "node_definition": "iosv"}, {"id": "n5", "label": "unknown", "node_definition": "iosv"}}},
		"GET /api/v0/labs/l2/topology?exclude_configurations=true": m{"lab": m{"title": "Same"}, "nodes": []m{{"id": "n0", "label": "R1", "node_definition": "csr1000v"}}},
		"GET /api/v0/labs/l3/topology?exclude_configurations=true": m{"lab": m{"title": "Same"}, "nodes": []m{{"id": "n0", "label": "R1", "node_definition": "csr1000v"}}},
		"GET /api/v0/labs/l1/lab_element_state":                    m{"nodes": m{"n0": "BOOTED", "n4": "STOPPED"}},
		"GET /api/v0/labs/l2/lab_element_state":                    m{"nodes": m{"n0": "BOOTED"}},
		"GET /api/v0/labs/l3/lab_element_state":                    m{"nodes": m{"n0": "BOOTED"}},
	}}
	a.login = func(r *http.Request, body string) bool {
		if r.Method == "POST" {
			var c struct{ Username, Password string }
			return json.Unmarshal([]byte(body), &c) == nil && c.Username == "admin" && c.Password == pass
		}
		return r.Header.Get("Authorization") == "Bearer ey.J.x"
	}
	s := httptest.NewServer(a)
	defer s.Close()
	src := Source{Kind: CML, URL: s.URL, User: "admin"}
	l, err := Fetch(t.Context(), src, pass)
	if err != nil || len(l) != 8 {
		t.Fatal(l, err)
	}
	if d := l[0]; d.Protocol != "ssh" || d.Address != "127.0.0.1" || d.Port != 0 || d.User != "admin" || d.Command != "open /Lab at Wed 22:21/iosv-0/0" || d.Kind != "ios" || d.Status != "booted" || d.Why != "" || d.Key != s.URL+"/lab/l1/node/n0" {
		t.Errorf("%+v", d)
	}
	if !l[0].Running {
		t.Errorf("%+v", l[0])
	}
	for _, d := range l[1:] {
		if d.Name == "stopped" || d.Name == "unknown" { // it has a console once it is started
			if d.Running || d.Why != "" {
				t.Errorf("%+v", d)
			}
			continue
		}
		if d.Why == "" {
			t.Errorf("%+v", d)
		}
	}
	if l, err = Fetch(t.Context(), Source{Kind: CML, URL: s.URL}, "ey.J.x"); err != nil || l[0].User != "" {
		t.Error(l, err)
	}
	if _, err = Fetch(t.Context(), src, "wrong"); err == nil || strings.Contains(err.Error(), "wrong") {
		t.Error(err)
	}
}

// What is wrong with an answer is told, and nothing is made of it.
func TestLabsStrange(t *testing.T) {
	for _, body := range []string{"<html>", "null", `{"status":"success"}`, `[]`, `"a b"`, strings.Repeat("[", 100)} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, body) }))
		for _, k := range []string{GNS3, EVE, CML} {
			if l, err := Fetch(t.Context(), Source{Kind: k, URL: s.URL, User: "a"}, "b"); err == nil && len(l) > 0 || err == nil && body != "[]" {
				t.Error(k, body, l, err)
			}
		}
		s.Close()
	}
	moved := httptest.NewServer(http.RedirectHandler("https://192.0.2.1/", http.StatusFound))
	defer moved.Close()
	for _, k := range []string{GNS3, EVE, CML} {
		if _, err := Fetch(t.Context(), Source{Kind: k, URL: moved.URL, User: "a"}, "b"); err == nil || !strings.Contains(err.Error(), "another address") {
			t.Error(k, err)
		}
	}
	safe := httptest.NewTLSServer(http.NotFoundHandler())
	defer safe.Close()
	var c *Certificate
	if _, err := Fetch(t.Context(), Source{Kind: EVE, URL: safe.URL, User: "a"}, "b"); !errors.As(err, &c) {
		t.Error("the password would go to an unknown server", err)
	}
}

func TestLabAddress(t *testing.T) {
	const open = "http" + "://eve.example"
	if _, err := LabAddress(open, false); err == nil {
		t.Error("a lab without encryption needs a yes")
	}
	if u, err := LabAddress(open+"/", true); err != nil || u != open || !Open(u) {
		t.Error(u, err)
	}
	if _, err := Fetch(t.Context(), Source{Kind: NMS, URL: open, Plain: true}, "x"); err == nil || !strings.Contains(err.Error(), "https") {
		t.Error("LibreNMS was asked without encryption", err)
	}
	if Open("https://eve.example") {
		t.Error("https is encrypted")
	}
	l := &labs{host: "eve.example"}
	for _, h := range []string{"localhost", "127.0.0.1", "::1", "[::ffff:127.0.0.1]"} {
		if at, why := l.console(h); at != "" || why == "" {
			t.Error("a console on the computer of the user:", h, at)
		}
	}
	for _, h := range []string{"", "_", "0.0.0.0", "::", "[::]"} {
		if at, _ := l.console(h); at != "eve.example" {
			t.Error(h, at)
		}
	}
}

// TestLabServer reads from a real server: LAB_KIND is gns3, eveng or cml,
// LAB_URL its address, and LAB_USER and LAB_PASSWORD the login.
func TestLabServer(t *testing.T) {
	src := Source{Kind: os.Getenv("LAB_KIND"), URL: os.Getenv("LAB_URL"), User: os.Getenv("LAB_USER"), Plain: true}
	if src.URL == "" {
		t.Skip("LAB_URL is not set")
	}
	l, err := Fetch(t.Context(), src, os.Getenv("LAB_PASSWORD"))
	if err != nil || len(l) == 0 {
		t.Fatal(l, err)
	}
	for _, d := range l {
		t.Logf("%+v", d)
	}
	if _, err := Fetch(t.Context(), src, "wrong"); err == nil || !strings.Contains(err.Error(), "login") {
		t.Error("a password that is wrong:", err)
	}
}
