package inventory

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Kinds of sources that run equipment in labs. What they give is consoles.
const (
	GNS3 = "gns3"
	EVE  = "eveng"
	CML  = "cml"
)

const (
	mostLabs    = 500
	mostFolders = 2000
)

// Lab tells whether a kind runs labs. Such a source has a user name and a
// password, or a token alone, and its filter is a part of the name of a lab.
func Lab(kind string) bool { return kind == GNS3 || kind == EVE || kind == CML }

func labName(kind string) string {
	return map[string]string{GNS3: "GNS3", EVE: "EVE-NG", CML: "Cisco Modeling Labs"}[kind]
}

func labFilter(text string) (string, error) {
	text = strings.TrimSpace(text)
	if len(text) > 200 || strings.ContainsFunc(text, unicode.IsControl) {
		return "", errors.New("a field is too long or contains control characters")
	}
	return text, nil
}

// labs reads from one server. It remembers the login for as long as it reads.
type labs struct {
	c      *http.Client
	who    string
	base   string
	host   string // of the server
	filter string
	user   string
	header [2]string // the login, once there is one
	secret string
	out    []Device
}

func readLabs(ctx context.Context, c *http.Client, host, base, filter string, src Source, secret string) ([]Device, error) {
	l := &labs{c: c, who: labName(src.Kind), base: base, host: host, filter: strings.ToLower(filter), user: src.User, secret: secret}
	err := map[string]func(context.Context) error{GNS3: l.gns3, EVE: l.eve, CML: l.cml}[src.Kind](ctx)
	if err != nil {
		return nil, err
	}
	if len(l.out) > mostAll {
		return nil, tooMany(l.who)
	}
	return l.out, nil
}

func (l *labs) fits(name string) bool { return strings.Contains(strings.ToLower(name), l.filter) }

func (l *labs) strange() error { return fmt.Errorf("the answer does not come from %s", l.who) }

// ask sends a question, or the login if there is a body. What the server says
// is never shown when it was given the password.
func (l *labs) ask(ctx context.Context, path string, body any) (int, http.Header, []byte, error) {
	method, send := http.MethodGet, io.Reader(nil)
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, nil, nil, err
		}
		method, send = http.MethodPost, bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, l.base+path, send)
	if err != nil {
		return 0, nil, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if l.header[0] != "" {
		req.Header.Set(l.header[0], l.header[1])
	}
	return exchange(l.c, req, l.who, mostSize)
}

// get reads an answer into v.
func (l *labs) get(ctx context.Context, path string, v any) error {
	code, _, body, err := l.ask(ctx, path, nil)
	switch {
	case err != nil:
		return err
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		return l.refused()
	case code == http.StatusNotFound:
		return fmt.Errorf("there is no %s at that address", l.who)
	case code != http.StatusOK:
		return fmt.Errorf("%s answered with error %d", l.who, code)
	case json.Unmarshal(body, v) != nil:
		return l.strange()
	}
	return nil
}

func (l *labs) refused() error {
	if l.user == "" && l.secret == "" {
		return fmt.Errorf("%s wants a user name and a password", l.who)
	}
	return fmt.Errorf("%s did not accept the login, or the user may not see the labs", l.who)
}

// add takes in a node. The console of it is Telnet at host and port.
func (l *labs) add(d Device, host string, port int) {
	d.Protocol = "telnet"
	if port < 1 || port > 65535 {
		if d.Why == "" {
			d.Why = "it has no console now; start it in the lab and fetch again"
		}
	} else if d.Why == "" {
		d.Port = port
		if d.Address, d.Why = l.console(host); d.Why == "" {
			d.Host = d.Address
		}
	}
	l.out = append(l.out, d)
}

// console is where the console of a node is. Servers say 0.0.0.0 when it is on
// all of their addresses, and "_" when nobody has told them their name.
func (l *labs) console(host string) (address, why string) {
	host = strings.Trim(strings.TrimSpace(host), "[]")
	ip, err := netip.ParseAddr(host)
	switch {
	case host == "" || host == "_" || err == nil && ip.IsUnspecified():
		return l.host, ""
	case (host == "localhost" || err == nil && ip.Unmap().IsLoopback()) && !local(l.host):
		// It would be a port on the computer of the user.
		return "", "its console can only be reached on the server itself"
	}
	return host, ""
}

