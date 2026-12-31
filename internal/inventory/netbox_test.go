package inventory

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/geekterm/geekterm/internal/configs"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestAddress(t *testing.T) {
	for in, want := range map[string]string{
		"https://NetBox.example.com/":      "https://netbox.example.com",
		" https://nb.example/netbox/api/ ": "https://nb.example/netbox",
		"http://localhost:8000":            "http://localhost:8000",
		"http://[::1]:8000/":               "http://[::1]:8000",
		"http://nb.example":                "",
		"http://localhost.evil.example":    "",
		"https://me:secret@nb.example":     "",
		"https://nb.example/?q=1":          "",
		"ftp://nb.example":                 "",
		"nb.example":                       "",
		"https://":                         "",
		"https://:443":                     "",
	} {
		if got, err := Address(in); got != want || (err == nil) != (want != "") {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
}

func TestFilter(t *testing.T) {
	for in, want := range map[string]string{"": "", "?site=cph&status=active": "site=cph&status=active", "site=a&site=b": "site=a&site=b", "q=a b": "q=a+b"} {
		if got, err := Filter("", in); got != want || err != nil {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	for _, bad := range []string{"limit=1", "site", "format=csv", "a=%zz", "a=b\nc", "brief=1"} {
		if _, err := Filter("", bad); err == nil {
			t.Error(bad)
		}
	}
}

// netbox answers as NetBox does. It counts what is not a question.
func netbox(t *testing.T, n int, token string) (http.Handler, *[]string) {
	var seen []string
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.String())
		if token != "" && r.Header.Get("Authorization") != token {
			w.WriteHeader(403)
			return
		}
		q := r.URL.Query()
		limit, _ := strconv.Atoi(q.Get("limit"))
		offset, _ := strconv.Atoi(q.Get("offset"))
		list := []any{}
		switch r.URL.Path {
		case "/nb/api/dcim/devices/":
			for i := offset + 1; i <= n && len(list) < limit; i++ {
				list = append(list, map[string]any{"id": i, "name": fmt.Sprint("sw", i), "primary_ip": map[string]any{"address": "2001:db8::1/64"},
					"site": map[string]any{"name": "CPH\x1b[31m"}, "device_role": map[string]any{"name": "Access"}, "status": map[string]any{"value": "active"}, "platform": map[string]any{"name": "Cisco IOS-XE", "slug": "cisco-ios-xe"},
					"device_type": map[string]any{"model": "C9300", "manufacturer": map[string]any{"name": "Cisco"}}, "tags": []any{map[string]any{"name": "core"}}})
			}
		case "/nb/api/virtualization/virtual-machines/":
			n = 1
			list = append(list, map[string]any{"id": 1, "name": nil, "display": "vm", "primary_ip": nil, "site": nil, "role": map[string]any{"name": "Server"}, "platform": nil})
		default:
			w.WriteHeader(404)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"count": n, "next": "http://elsewhere.example/", "results": list})
	}), &seen
}

func TestFetch(t *testing.T) {
	h, seen := netbox(t, 501, "Bearer nbt_a.b")
	s := httptest.NewServer(h)
	defer s.Close()
	l, err := Fetch(t.Context(), Source{URL: s.URL + "/nb/", Filter: "status=active", Machines: true}, "nbt_a.b")
	if err != nil || len(l) != 502 {
		t.Fatal(len(l), err)
	}
	d := l[500]
	if d.Key != s.URL+"/nb/dcim/devices/501/" || d.Name != "sw501" || d.Address != "2001:db8::1" || d.Site != "CPH[31m" || d.Role != "Access" || d.Kind != "ios" || d.Model != "Cisco C9300" || d.Status != "active" || len(d.Tags) != 1 {
		t.Errorf("%+v", d)
	}
	if v := l[501]; v.Name != "vm" || v.Address != "" || v.Role != "Server" || !strings.HasSuffix(v.Key, "/virtual-machines/1/") {
		t.Errorf("%+v", v)
	}
	if len(*seen) != 4 { // three pages and the machine
		t.Error(*seen)
	}
	for _, x := range *seen {
		if !strings.HasPrefix(x, "GET ") || !strings.Contains(x, "status=active") {
			t.Error(x)
		}
	}
	if _, err := Fetch(t.Context(), Source{URL: s.URL + "/nb"}, "other"); err == nil || !strings.Contains(err.Error(), "token") {
		t.Error(err)
	}
	if _, err := Fetch(t.Context(), Source{URL: s.URL}, "nbt_a.b"); err == nil || !strings.Contains(err.Error(), "no NetBox") {
		t.Error(err)
	}
	if _, err := Fetch(t.Context(), Source{URL: s.URL + "/nb"}, "a\r\nX: b"); err == nil {
		t.Error("a header was made from the token")
	}
	big, _ := netbox(t, mostAll+1, "")
	s2 := httptest.NewServer(big)
	defer s2.Close()
	if _, err := Fetch(t.Context(), Source{URL: s2.URL + "/nb"}, ""); err == nil || !strings.Contains(err.Error(), "more than") {
		t.Error(err)
	}
}

