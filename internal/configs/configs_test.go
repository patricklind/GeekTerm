package configs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math/rand"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/credentials"
	"github.com/geekterm/geekterm/internal/database"
	"github.com/zalando/go-keyring"
)

type device map[string]string

func (d device) Run(cmd string, _ time.Duration) (string, error) {
	if s, ok := d[cmd]; ok {
		return s, nil
	}
	return d["*"], nil
}

func TestFetch(t *testing.T) {
	ios := "Building configuration...\n\nCurrent configuration : 99 bytes\nhostname sw1\n!\nend\n"
	for name, c := range map[string]struct {
		d             device
		id, cmd       string
		kind, has, no string
	}{
		"ios":              {device{"show version": "Cisco IOS XE Software, Version 17.3", "show running-config": ios}, "", "", "ios", "hostname sw1", ""},
		"xr before ios":    {device{"show version": "Cisco IOS XR Software, Version 7.3", "show running-config": "hostname r1\nend"}, "", "", "iosxr", "hostname r1", ""},
		"nxos":             {device{"show version": "Cisco Nexus Operating System (NX-OS) Software", "show running-config": "hostname n1"}, "", "", "nxos", "hostname n1", ""},
		"huawei":           {device{"show version": "        ^\nError: Unrecognized command found at '^' position.", "display version": "Huawei Versatile Routing Platform Software\nVRP (R) software", "display current-configuration": "sysname h1\nreturn"}, "", "", "vrp", "sysname h1", ""},
		"mikrotik":         {device{"show version": "bad command name show (line 1 column 1)", "/export terse": "# 2026-01-01 by RouterOS 7\n/ip address"}, "", "", "routeros", "/ip address", ""},
		"fortinet":         {device{"show version": "command parse error before 'version'\nCommand fail. Return code -61", "show": "config system global\nend"}, "", "", "fortios", "config system global", ""},
		"nokia, new kind":  {device{"show version": "TiMOS-B-22.10", "admin display-config": "MINOR: MGMT_CORE #2201: Unknown element", "admin show configuration | no-more": "configure {\n}"}, "", "", "sros", "configure {", ""},
		"chosen":           {device{"show running-config": ios}, "ios", "", "ios", "hostname sw1", ""},
		"own command":      {device{"show conf": "abc"}, "", "show conf", "", "abc", ""},
		"not enabled":      {device{"*": "              ^\n% Invalid input detected at '^' marker."}, "ios", "", "", "", "log in with enable first: % Invalid input"},
		"cut off":          {device{"show running-config": "hostname sw1\n!"}, "ios", "", "", "", "not whole"},
		"empty":            {device{"*": "\n"}, "junos", "", "", "", "no configuration"},
		"palo alto":        {device{"show version": "Invalid syntax.", "display version": "Unknown command: display", "show system info": "hostname: fw1\nsw-version: 11.1.2", "show config running": "config {\n  a;\n}"}, "", "", "panos", "config {", ""},
		"firepower":        {device{"show version": "Model : Cisco Firepower 2110 Threat Defense (77) Version 7.0.1", "show running-config": "hostname f\nCryptochecksum:1\n: end"}, "", "", "asa", "hostname f", ""},
		"own, kind found":  {device{"show version": "Cisco IOS Software", "show run all": "abc"}, "", "show run all", "ios", "abc", ""},
		"low rights":       {device{"*": "Building configuration...\n\nCurrent configuration : 55 bytes\n!\nboot-start-marker\nboot-end-marker\n!\nend"}, "ios", "", "", "", "whole configuration"},
		"junos, hidden":    {device{"*": "system {\n    root-authentication { /* ACCESS-DENIED */ };\n}"}, "junos", "", "", "", "left parts"},
		"junos":            {device{"*": "system {\n    host-name a;\n}\n\n{master:0}"}, "junos", "", "junos", "host-name", ""},
		"junos, cut":       {device{"*": "system {\n    services {\n        ssh;\n    }"}, "junos", "", "", "", "not whole"},
		"nokia, no rights": {device{"admin display-config": "MINOR: CLI Command not allowed for this user.", "*": "Error: Bad command."}, "sros", "", "", "", "refused the command: Error: Bad"},
		"mikrotik, rights": {device{"*": "not enough permissions (9)"}, "routeros", "", "", "", "refused"},
		"mikrotik, cut":    {device{"*": "# 2026 by RouterOS 7\n/ip address\n#error exporting /interface"}, "routeros", "", "", "", "left parts"},
		"fortinet, cut":    {device{"*": "config system global\n set x"}, "fortios", "", "", "", "not whole"},
		"aruba, rights":    {device{"*": "Cannot execute command. Command not allowed."}, "aoscx", "", "", "", "refused"},
		"nexus, cut":       {device{"*": "some text"}, "nxos", "", "", "", "whole configuration"},
		"huawei, rights":   {device{"*": "Error: No permission to run the command."}, "vrp", "", "", "", "refused"},
		"xr, rights":       {device{"*": "% This command is not authorized"}, "iosxr", "", "", "", "refused"},
		"nobody knows it":  {device{"*": "hello"}, "", "", "", "", "does not know"},
		"a Linux computer": {device{"*": "zsh: command not found: show"}, "", "", "", "", "does not know"},
	} {
		text, kind, err := Fetch(c.d, c.id, c.cmd)
		if c.no != "" {
			if err == nil || !strings.Contains(err.Error(), c.no) || text != "" {
				t.Errorf("%s: %q %v", name, text, err)
			}
		} else if err != nil || kind != c.kind || !strings.Contains(text, c.has) {
			t.Errorf("%s: %q %q %v", name, kind, text, err)
		}
	}
	// A configuration may hold such words itself.
	long := strings.Repeat("interface x\n", 20) + "Error: this is a banner\n"
	if refusal(long) != "" {
		t.Error("a whole configuration was taken for a refusal")
	}
}

