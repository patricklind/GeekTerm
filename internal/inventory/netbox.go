// Package inventory reads which equipment there is from NetBox and LibreNMS, and
// which consoles GNS3, EVE-NG and Cisco Modeling Labs have. It only ever asks
// (GET), apart from logging in, and only the server that the user has written.
package inventory

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"
)

const (
	perPage  = 250
	mostSize = 32 << 20 // one answer
	mostAll  = 20000    // devices
	longest  = 5 * time.Minute

	logoutTime = 5 * time.Second
)

// NMS is the kind of a source that is LibreNMS. "" is NetBox.
const NMS = "librenms"

// Source is a server and what to ask it for.
type Source struct {
	Kind     string
	URL      string // of its first page
	Filter   string // as in the address of NetBox's own list: status=active&site=cph
	Machines bool   // virtual machines too
	User     string // of a lab; without one the secret is a token
	Plain    bool   // the user has agreed to a lab without encryption
	Pin      string // the certificate that the user trusts, if the system does not
}

// Device is one that the server knows.
type Device struct {
	Key      string // its address on the server, which stays when it is renamed
	Name     string
	Host     string // its name on the network
	Address  string // the primary one, or ""
	Site     string
	Rack     string
	Role     string
	Status   string
	Platform string
	Model    string // with the manufacturer
	Kind     string // of equipment, as in configs, when it can be told
	Tags     []string

	// Of a node in a lab: how its console is reached, or why it cannot be.
	Protocol string // "" for SSH to the equipment itself
	Port     int
	User     string
	Command  string
	Running  bool // so it has a console now; told by Cisco Modeling Labs only
	Why      string
}

// Certificate is one that the system does not trust.
type Certificate struct {
	Fingerprint string `json:"fingerprint"`
	Subject     string `json:"subject"`
	Issuer      string `json:"issuer"`
	Until       int64  `json:"until"`
	Reason      string `json:"reason"`
	Changed     bool   `json:"changed"` // another one was accepted before
	Trusted     bool   `json:"trusted"` // the system trusts this one, so it needs no accepting
}

func (c *Certificate) Error() string { return "the certificate of the server is not trusted" }

// Address tidies the address of a server.
func Address(text string) (string, error) { return address(text, false) }

// LabAddress does the same for a lab. GNS3 and EVE-NG have no encryption when
// they are installed, so the user can agree to that with plain.
func LabAddress(text string, plain bool) (string, error) { return address(text, plain) }

// Open tells whether an address has no encryption on its way over the network.
func Open(text string) bool {
	u, err := url.Parse(text)
	return err == nil && u.Scheme == "http" && !local(u.Hostname())
}

func address(text string, plain bool) (string, error) {
	u, err := url.Parse(strings.TrimSpace(text))
	switch {
	case err != nil || u.Host == "" || u.Hostname() == "" || len(text) > 500:
		return "", errors.New("write the address of the server, such as https://netbox.example.com")
	case u.User != nil:
		return "", errors.New("write no user name or password in the address")
	case u.RawQuery != "" || u.Fragment != "":
		return "", errors.New("write the address of the first page of the server, without what follows ? or #")
	case u.Scheme == "http" && !local(u.Hostname()) && !plain:
		return "", errors.New("the address must begin with https://, or the token could be read by others on the network")
	case u.Scheme != "https" && u.Scheme != "http":
		return "", errors.New("the address must begin with https://")
	}
	// Someone who copies the address of the API means the server.
	path := strings.TrimRight(u.EscapedPath(), "/")
	path = strings.TrimRight(strings.TrimSuffix(path, "/api"), "/")
	return u.Scheme + "://" + strings.ToLower(u.Host) + path, nil
}

func local(host string) bool {
	ip, err := netip.ParseAddr(host)
	return host == "localhost" || err == nil && ip.IsLoopback()
}

// ours are decided here, so that all of the list comes and nothing is changed.
var ours = []string{"limit", "offset", "start", "ordering", "format", "fields", "omit", "brief", "exclude"}

