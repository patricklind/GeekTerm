package nettools

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestMAC(t *testing.T) {
	for in, want := range map[string]Mac{
		"0000.0C07.AC0a":    {Colons: "00:00:0c:07:ac:0a", Known: "HSRP", Number: 10, Link: "fe80::200:cff:fe07:ac0a"},
		"00:00:5E:00:01:ff": {Colons: "00:00:5e:00:01:ff", Known: "VRRP (IPv4)", Number: 255, Link: "fe80::200:5eff:fe00:1ff"},
		"00-00-0c-9f-f1-23": {Colons: "00:00:0c:9f:f1:23", Known: "HSRP version 2", Number: 0x123, Link: "fe80::200:cff:fe9f:f123"},
		"0180c200000e":      {Colons: "01:80:c2:00:00:0e", Known: "LLDP", Number: -1, Group: true},
		"ffff.ffff.ffff":    {Colons: "ff:ff:ff:ff:ff:ff", Known: "Broadcast", Number: -1, Group: true, Local: true},
		"02:42:ac:11:00:02": {Colons: "02:42:ac:11:00:02", Number: -1, Local: true, Link: "fe80::42:acff:fe11:2"},
		"001122-334455":     {Colons: "00:11:22:33:44:55", Number: -1, Link: "fe80::211:22ff:fe33:4455"},
		"001122334455":      {Colons: "00:11:22:33:44:55", Number: -1, Link: "fe80::211:22ff:fe33:4455"},
		"00:1b:21":          {Colons: "00:1b:21", Number: -1},
		"00000c":            {Colons: "00:00:0c", Number: -1},
	} {
		m, ok := parseMAC(in)
		if !ok {
			t.Errorf("%s was not read", in)
			continue
		}
		got := Mac{Colons: m.Colons, Known: m.Known, Number: m.Number, Group: m.Group, Local: m.Local, Link: m.Link}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v, not %+v", in, got, want)
		}
	}
	m, _ := parseMAC("0011.2233.4455")
	if m.Dots != "0011.2233.4455" || m.Hyphens != "00-11-22-33-44-55" {
		t.Error(m)
	}
	for _, in := range []string{"", "1.2.3.4", "10.20.30.40", "65010", "123456", "4200000000", "1.10", "::1", "fe80::1", "00:11:2", "0:1:2:3:4:5", "00:11:22:33:44:55:66", "0011:22:3344", "gg:11:22:33:44:55", "AS64500", "2001:db8:1:2:3:4:5:6", "::ffff:1.2.3.4", "00112233445566"} {
		if m, ok := parseMAC(in); ok {
			t.Errorf("%q was read as %s", in, m.Colons)
		}
	}
}