func TestCompare(t *testing.T) {
	a := "! Last configuration change at 10:00\nhostname sw1\ninterface Gi1\n description a\n switchport access vlan 10\n speed 100\n duplex full\n mtu 1500\ninterface Gi2\n shutdown\nend"
	b := "! Last configuration change at 11:00\nhostname sw1\ninterface Gi1\n description a\n switchport access vlan 10\n speed 100\n duplex full\n mtu 9000\ninterface Gi2\n shutdown\nend"
	d := Compare(a, b, "ios", "ios")
	var s []string
	for _, r := range d.Rows {
		s = append(s, r.Op+r.Text)
	}
	want := "@interface Gi1| switchport access vlan 10|  speed 100|  duplex full|- mtu 1500|+ mtu 9000| interface Gi2|  shutdown| end"
	if got := strings.Join(s, "|"); got != strings.Replace(want, "| switchport", "|  switchport", 1) || d.Added != 1 || d.Removed != 1 {
		t.Errorf("%q %+v", got, d)
	}
	if !same(a, strings.Replace(a, "10:00", "12:00", 1), "ios") || same(a, b, "ios") || same(a, a+"\nx", "ios") {
		t.Error("what changes by itself, or not")
	}
	if !same("set password ENC abc", "set password ENC xyz", "fortios") || same("set password ENC abc", "set password ENC xyz", "ios") {
		t.Error("fortios passwords")
	}
	// Lines that come and go by themselves are no change.
	x, y := "hostname a\nend", "! NVRAM config last updated at 10:00\n*Mar  1 00:12:01.123: %LINK-3-UPDOWN: Interface up\nhostname a\nend"
	if d := Compare(x, y, "ios", "ios"); !same(x, y, "ios") || d.Added != 0 || len(d.Rows) != 0 {
		t.Error("a line that came by itself", d)
	}
	forti := func(user, key, name string) string {
		begin := "-----BEGIN " + "ENCRYPTED PRIVATE KEY-----"
		end := "-----END " + "ENCRYPTED PRIVATE KEY-----"
		return "#config-version=FGT60F-7.2.5:opmode=0:vdom=0:user=" + user + "\nset private-key \"" + begin + "\n" + key + "\n" + end + "\"\nset name " + name
	}
	if !same(forti("a", "MII1", "n"), forti("b", "MII2\nMII3", "n"), "fortios") || same(forti("a", "MII1", "n"), forti("a", "MII1", "m"), "fortios") {
		t.Error("fortios keys")
	}
	if d := Compare("", "", "", ""); d.Rows == nil || len(d.Rows) != 0 {
		t.Error(d)
	}
}

// Whatever the two texts are, the rows must give both of them back.
func TestCompareIsWhole(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	text := func() []string {
		l := make([]string, r.Intn(40))
		for i := range l {
			l[i] = fmt.Sprint("line ", r.Intn(12))
		}
		return l
	}
	for range 3000 {
		a, b := text(), text()
		var p [][2]int
		match(a, b, 0, 0, &p)
		x, y := -1, -1
		for _, q := range p {
			if q[0] <= x || q[1] <= y || a[q[0]] != b[q[1]] {
				t.Fatalf("%q %q %v", a, b, p)
			}
			x, y = q[0], q[1]
		}
	}
	var big, other []string
	for i := range 60000 {
		big = append(big, fmt.Sprint(" line ", i%30000))
		other = append(other, fmt.Sprint(" other ", i%7))
	}
	from := time.Now()
	Compare(strings.Join(big, "\n"), strings.Join(other, "\n"), "", "")
	if d := Compare(strings.Join(big, "\n"), strings.Join(append(big[:500:500], big[510:]...), "\n"), "", ""); d.Removed != 10 || d.Added != 0 {
		t.Error(d.Added, d.Removed)
	}
	if time.Since(from) > 10*time.Second {
		t.Error("slow", time.Since(from))
	}
}

type vault struct {
	v    map[string]string
	fail bool
}