// Filter tidies what is asked for.
func Filter(kind, text string) (string, error) {
	if kind == NMS {
		return nmsFilter(text)
	}
	if Lab(kind) {
		return labFilter(text)
	}
	text = strings.TrimPrefix(strings.TrimSpace(text), "?")
	v, err := url.ParseQuery(text)
	if err != nil || len(text) > 1000 || strings.ContainsFunc(text, unicode.IsControl) {
		return "", errors.New("the filter must be written as in the address of a list in NetBox, such as status=active&site=cph")
	}
	for k := range v {
		if k == "" || v.Get(k) == "" || slices.Contains(ours, k) {
			return "", fmt.Errorf("the filter cannot use %q", k)
		}
	}
	return v.Encode(), nil
}

type named struct {
	Name string `json:"name"`
	Slug string `json:"slug"`
}

func (n *named) name() string {
	if n == nil {
		return ""
	}
	return clean(n.Name)
}

type answer struct {
	Count   *int `json:"count"`
	Results page `json:"results"`
}

// page never holds more than was asked for: a small answer can become very
// large in memory.
type page []result

func (p *page) UnmarshalJSON(b []byte) error {
	d := json.NewDecoder(bytes.NewReader(b))
	if t, err := d.Token(); err != nil || t != json.Delim('[') {
		return errors.New("not a list")
	}
	for d.More() {
		var r result
		if len(*p) >= perPage {
			return errors.New("too long")
		}
		if err := d.Decode(&r); err != nil {
			return err
		}
		*p = append(*p, r)
	}
	return nil
}

type result struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Display string `json:"display"`
	Primary *struct {
		Address string `json:"address"`
	} `json:"primary_ip"`
	Site    *named `json:"site"`
	Rack    *named `json:"rack"`
	Role    *named `json:"role"`
	OldRole *named `json:"device_role"` // before NetBox 3.6
	Status  *struct {
		Value string `json:"value"`
	} `json:"status"`
	Platform *named `json:"platform"`
	Type     *struct {
		Model string `json:"model"`
		Maker *named `json:"manufacturer"`
	} `json:"device_type"`
	Tags []named `json:"tags"`
}

// clean makes a text from the server fit to show and to save.
func clean(s string) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, "")))
	for len(s) > 200 {
		r := []rune(s)
		s = string(r[:len(r)-1-len(r)/10])
	}
	return s
}

// Fetch reads all that fits the filter. token may be empty for a server that
// answers anyone.
func Fetch(ctx context.Context, src Source, token string) ([]Device, error) {
	lab := Lab(src.Kind)
	base, err := address(src.URL, lab && src.Plain)
	if err != nil {
		return nil, err
	}
	filter, err := Filter(src.Kind, src.Filter)
	if err != nil {
		return nil, err
	}
	if lab && src.User != "" { // a password, which is only put where any text can be
		if len(token) > 512 || strings.ContainsFunc(token, unicode.IsControl) || len(src.User) > 256 || strings.ContainsFunc(src.User, unicode.IsControl) {
			return nil, errors.New("a field is too long or contains control characters")
		}
	} else if len(token) > 512 || strings.ContainsFunc(token, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return nil, errors.New("the token has characters that a token cannot have")
	}
	ctx, cancel := context.WithTimeout(ctx, longest)
	defer cancel()
	at, err := url.Parse(base)
	if err != nil {
		return nil, err
	}
	c := client(at.Hostname(), src.Pin)
	defer c.CloseIdleConnections()
	if lab {
		return readLabs(ctx, c, at.Hostname(), base, filter, src, token)
	}
	if src.Kind == NMS {
		return readNMS(ctx, c, base, filter, token)
	}
	paths := []string{"dcim/devices/"}
	if src.Machines {
		paths = append(paths, "virtualization/virtual-machines/")
	}
	out := []Device{}
	for _, path := range paths {
		var part []Device
		for range 4 {
			if part, err = read(ctx, c, base, path, filter, token); !errors.Is(err, errMoved) {
				break
			}
		}
		if err != nil {
			return nil, err
		}
		out = append(out, part...)
	}
	if len(out) > mostAll {
		return nil, tooMany("NetBox")
	}
	return out, nil
}

var errMoved = errors.New("the equipment in NetBox changes while it is read; try again")

func tooMany(who string) error {
	return fmt.Errorf("%s has more than %d; use the filter to choose some of them", who, mostAll)
}