// GNS3, version 2 and 3.
func (l *labs) gns3(ctx context.Context) error {
	var version struct {
		Version string `json:"version"`
	}
	// Asked without the login, which the two versions take in different ways.
	code, _, body, err := l.ask(ctx, "/v3/version", nil)
	if err != nil {
		return err
	}
	api := "/v2"
	switch {
	case code == http.StatusOK && json.Unmarshal(body, &version) == nil && version.Version != "":
		api = "/v3"
		token := l.secret
		if l.user != "" {
			if token, err = l.token(ctx, "/v3/access/users/authenticate", func(b []byte) string {
				var a struct {
					Token string `json:"access_token"`
				}
				_ = json.Unmarshal(b, &a)
				return a.Token
			}); err != nil {
				return err
			}
		}
		if token != "" {
			l.header = [2]string{"Authorization", "Bearer " + token}
		}
	case l.user != "":
		r := http.Request{Header: http.Header{}}
		r.SetBasicAuth(l.user, l.secret)
		l.header = [2]string{"Authorization", r.Header.Get("Authorization")}
	}
	var projects []struct {
		ID     string `json:"project_id"`
		Name   string `json:"name"`
		Status string `json:"status"`
	}
	if err := l.get(ctx, api+"/projects", &projects); err != nil {
		return err
	}
	if projects == nil {
		return l.strange()
	}
	read := 0
	for _, p := range projects {
		if !l.fits(p.Name) || p.ID == "" {
			continue
		}
		if read++; read > mostLabs {
			return l.tooManyLabs()
		}
		var nodes []struct {
			ID     string `json:"node_id"`
			Name   string `json:"name"`
			Type   string `json:"node_type"`
			Status string `json:"status"`
			Port   int    `json:"console"`
			Host   string `json:"console_host"`
			Kind   string `json:"console_type"`
		}
		if err := l.get(ctx, api+"/projects/"+url.PathEscape(p.ID)+"/nodes", &nodes); err != nil {
			return err
		}
		for _, n := range nodes {
			d := Device{Key: l.base + "/project/" + clean(p.ID) + "/node/" + clean(n.ID), Name: clean(n.Name), Site: clean(p.Name), Role: clean(n.Type), Status: clean(n.Status), Kind: labKind(n.Type)}
			switch n.Kind {
			case "telnet":
				if p.Status == "closed" { // opening it can give other ports
					d.Why = "the lab is closed; open it and fetch again"
				}
			case "none", "":
				d.Why = "it has no console"
			default:
				d.Why = "its console is not text"
			}
			l.add(d, n.Host, n.Port)
		}
	}
	return nil
}

// token logs in with the user name and the password.
func (l *labs) token(ctx context.Context, path string, find func([]byte) string) (string, error) {
	code, _, body, err := l.ask(ctx, path, map[string]string{"username": l.user, "password": l.secret})
	switch {
	case err != nil:
		return "", err
	case code == http.StatusTooManyRequests:
		return "", fmt.Errorf("%s has had too many wrong logins; wait and try again", l.who)
	case code == http.StatusNotFound:
		return "", fmt.Errorf("there is no %s at that address", l.who)
	case code >= 400 && code < 500:
		return "", l.refused()
	case code != http.StatusOK:
		return "", fmt.Errorf("%s answered with error %d", l.who, code)
	}
	if t := find(body); t != "" && len(t) < 8192 && !strings.ContainsFunc(t, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return t, nil
	}
	return "", l.strange()
}

func (l *labs) tooManyLabs() error {
	return fmt.Errorf("%s has more than %d labs; write a part of the name of those you want", l.who, mostLabs)
}

// loose is a number or a text, as EVE-NG gives both for the same field.
type loose string

func (s *loose) UnmarshalJSON(b []byte) error {
	var t string
	if json.Unmarshal(b, &t) != nil {
		t = string(b)
	}
	*s = loose(t)
	return nil
}

type eveNode struct {
	ID       loose  `json:"id"`
	Name     string `json:"name"`
	Template string `json:"template"`
	Image    string `json:"image"`
	Status   loose  `json:"status"`
	Console  string `json:"console"`
	URL      string `json:"url"`
}

// eveNodes are by number, or a list when there are none.
type eveNodes []eveNode

