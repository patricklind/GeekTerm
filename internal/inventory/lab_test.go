package inventory

import (
	"os"
	"strings"
	"testing"
)

// TestLabNetBox reads from a real server: LAB_NETBOX is its address, and
// LAB_NETBOX_TOKEN a token that may read devices and virtual machines.
func TestLabNetBox(t *testing.T) {
	at, token := os.Getenv("LAB_NETBOX"), os.Getenv("LAB_NETBOX_TOKEN")
	if at == "" {
		t.Skip("LAB_NETBOX is not set")
	}
	all, err := Fetch(t.Context(), Source{URL: at, Machines: true}, token)
	if err != nil {
		t.Fatal(err)
	}
	seen, addresses, machines := map[string]bool{}, 0, 0
	for _, d := range all {
		if seen[d.Key] || d.Name == "" || !strings.HasPrefix(d.Key, at) {
			t.Errorf("%+v", d)
		}
		seen[d.Key] = true
		if d.Address != "" {
			addresses++
		}
		if strings.Contains(d.Key, "/virtual-machines/") {
			machines++
		}
	}
	active, err := Fetch(t.Context(), Source{URL: at, Filter: "status=active"}, token)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range active {
		if d.Status != "active" {
			t.Errorf("%+v", d)
		}
	}
	if len(all) == 0 || len(active) == 0 {
		t.Fatal("it has no devices")
	}
	t.Logf("%d, of which %d active devices, %d with an address and %d virtual; the first is %+v", len(all), len(active), addresses, machines, all[0])
	if _, err := Fetch(t.Context(), Source{URL: at, Filter: "status=nonsense"}, token); err == nil || !strings.Contains(err.Error(), "filter") {
		t.Error("a filter that is wrong:", err)
	}
	if _, err := Fetch(t.Context(), Source{URL: at}, "nbt_wrong.token"); err == nil || !strings.Contains(err.Error(), "token") {
		t.Error("a token that is wrong:", err)
	}
}