// read reads one kind. Each page begins with the last of the one before. If it
// does not, something was removed meanwhile, and others could be missed.
func read(ctx context.Context, c *http.Client, base, path, filter, token string) ([]Device, error) {
	out, seen, last := []Device{}, map[string]bool{}, int64(0)
	for offset := 0; ; {
		q := fmt.Sprintf("limit=%d&offset=%d&ordering=id&exclude=config_context", perPage, offset)
		if filter != "" {
			q += "&" + filter
		}
		a, err := getPage(ctx, c, base+"/api/"+path+"?"+q, token)
		if err != nil {
			return nil, err
		}
		if *a.Count > mostAll || len(out) > mostAll {
			return nil, tooMany("NetBox")
		}
		if last != 0 && (len(a.Results) == 0 || a.Results[0].ID != last) {
			return nil, errMoved
		}
		for _, r := range a.Results {
			d := Device{Key: fmt.Sprintf("%s/%s%d/", base, path, r.ID), Name: clean(r.Name), Site: r.Site.name(), Rack: r.Rack.name(), Role: r.Role.name(), Platform: r.Platform.name()}
			if r.ID <= 0 || seen[d.Key] { // the list can move while it is read
				continue
			}
			seen[d.Key] = true
			if d.Name == "" {
				d.Name = clean(r.Display)
			}
			d.Host = d.Name
			if d.Role == "" {
				d.Role = r.OldRole.name()
			}
			if r.Primary != nil {
				if p, err := netip.ParsePrefix(r.Primary.Address); err == nil {
					d.Address = p.Addr().String()
				}
			}
			if r.Status != nil {
				d.Status = clean(r.Status.Value)
			}
			maker := ""
			if r.Type != nil {
				maker = r.Type.Maker.name()
				d.Model = clean(maker + " " + r.Type.Model)
			}
			if r.Platform != nil {
				d.Kind = kind(r.Platform.Slug, r.Platform.Name)
			}
			for _, t := range r.Tags {
				if n := t.name(); n != "" && len(n) <= 64 && len(d.Tags) < 50 {
					d.Tags = append(d.Tags, n)
				}
			}
			out = append(out, d)
		}
		offset += len(a.Results)
		if len(a.Results) == 0 || offset >= *a.Count {
			return out, nil
		}
		now := a.Results[len(a.Results)-1].ID
		if now == last { // it gives one at a time, or the same for ever
			return nil, fmt.Errorf("the answer does not come from %s", "NetBox")
		}
		last = now
		offset--
	}
}

var roots *x509.CertPool // of the system, but not in tests

func client(host, pin string) *http.Client {
	return &http.Client{
		Timeout: time.Minute,
		// The token goes to the server that the user wrote, and to no other.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			Proxy:               http.ProxyFromEnvironment,
			DialContext:         (&net.Dialer{Timeout: 15 * time.Second}).DialContext,
			TLSHandshakeTimeout: 15 * time.Second,
			TLSClientConfig: &tls.Config{
				MinVersion: tls.VersionTLS12,
				// A custom verifier is required to show an unknown certificate for
				// explicit acceptance. trusted() verifies its host and signer, or that it
				// is the very one that was accepted, and its validity.
				InsecureSkipVerify: true,
				VerifyConnection:   func(s tls.ConnectionState) error { return trusted(s, host, pin) },
			},
		},
	}
}

func trusted(s tls.ConnectionState, host, pin string) error {
	if len(s.PeerCertificates) == 0 {
		return errors.New("the server has no certificate")
	}
	leaf := s.PeerCertificates[0]
	sum := sha256.Sum256(leaf.Raw)
	have := fmt.Sprintf("SHA256:%X", sum)
	if pin != "" && pin == have {
		// The user has compared this very certificate and accepted it for this
		// server, so it does not matter who signed it or which name it holds:
		// equipment often has one made for another name than its address.
		if now := time.Now(); now.Before(leaf.NotBefore) || now.After(leaf.NotAfter) {
			return errors.New("the certificate that you trusted is not valid at this time; renew it on the server, or check the clock")
		}
		return nil
	}
	more := x509.NewCertPool()
	for _, c := range s.PeerCertificates[1:] {
		more.AddCert(c)
	}
	name := s.ServerName
	if name == "" { // so it is for an IP address, and without a name Verify checks none
		name = host
	}
	if name == "" {
		return errors.New("the server has no certificate")
	}
	_, err := leaf.Verify(x509.VerifyOptions{DNSName: name, Intermediates: more, Roots: roots})
	good := err == nil
	if good && pin == "" {
		return nil
	}
	if good { // the user accepted another one, and is told
		err = errors.New("this computer trusts the new certificate")
	}
	return &Certificate{Fingerprint: have, Subject: clean(leaf.Subject.String()), Issuer: clean(leaf.Issuer.String()), Until: leaf.NotAfter.Unix(), Reason: clean(err.Error()), Changed: pin != "", Trusted: good}
}