func (n *eveNodes) UnmarshalJSON(b []byte) error {
	by := map[string]eveNode{}
	if json.Unmarshal(b, &by) != nil {
		return json.Unmarshal(b, (*[]eveNode)(n))
	}
	for id, x := range by {
		x.ID = cmp.Or(x.ID, loose(id))
		*n = append(*n, x)
	}
	slices.SortFunc(*n, func(a, b eveNode) int {
		return cmp.Or(cmp.Compare(len(a.ID), len(b.ID)), cmp.Compare(a.ID, b.ID))
	})
	return nil
}

// eveGet reads what is in the envelope of EVE-NG.
func (l *labs) eveGet(ctx context.Context, path string, v any) error {
	var a struct {
		Status string          `json:"status"`
		Data   json.RawMessage `json:"data"`
	}
	if err := l.get(ctx, path, &a); err != nil {
		return err
	}
	if a.Status != "success" || json.Unmarshal(a.Data, v) != nil {
		return l.strange()
	}
	return nil
}

func (l *labs) eve(ctx context.Context) error {
	if l.user == "" {
		return l.refused()
	}
	// -1 asks for the addresses of the consoles, and not for pages that show them.
	code, head, body, err := l.ask(ctx, "/api/auth/login", map[string]any{"username": l.user, "password": l.secret, "html5": -1})
	if err != nil {
		return err
	}
	var in struct {
		Status string `json:"status"`
	}
	known := json.Unmarshal(body, &in) == nil && in.Status != ""
	switch {
	case !known && code == http.StatusNotFound:
		return fmt.Errorf("there is no %s at that address", l.who)
	case !known:
		return l.strange()
	case code >= 500:
		return fmt.Errorf("%s answered with error %d", l.who, code)
	case in.Status != "success":
		return l.refused()
	}
	cookies := []string{}
	for _, k := range (&http.Response{Header: head}).Cookies() {
		if k.MaxAge >= 0 && k.Value != "" {
			cookies = append(cookies, k.Name+"="+k.Value)
		}
	}
	if len(cookies) == 0 {
		return l.strange()
	}
	l.header = [2]string{"Cookie", strings.Join(cookies, "; ")}
	defer func() { // also when the user gave up
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), logoutTime)
		defer cancel()
		_, _, _, _ = l.ask(ctx, "/api/auth/logout", nil)
	}()

	todo, seen, read := []string{"/"}, map[string]bool{"/": true}, map[string]bool{}
	for len(todo) > 0 {
		at := todo[0]
		todo = todo[1:]
		var in struct {
			Folders []struct{ Name, Path string } `json:"folders"`
			Labs    []struct{ File, Path string } `json:"labs"`
		}
		if err := l.eveGet(ctx, "/api/folders"+escape(at), &in); err != nil {
			return err
		}
		for _, f := range in.Folders {
			if f.Name == ".." || seen[f.Path] || !strings.HasPrefix(f.Path, "/") {
				continue
			}
			if seen[f.Path] = true; len(seen) > mostFolders {
				return l.tooManyLabs()
			}
			todo = append(todo, f.Path)
		}
		for _, b := range in.Labs {
			name := strings.TrimSuffix(strings.TrimPrefix(b.Path, "/"), ".unl")
			if !strings.HasPrefix(b.Path, "/") || read[b.Path] || !l.fits(name) {
				continue
			}
			if read[b.Path] = true; len(read) > mostLabs {
				return l.tooManyLabs()
			}
			var nodes eveNodes
			if err := l.eveGet(ctx, "/api/labs"+escape(b.Path)+"/nodes", &nodes); err != nil {
				return fmt.Errorf("%s: %w", clean(name), err)
			}
			for _, n := range nodes {
				l.eveNode(b.Path, name, n)
			}
		}
	}
	return nil
}

func (l *labs) eveNode(path, lab string, n eveNode) {
	d := Device{Key: l.base + "/legacy" + escape(path) + "#" + clean(string(n.ID)), Name: clean(n.Name), Site: clean(lab), Role: clean(n.Template), Model: clean(n.Image), Status: "stopped", Kind: labKind(n.Template)}
	if n.Status == "2" || n.Status == "3" {
		d.Status = "started"
	}
	host, port := "", 0
	if u, err := url.Parse(n.URL); err == nil && u.Scheme == "telnet" {
		host = u.Hostname()
		port, _ = strconv.Atoi(u.Port())
	} else if n.Console != "" && n.Console != "telnet" {
		d.Why = "its console is not text"
	}
	l.add(d, host, port)
}