// registry stands for IANA, two registries and IEEE.
func registry(t *testing.T) (*Registries, *Makers, *[]string) {
	asked := &[]string{}
	mux := http.NewServeMux()
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*asked = append(*asked, r.URL.Path)
		mux.ServeHTTP(w, r)
	}))
	s.StartTLS()
	t.Cleanup(s.Close)
	// The same server without TLS, where nobody must be sent.
	plain := "http" + strings.TrimPrefix(s.URL, "https")
	say := func(path, text string) {
		mux.HandleFunc(path, func(w http.ResponseWriter, _ *http.Request) {
			w.Write([]byte(strings.NewReplacer("BASE", s.URL, "PLAIN", plain).Replace(text)))
		})
	}
	say("/iana/ipv4.json", `{"services":[[["8.0.0.0/8"],["PLAIN/","BASE/far/"]],[["8.8.0.0/16","193.0.0.0/8"],["BASE/near"]]]}`)
	say("/iana/ipv6.json", `{"services":[[["2001:600::/23"],["BASE/near/"]]]}`)
	say("/iana/asn.json", `{"services":[[["3154-3353","7"],["BASE/near/"]]]}`)
	say("/near/ip/8.8.8.8", `{"name":"GOGL","country":"US","port43":"whois.example","startAddress":"8.8.8.0","endAddress":"8.8.8.255",
		"cidr0_cidrs":[{"v4prefix":"8.8.8.0","length":24}],
		"events":[{"eventAction":"registration","eventDate":"2000-03-30T00:00:00-05:00"},{"eventAction":"last changed","eventDate":"2019-10-31T15:45:45-04:00"}],
		"entities":[
			{"roles":["registrant"],"vcardArray":["vcard",[["version",{},"text","4.0"],["fn",{},"text","SOME-MNT"],["kind",{},"text","individual"]]]},
			{"roles":["registrant"],"vcardArray":["vcard",[["fn",{},"text","Goo\u202egle\u001b[31m  LLC"],["kind",{},"text","org"],["adr",{},"text",["","",""]]]],
			 "entities":[{"roles":["abuse"],"vcardArray":["vcard",[["fn",{},"text","Abuse"],["email",{},"text","abuse@google.example"]]]},{"roles":["abuse"],"vcardArray":["vcard",[["email",{},"text","abuse@google.example"]]]}]}]}`)
	say("/near/ip/193.0.0.0/21", `{"name":"NET","startAddress":"193.0.0.0","endAddress":"193.0.7.255","remarks":[{"description":["A holder in a remark"]}]}`)
	say("/near/autnum/3333", `{"name":"RIPE-NCC-AS","startAutnum":3333,"endAutnum":3333}`)
	say("/near/autnum/7", `no JSON`)
	mux.HandleFunc("/near/ip/193.0.0.1", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, plain+"/", 302) })
	mux.HandleFunc("/near/ip/193.0.0.2", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(429) })
	say("/ieee/oui/oui.csv", "Registry,Assignment,Organization Name,Organization Address\r\nMA-L,00000C,\"Cisco Systems, Inc\",\"170 \"\"W\"\" Dr\"\r\nMA-L,70B3D5,IEEE Registration Authority,x\r\n")
	say("/ieee/oui28/mam.csv", "Registry,Assignment,Organization Name,Organization Address\r\nMA-M,0055DA0,Shinko Technos,x\r\n")
	say("/ieee/oui36/oui36.csv", "Registry,Assignment,Organization Name,Organization Address\r\nMA-S,70B3D5F2F,TELEPLATFORMS,x\r\n")
	c := s.Client()
	c.CheckRedirect = httpsClient().CheckRedirect
	return &Registries{client: c, iana: s.URL + "/iana/", lists: map[string]registryList{}},
		&Makers{path: filepath.Join(t.TempDir(), MakersFile), client: c, base: s.URL + "/ieee/"}, asked
}

func TestOwner(t *testing.T) {
	r, makers, asked := registry(t)
	ctx := context.Background()
	o, err := r.Owner(ctx, " 8.8.8.8 ", makers)
	want := &Owner{Kind: "address", Text: "8.8.8.8", Range: "8.8.8.0/24", Name: "GOGL", Holder: "Google[31m LLC", Country: "US", Abuse: []string{"abuse@google.example"}, Changed: "2019-10-31", Registry: "whois.example"}
	if err != nil || !reflect.DeepEqual(o, want) {
		t.Fatalf("%+v %v", o, err)
	}
	if o, err = r.Owner(ctx, "193.0.3.4/21", makers); err != nil || o.Holder != "A holder in a remark" || o.Range != "193.0.0.0 – 193.0.7.255" || o.Text != "193.0.0.0/21" {
		t.Fatal(o, err)
	}
	if o, err = r.Owner(ctx, "as3333", makers); err != nil || o.Text != "AS3333" || o.Name != "RIPE-NCC-AS" {
		t.Fatal(o, err)
	}
	// The lists of IANA are asked for once.
	n := 0
	for _, p := range *asked {
		if p == "/iana/ipv4.json" {
			n++
		}
	}
	if n != 1 {
		t.Fatal(*asked)
	}
	for in, part := range map[string]string{
		"193.0.0.1":        "did not answer", // sent on to an address without encryption
		"193.0.0.2":        "too often",
		"193.0.0.3":        errNobody.Error(),
		"11.0.0.1":         errNobody.Error(),
		"AS7":              "does not understand",
		"AS1":              errNobody.Error(),
		"example":          errOwner.Error(),
		"10.0.0.256":       errOwner.Error(),
		"aa.bb.cc.dd.ee.f": errOwner.Error(), // not a name to ask DNS about
		"a b.example":      errOwner.Error(),
		"":                 errOwner.Error(),
		"8.8.8.8/x":        errOwner.Error(),
	} {
		if _, err := r.Owner(ctx, in, makers); err == nil || !strings.Contains(err.Error(), part) {
			t.Errorf("%q: %v", in, err)
		}
	}
	// What is not public is told here, and nobody is asked.
	*asked = nil
	for in, use := range map[string]string{
		"10.1.2.3": "private", "100.64.1.1": "shared", "fe80::1": "link", "192.0.2.0/24": "special", "0.0.0.0/0": "mixed", "fd00::1": "private",
		"64512": "private", "AS64500": "special", "4200000001": "private", "1.0": "special", "AS 23456": "special",
	} {
		if o, err := r.Owner(ctx, in, makers); err != nil || o.Use != use {
			t.Errorf("%s: %+v %v", in, o, err)
		}
	}
	if o, err := r.Owner(ctx, "fe80::200:cff:fe07:ac0a", makers); err != nil || o.Mac == nil || o.Mac.Colons != "00:00:0c:07:ac:0a" {
		t.Error(o, err)
	}
	if len(*asked) != 0 {
		t.Error("asked", *asked)
	}
	stopped, stop := context.WithCancel(ctx)
	stop()
	if _, err := r.Owner(stopped, "8.8.8.8", makers); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
}