func getPage(ctx context.Context, c *http.Client, address, token string) (*answer, error) {
	value := token
	switch {
	case strings.HasPrefix(token, "nbt_"): // the kind that NetBox 4.5 brought
		value = "Bearer " + token
	case token != "":
		value = "Token " + token
	}
	body, err := get(ctx, c, "NetBox", address, "Authorization", value, mostSize)
	if err != nil {
		return nil, err
	}
	var a answer
	if json.Unmarshal(body, &a) != nil || a.Count == nil {
		return nil, fmt.Errorf("the answer does not come from %s", "NetBox")
	}
	return &a, nil
}

// get asks who, with the token in a header.
func get(ctx context.Context, c *http.Client, who, address, header, value string, most int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	if value != "" {
		req.Header.Set(header, value)
	}
	code, _, body, err := exchange(c, req, who, most)
	if err != nil {
		return nil, err
	}
	switch {
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		return nil, fmt.Errorf("%s did not accept the token, or the token may not see devices", who)
	case code == http.StatusNotFound:
		return nil, fmt.Errorf("there is no %s at that address", who)
	case code == http.StatusBadRequest:
		text := string(body)
		if value != "" { // before it is cut, or a part could be left
			text = strings.ReplaceAll(text, value[strings.LastIndexByte(value, ' ')+1:], "…")
		}
		text = clean(text[:min(len(text), 300)])
		return nil, fmt.Errorf("%s does not accept the filter: %s", who, text)
	case code != http.StatusOK:
		return nil, fmt.Errorf("%s answered with error %d", who, code)
	}
	return body, nil
}

// exchange sends a question and reads the answer, whatever its code is.
func exchange(c *http.Client, req *http.Request, who string, most int64) (int, http.Header, []byte, error) {
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "GeekTerm")
	r, err := c.Do(req)
	if err != nil {
		var cert *Certificate
		if errors.As(err, &cert) {
			return 0, nil, nil, cert
		}
		var at *url.Error
		if errors.As(err, &at) {
			err = at.Err
		}
		return 0, nil, nil, fmt.Errorf("%s did not answer: %w", who, err)
	}
	defer r.Body.Close()
	body, err := io.ReadAll(io.LimitReader(r.Body, most+1))
	if err != nil {
		return 0, nil, nil, fmt.Errorf("%s did not answer: %w", who, err)
	}
	switch {
	case int64(len(body)) > most:
		return 0, nil, nil, fmt.Errorf("the answer from %s is too large", who)
	case r.StatusCode >= 300 && r.StatusCode < 400:
		return 0, nil, nil, fmt.Errorf("the server sends GeekTerm on to another address; write the address that %s has in the browser", who)
	}
	return r.StatusCode, r.Header, body, nil
}

var makers = []string{"cisco", "arista", "juniper", "nokia", "huawei", "hpe", "hp", "h3c", "paloaltonetworks", "paloalto", "aruba", "fortinet", "mikrotik"}

// kinds are how platforms begin, the longer before the shorter.
var kinds = [][2]string{{"iosxr", "iosxr"}, {"xr", "iosxr"}, {"nxos", "nxos"}, {"asa", "asa"}, {"ios", "ios"}, {"eos", "eos"}, {"junos", "junos"}, {"sros", "sros"}, {"timos", "sros"}, {"vrp", "vrp"},
	{"comware", "comware"}, {"panos", "panos"}, {"aoscx", "aoscx"}, {"arubaoscx", "aoscx"}, {"oscx", "aoscx"}, {"fortios", "fortios"}, {"fortigate", "fortios"}, {"routeros", "routeros"}}

// kind guesses from the name of the platform. "" lets GeekTerm find out.
func kind(texts ...string) string {
	for _, s := range texts {
		s = strings.Map(func(r rune) rune {
			if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
				return r
			}
			return -1
		}, strings.ToLower(s))
		for _, m := range makers {
			if rest, ok := strings.CutPrefix(s, m); ok {
				s = rest
				break
			}
		}
		for _, k := range kinds {
			if strings.HasPrefix(s, k[0]) {
				return k[1]
			}
		}
	}
	return ""
}