// escape writes a path with everything but its slashes made safe.
func escape(path string) string {
	parts := strings.Split(path, "/")
	for i, p := range parts {
		if p == "." || p == ".." {
			p = "" // never up
		}
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}

func (l *labs) cml(ctx context.Context) error {
	token, err := l.secret, error(nil)
	if l.user != "" {
		if token, err = l.token(ctx, "/api/v0/authenticate", func(b []byte) (t string) {
			_ = json.Unmarshal(b, &t)
			return t
		}); err != nil {
			return err
		}
	}
	if token == "" {
		return l.refused()
	}
	l.header = [2]string{"Authorization", "Bearer " + token}
	var ids []string
	if err := l.get(ctx, "/api/v0/labs", &ids); err != nil {
		return err
	}
	if ids == nil {
		return l.strange()
	}
	if len(ids) > mostLabs {
		return l.tooManyLabs()
	}
	paths := map[string]int{} // how many nodes each names
	for _, id := range ids {
		var lab struct {
			Lab *struct {
				Title string `json:"title"`
			} `json:"lab"`
			Nodes []struct {
				ID    string `json:"id"`
				Label string `json:"label"`
				Kind  string `json:"node_definition"`
			} `json:"nodes"`
		}
		at := "/api/v0/labs/" + url.PathEscape(id)
		if err := l.get(ctx, at+"/topology?exclude_configurations=true", &lab); err != nil {
			return err
		}
		if lab.Lab == nil {
			return l.strange()
		}
		fits := l.fits(lab.Lab.Title)
		var states struct {
			Nodes map[string]string `json:"nodes"`
		}
		if fits {
			if err := l.get(ctx, at+"/lab_element_state", &states); err != nil {
				return err
			}
		}
		for _, n := range lab.Nodes {
			path := lab.Lab.Title + "/" + n.Label
			paths[path]++
			if !fits {
				continue
			}
			d := Device{Key: l.base + "/lab/" + clean(id) + "/node/" + clean(n.ID), Name: clean(n.Label), Host: l.host, Address: l.host, Site: clean(lab.Lab.Title), Role: clean(n.Kind), Status: strings.ToLower(clean(states.Nodes[n.ID])), Kind: labKind(n.Kind),
				Protocol: "ssh", User: l.user, Command: "open /" + path + "/0"}
			// A node has its console from when it is started, and some never tell
			// that they have booted.
			d.Running = d.Status == "started" || d.Status == "booted"
			switch {
			case n.Kind == "external_connector" || n.Kind == "unmanaged_switch":
				d.Why, d.Running = "it has no console", false
			// The console server finds a node by these names, with / between.
			case strings.Contains(lab.Lab.Title, "/") || strings.Contains(n.Label, "/") || clean(path) != path:
				d.Why = "the name of the lab or the node cannot be used by the console server"
			}
			l.out = append(l.out, d)
		}
	}
	for i := range l.out {
		d := &l.out[i]
		if d.Why == "" && paths[strings.TrimSuffix(strings.TrimPrefix(d.Command, "open /"), "/0")] > 1 {
			d.Why = "another node has the same name in a lab with the same name"
		}
	}
	return nil
}

// labKinds are how the names of images begin, where the maker has another name
// for them than for the system.
var labKinds = [][2]string{{"viosxr", "iosxr"}, {"vios", "ios"}, {"csr1000v", "ios"}, {"cat8000v", "ios"}, {"cat9000v", "ios"}, {"c8000v", "ios"}, {"iol", "ios"}, {"iou", "ios"}, {"dynamips", "ios"}, {"c7200", "ios"}, {"c3725", "ios"},
	{"veos", "eos"}, {"ceos", "eos"}, {"vsrx", "junos"}, {"vmx", "junos"}, {"vqfx", "junos"}, {"mikrotik", "routeros"}, {"paloalto", "panos"}, {"fortinet", "fortios"}}

// labKind guesses the kind of equipment from the image that a node runs.
func labKind(image string) string {
	s := strings.ToLower(strings.NewReplacer("-", "", "_", "").Replace(image))
	for _, k := range labKinds {
		if strings.HasPrefix(s, k[0]) {
			return k[1]
		}
	}
	return kind(image)
}
