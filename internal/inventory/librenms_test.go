package inventory

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestFilterNMS(t *testing.T) {
	for in, want := range map[string]string{"": "", "?status=active&location=Kbh": "location=Kbh&status=active", "os=ios&os=nxos": "os=ios&os=nxos"} {
		if got, err := Filter(NMS, in); got != want || err != nil {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	// LibreNMS would give everything for these.
	for _, bad := range []string{"status=nonsense", "status=up&status=down", "site=cph", "location=", "type=os&query=ios", "location", "a=%zz"} {
		if _, err := Filter(NMS, bad); err == nil {
			t.Error(bad)
		}
	}
}

func TestFetchNMS(t *testing.T) {
	asked, list := "", []any{
		map[string]any{"device_id": 1, "hostname": "192.0.2.1", "sysName": "core-1", "display": "192.0.2.1", "ip": nil, "os": "iosxe", "hardware": "C9300", "type": "network", "location": "København", "status": 1, "ignore": 0, "disabled": 0, "community": "s3cret"},
		map[string]any{"device_id": 2, "hostname": "fw.lan", "sysName": "fw", "display": "", "ip": "10.0.0.2", "overwrite_ip": "10.9.9.9", "os": "fortigate", "type": "firewall", "location": nil, "status": "0", "ignore": false, "disabled": "0"},
		map[string]any{"device_id": 2, "hostname": "twice"},
		map[string]any{"device_id": 3, "hostname": "old.lan", "display": "Old\x1b[31m", "ip": nil, "os": "junos", "status": true, "disabled": true},
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked += r.Method + " " + r.URL.String() + "\n"
		if r.Header.Get("X-Auth-Token") != "1|abc" || r.Header.Get("Authorization") != "" {
			w.WriteHeader(401)
			return
		}
		if r.URL.Path != "/nms/api/v0/devices" {
			w.WriteHeader(404)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"status": "ok", "count": len(list), "devices": list})
	}))
	defer s.Close()
	src := Source{Kind: NMS, URL: s.URL + "/nms/"}
	l, err := Fetch(t.Context(), src, "1|abc")
	if err != nil || len(l) != 3 {
		t.Fatal(l, err)
	}
	if d := l[0]; d.Key != s.URL+"/nms/device/1/" || d.Name != "core-1" || d.Address != "192.0.2.1" || d.Host != "192.0.2.1" || d.Site != "København" || d.Role != "network" || d.Kind != "ios" || d.Status != "up" {
		t.Errorf("%+v", d)
	}
	if d := l[1]; d.Name != "fw" || d.Address != "10.9.9.9" || d.Host != "fw.lan" || d.Kind != "fortios" || d.Status != "down" {
		t.Errorf("%+v", d)
	}
	if d := l[2]; d.Name != "Old[31m" || d.Address != "old.lan" || d.Status != "disabled" {
		t.Errorf("%+v", d)
	}
	if strings.Contains(fmt.Sprint(l), "s3cret") {
		t.Error("the SNMP secret was kept")
	}
	asked = ""
	src.Filter = "status=active&location=køBEN&os=IOSXE"
	if l, err = Fetch(t.Context(), src, "1|abc"); err != nil || len(l) != 1 || asked != "GET /nms/api/v0/devices?type=active\n" {
		t.Error(l, err, asked)
	}
	asked = ""
	src.Filter = "location=a b"
	if l, err = Fetch(t.Context(), src, "1|abc"); err != nil || len(l) != 0 || asked != "GET /nms/api/v0/devices?query=a+b&type=location\n" {
		t.Error(l, err, asked)
	}
	src.Filter = ""
	if _, err = Fetch(t.Context(), src, "bad"); err == nil || err.Error() != "LibreNMS did not accept the token, or the token may not see devices" {
		t.Error(err)
	}
	if _, err = Fetch(t.Context(), Source{Kind: NMS, URL: s.URL}, "1|abc"); err == nil || !strings.Contains(err.Error(), "no LibreNMS") {
		t.Error(err)
	}
	list = []any{map[string]any{"device_id": 1, "hostname": "10.0.0.1", "sysName": "sw1", "display": "{{ $sysName_fallback }} ({{ $ip }})", "ip": "10.0.0.1"}, map[string]any{"device_id": 2, "hostname": "b.lan", "sysName": "b", "display": "{{ $sysName }}"}, map[string]any{"device_id": 3, "hostname": "c.lan", "sysName": "c", "display": "{{ $other }}"}}
	src.Filter = "display=sw1"
	if l, err = Fetch(t.Context(), src, "1|abc"); err != nil || len(l) != 1 || l[0].Name != "sw1 (10.0.0.1)" {
		t.Error(l, err)
	}
	src.Filter = ""
	if l, err = Fetch(t.Context(), src, "1|abc"); err != nil || len(l) != 3 || l[1].Name != "b" || l[2].Name != "c" {
		t.Error(l, err)
	}
	list = nil
	if _, err = Fetch(t.Context(), src, "1|abc"); err == nil {
		t.Error("null was taken for a list")
	}
	list = []any{}
	if _, err = Fetch(t.Context(), src, "1|abc"); err == nil || !strings.Contains(err.Error(), "may see none") {
		t.Error(err)
	}
	for i := range mostAll + 1 {
		list = append(list, map[string]any{"device_id": i + 1})
	}
	if _, err = Fetch(t.Context(), src, "1|abc"); err == nil || !strings.Contains(err.Error(), "more than") {
		t.Error(err)
	}
}

// TestLabLibreNMS reads from a real server: LAB_LIBRENMS is its address, and
// LAB_LIBRENMS_TOKEN a token of a user that may only read.
func TestLabLibreNMS(t *testing.T) {
	at, token := os.Getenv("LAB_LIBRENMS"), os.Getenv("LAB_LIBRENMS_TOKEN")
	if at == "" {
		t.Skip("LAB_LIBRENMS is not set")
	}
	get := func(filter string) []Device {
		t.Helper()
		l, err := Fetch(t.Context(), Source{Kind: NMS, URL: at, Filter: filter}, token)
		if err != nil {
			t.Fatal(filter, err)
		}
		return l
	}
	all := get("")
	for _, d := range all {
		if d.Name == "" || d.Address == "" || !strings.HasPrefix(d.Key, at+"/device/") {
			t.Errorf("%+v", d)
		}
	}
	count := map[string]int{}
	for _, d := range all {
		count[d.Status]++
	}
	for _, s := range []string{"up", "down", "ignored", "disabled"} {
		if n := len(get("status=" + s)); n != count[s] {
			t.Errorf("%s: %d, but the server says %d", s, count[s], n)
		}
	}
	d := all[len(all)-1]
	some := get("status=active&location=" + d.Site + "&os=" + d.Platform)
	if !slices.ContainsFunc(some, func(x Device) bool { return x.Key == d.Key }) || len(some) >= len(all) {
		t.Error(len(some), d)
	}
	t.Logf("%d devices %v, %d with the filter; the last is %+v", len(all), count, len(some), d)
	if _, err := Fetch(t.Context(), Source{Kind: NMS, URL: at}, "wrong"); err == nil || !strings.Contains(err.Error(), "token") {
		t.Error("a token that is wrong:", err)
	}
}