// A name is looked up, and the answer is about the address that it has.
func TestOwnerOfName(t *testing.T) {
	r, makers, asked := registry(t)
	r.resolve = func(_ context.Context, name, _ string) (netip.Addr, error) {
		switch name {
		case "dns.example":
			return netip.MustParseAddr("8.8.8.8"), nil
		case "sw1.example":
			return netip.MustParseAddr("fe80::1%en0"), nil
		}
		return netip.Addr{}, errors.New("nothing was found for " + name)
	}
	if o, err := r.Owner(t.Context(), " dns.example ", makers); err != nil || o.Asked != "dns.example" || o.Text != "8.8.8.8" || o.Name != "GOGL" {
		t.Errorf("%+v %v", o, err)
	}
	*asked = nil
	if o, err := r.Owner(t.Context(), "sw1.example", makers); err != nil || o.Asked != "sw1.example" || o.Use != "link" {
		t.Errorf("%+v %v", o, err)
	}
	if _, err := r.Owner(t.Context(), "gone.example", makers); err == nil || !strings.Contains(err.Error(), "nothing was found") {
		t.Error(err)
	}
	if len(*asked) != 0 {
		t.Error("asked", *asked)
	}
}

func TestMakers(t *testing.T) {
	r, m, _ := registry(t)
	ctx := context.Background()
	maker := func(m *Makers, in string) string {
		o, err := r.Owner(ctx, in, m)
		if err != nil {
			t.Fatal(err)
		}
		return o.Mac.Maker + "|" + o.Mac.Block
	}
	if m.Fetched() != "" || maker(m, "00:00:0c:11:22:33") != "|" {
		t.Fatal("a list from nowhere")
	}
	if err := m.Fetch(ctx); err != nil {
		t.Fatal(err)
	}
	again := &Makers{path: m.path}
	for _, m := range []*Makers{m, again} {
		if m.Fetched() == "" {
			t.Fatal("no day")
		}
		for in, want := range map[string]string{
			"00:00:0c:11:22:33": "Cisco Systems, Inc|00:00:0c",
			"00000C":            "Cisco Systems, Inc|00:00:0c",
			"0055.da0f.1234":    "Shinko Technos|00:55:da:0",
			"70b3.d5f2.f123":    "TELEPLATFORMS|70:b3:d5:f2:f",
			"70b3.d511.1111":    "IEEE Registration Authority|70:b3:d5",
			"02:00:0c:11:22:33": "|", // chosen by software
			"01:00:0c:cc:cc:cc": "|",
			"00:55:da:11:22:33": "|",
		} {
			if got := maker(m, in); got != want {
				t.Errorf("%s: %s", in, got)
			}
		}
	}
	// One that goes wrong leaves the old one.
	m.base += "nothing/"
	if err := m.Fetch(ctx); err == nil || maker(m, "00000C") != "Cisco Systems, Inc|00:00:0c" {
		t.Error(err)
	}
	if st, err := os.Stat(m.path); err != nil || st.Size() == 0 {
		t.Error(err)
	}
}