// Whatever the server does, the token stays with it and the answer is an error.
func TestServersThatMisbehave(t *testing.T) {
	got := ""
	other := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got += r.Header.Get("Authorization") + "!" }))
	defer other.Close()
	for want, answer := range map[string]http.HandlerFunc{
		"on to another address": func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, other.URL, 302) },
		"does not come from":    func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "<html>log in") },
		"error 502":             func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(502) },
		`the filter: {"site":`: func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(400)
			fmt.Fprint(w, `{"site": "sesame \u001b"}`)
		},
		"too large": func(w http.ResponseWriter, _ *http.Request) {
			for range 33 {
				w.Write(make([]byte, 1<<20))
			}
		},
	} {
		s := httptest.NewServer(answer)
		_, err := Fetch(t.Context(), Source{URL: s.URL}, "sesame")
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "sesame") {
			t.Errorf("%s: %v", want, err)
		}
		s.Close()
	}
	if got != "" {
		t.Error("the other server was asked")
	}
	// One that never comes to an end. A list that is not whole is an error.
	endless := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"count": 100, "results": [{"id": 1, "name": "a"}]}`)
	}))
	defer endless.Close()
	if l, err := Fetch(t.Context(), Source{URL: endless.URL}, ""); err == nil {
		t.Error(l, err)
	}
}

func TestCertificate(t *testing.T) {
	h, seen := netbox(t, 1, "")
	s := httptest.NewTLSServer(h)
	defer s.Close()
	src := Source{URL: s.URL + "/nb"}
	_, err := Fetch(t.Context(), src, "secret")
	var c *Certificate
	if !errors.As(err, &c) || c.Changed || !strings.HasPrefix(c.Fingerprint, "SHA256:") || c.Until == 0 || len(*seen) != 0 {
		t.Fatal(err, *seen)
	}
	src.Pin = c.Fingerprint
	if l, err := Fetch(t.Context(), src, "secret"); err != nil || len(l) != 1 {
		t.Error(l, err)
	}
	src.Pin = "SHA256:00"
	if _, err := Fetch(t.Context(), src, "secret"); !errors.As(err, &c) || !c.Changed || len(*seen) != 1 {
		t.Error(err, *seen)
	}
}

// Equipment often makes its own certificate, for another name than the address
// it is reached at. Once the user has accepted it, it counts for as long as it
// is valid, and no other does.
func TestAcceptedCertificateForAnotherName(t *testing.T) {
	made := func(until time.Time) tls.Certificate {
		key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		x := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: "cml-controller"}, DNSNames: []string{"cml-controller"}, NotBefore: time.Now().Add(-2 * time.Hour), NotAfter: until, IsCA: true, BasicConstraintsValid: true}
		der, err := x509.CreateCertificate(rand.Reader, x, x, key.Public(), key)
		if err != nil {
			t.Fatal(err)
		}
		return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
	}
	good, other, old := made(time.Now().Add(time.Hour)), made(time.Now().Add(time.Hour)), made(time.Now().Add(-time.Hour))
	pin := func(c tls.Certificate) string { return fmt.Sprintf("SHA256:%X", sha256.Sum256(c.Certificate[0])) }
	for name, x := range map[string]struct {
		cert    tls.Certificate
		pin     string
		ok, ask bool
		changed bool
	}{
		"not accepted yet":   {good, "", false, true, false},
		"accepted":           {good, pin(good), true, false, false},
		"another one":        {other, pin(good), false, true, true},
		"accepted, too old":  {old, pin(old), false, false, false},
		"another, too old":   {old, pin(good), false, true, true},
		"too old, not known": {old, "", false, true, false},
	} {
		h, seen := netbox(t, 1, "")
		s := httptest.NewUnstartedServer(h)
		s.TLS = &tls.Config{Certificates: []tls.Certificate{x.cert}, MinVersion: tls.VersionTLS12} // as the client asks for
		s.StartTLS()
		_, err := Fetch(t.Context(), Source{URL: s.URL + "/nb", Pin: x.pin}, "secret")
		var c *Certificate
		if ask := errors.As(err, &c); x.ok != (err == nil) || ask != x.ask || ask && c.Changed != x.changed || !x.ok && len(*seen) != 0 {
			t.Errorf("%s: %v, %d requests", name, err, len(*seen))
		}
		s.Close()
	}
}

func TestKind(t *testing.T) {
	for in, want := range map[string]string{"cisco-ios": "ios", "Cisco IOS XR 7": "iosxr", "cisco_nxos": "nxos", "arista_eos": "eos", "juniper-junos": "junos", "paloalto_panos": "panos", "aruba-aoscx": "aoscx", "Aruba OS-CX": "aoscx", "mikrotik_routeros": "routeros", "ubuntu-24-04": "", "": "", "huawei_vrp": "vrp", "hp_comware": "comware", "nokia_sros": "sros", "cisco_asa": "asa", "fortinet": ""} {
		if got := kind(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
	for _, k := range kinds {
		if !configs.Known(k[1]) {
			t.Error(k)
		}
	}
}

// authority is trusted by the system in this test, and signs for any name.
func authority(t *testing.T) func(names ...string) tls.Certificate {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "CA"}, NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, ca, ca, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	made, _ := x509.ParseCertificate(der)
	roots = x509.NewCertPool()
	roots.AddCert(made)
	t.Cleanup(func() { roots = nil })
	return func(names ...string) tls.Certificate {
		x := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), NotAfter: time.Now().Add(time.Hour), ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
		for _, n := range names {
			if ip := net.ParseIP(n); ip != nil {
				x.IPAddresses = append(x.IPAddresses, ip)
			} else {
				x.DNSNames = append(x.DNSNames, n)
			}
		}
		der, err := x509.CreateCertificate(rand.Reader, x, made, key.Public(), key)
		if err != nil {
			t.Fatal(err)
		}
		return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
	}
}

// A certificate that the system trusts must also be for this server, also
// when the address is a number, which TLS does not tell the server.
func TestCertificateForAnotherServer(t *testing.T) {
	sign := authority(t)
	for _, x := range []struct {
		names   []string
		host    string
		pin     string
		ok      bool
		changed bool
		fine    bool
	}{
		{[]string{"127.0.0.1"}, "127.0.0.1", "", true, false, false},
		{[]string{"localhost"}, "localhost", "", true, false, false},
		{[]string{"attacker.example"}, "127.0.0.1", "", false, false, false},
		{[]string{"attacker.example"}, "127.0.0.1", "SHA256:00", false, true, false},
		{[]string{"attacker.example"}, "localhost", "", false, false, false},
		{[]string{"localhost"}, "localhost", "SHA256:00", false, true, true},
	} {
		h, seen := netbox(t, 1, "")
		s := httptest.NewUnstartedServer(h)
		s.TLS = &tls.Config{Certificates: []tls.Certificate{sign(x.names...)}}
		s.StartTLS()
		at := strings.Replace(s.URL, "127.0.0.1", x.host, 1) + "/nb"
		_, err := Fetch(t.Context(), Source{URL: at, Pin: x.pin}, "secret")
		var c *Certificate
		if x.ok && err != nil || !x.ok && (!errors.As(err, &c) || c.Changed != x.changed || c.Trusted != x.fine || len(*seen) != 0) {
			t.Errorf("%+v: %v %+v, %d requests", x, err, c, len(*seen))
		}
		s.Close()
	}
}

func TestAnswersThatTellTooMuch(t *testing.T) {
	token := strings.Repeat("s", 40)
	for name, x := range map[string]struct {
		code int
		body string
	}{
		"token in the error": {400, strings.Repeat("x", 290) + token},
		"many small ones":    {200, `{"count":1,"results":[` + strings.Repeat("{},", perPage) + `{}]}`},
	} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(x.code); w.Write([]byte(x.body)) }))
		if _, err := Fetch(t.Context(), Source{URL: s.URL}, token); err == nil || strings.Contains(err.Error(), "ss") {
			t.Error(name, err)
		}
		s.Close()
	}
}

// What is removed while the list is read must not hide another device.
func TestListThatMoves(t *testing.T) {
	for _, always := range []bool{false, true} {
		first, asked := 1, 0
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
			list := []any{}
			for i := first + offset; i <= 1000 && len(list) < perPage; i++ {
				list = append(list, map[string]any{"id": i, "name": fmt.Sprint("d", i)})
			}
			json.NewEncoder(w).Encode(map[string]any{"count": 1001 - first, "results": list})
			if asked++; asked == 1 || always {
				first++ // the first is removed
			}
		}))
		l, err := Fetch(t.Context(), Source{URL: s.URL}, "")
		if !always && (err != nil || len(l) != 999 || l[0].Name != "d2" || l[998].Name != "d1000") || always && !errors.Is(err, errMoved) {
			t.Error(always, len(l), err)
		}
		s.Close()
	}
}