func (v *vault) Store(s string) (string, error) {
	if v.fail {
		return "", errors.New("locked")
	}
	r := fmt.Sprint("keychain://", len(v.v))
	v.v[r] = s
	return r, nil
}

func (v *vault) Resolve(_ context.Context, ref string) (*credentials.Secret, error) {
	if s, ok := v.v[ref]; ok && !v.fail {
		return credentials.NewSecret([]byte(s)), nil
	}
	if v.fail {
		return nil, errors.New("locked")
	}
	return nil, keyring.ErrNotFound
}

func TestStore(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "x.db")
	db, err := database.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	v := &vault{v: map[string]string{}, fail: true}
	s := &Store{DB: db, Vault: v}
	dev := Version{Device: "d1", Name: "sw1", Host: "10.0.0.1", Kind: "ios"}
	if _, err := s.Save(ctx, dev, "x"); err == nil {
		t.Fatal("saved without a key")
	}
	v.fail = false
	one := "interface Gi1\n snmp-server community topsecret RO\n vlan 30\nend\n"
	for i, c := range []struct{ text, state string }{{one, "first"}, {strings.Replace(one, "Gi1", "Gi2", 1), "changed"}, {"! Last configuration change at y\n" + strings.Replace(one, "Gi1", "Gi2", 1), "same"}, {strings.Replace(one, "30", "40", 1), "changed"}} {
		if st, err := s.Save(ctx, dev, c.text); err != nil || st != c.state {
			t.Error(i, st, err)
		}
	}
	list, err := s.Versions(ctx, "d1")
	if err != nil || len(list) != 3 || len(v.v) != 1 {
		t.Fatal(list, err)
	}
	if _, text, err := s.Read(ctx, list[2].ID); err != nil || text != one {
		t.Errorf("%q %v", text, err)
	}
	if d, err := s.Compare(ctx, list[2].ID, list[0].ID); err != nil || d.Added != 1 || d.Removed != 1 {
		t.Error(d, err)
	}
	if h, err := s.Find(ctx, "VLAN 40"); err != nil || len(h.Hits) != 1 || h.Hits[0].Line != 3 || h.Hits[0].Section != "interface Gi1" {
		t.Error(h, err)
	}
	if h, _ := s.Find(ctx, "vlan 30"); len(h.Hits) != 0 {
		t.Error("an old version was searched")
	}
	if d, err := s.Devices(ctx); err != nil || len(d) != 1 || d[0].Count != 3 || d[0].Name != "sw1" {
		t.Error(d, err)
	}

	// Nothing readable is in the file, and a row cannot be passed off as another.
	var data []byte
	if err := db.QueryRow("SELECT data FROM configs WHERE id=?", list[0].ID).Scan(&data); err != nil || bytes.Contains(data, []byte("topsecret")) {
		t.Error("readable", err)
	}
	if _, err := db.Exec("UPDATE configs SET data=? WHERE id=?", data, list[1].ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Read(ctx, list[1].ID); err == nil || !strings.Contains(err.Error(), "damaged") {
		t.Error("another row's data was accepted", err)
	}

	// One that cannot be read does not stop the search.
	if _, err := s.Save(ctx, Version{Device: "d2", Name: "sw2", Kind: "ios"}, "vlan 40"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE configs SET data=x'00' WHERE device='d2'"); err != nil {
		t.Fatal(err)
	}
	if h, err := s.Find(ctx, "vlan 40"); err != nil || len(h.Hits) != 1 || len(h.Skipped) != 1 || h.Skipped[0] != "sw2" {
		t.Error(h, err)
	}
	if _, err := db.Exec("DELETE FROM configs WHERE device='d2'"); err != nil {
		t.Fatal(err)
	}

	// A clock that was ahead does not keep an old version the newest.
	if _, err := db.Exec("UPDATE configs SET at=at+100000 WHERE id=?", list[0].ID); err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"changed", "same"} {
		if st, err := s.Save(ctx, dev, "after"); err != nil || st != want {
			t.Error(i, st, err)
		}
	}

	// Without its key nothing is made anew.
	v.fail = true
	if _, err := s.Save(ctx, dev, "y"); err == nil || !strings.Contains(err.Error(), "could not be read") || len(v.v) != 1 {
		t.Error(err)
	}
	if list, err = s.Versions(ctx, "d1"); err != nil || len(list) != 4 {
		t.Fatal(list, err)
	}
	if err := s.Delete(ctx, []string{list[0].ID, list[1].ID, list[2].ID, list[3].ID}); err != nil {
		t.Error(err)
	}
	if d, _ := s.Devices(ctx); len(d) != 0 {
		t.Error(d)
	}
	// With nothing left, a key that is gone is replaced, but not one that is only locked.
	if _, err := s.Save(ctx, dev, "y"); err == nil {
		t.Error("saved while the keychain was locked")
	}
	v.fail = false
	clear(v.v)
	if st, err := s.Save(ctx, dev, "y"); err != nil || st != "first" {
		t.Error(st, err)
	}
}
