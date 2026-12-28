package update

import (
	"testing"

	"golang.org/x/sys/windows/registry"
)

func TestListed(t *testing.T) {
	const key = `Software\GeekTermTest`
	dir := t.TempDir()
	k, _, err := registry.CreateKey(registry.CURRENT_USER, key, registry.ALL_ACCESS)
	if err != nil {
		t.Fatal(err)
	}
	defer registry.DeleteKey(registry.CURRENT_USER, key)
	defer k.Close()
	for n, v := range map[string]string{"InstallLocation": dir + `\`, "DisplayVersion": "0.7.0", "DisplayName": "GeekTerm version 0.7.0"} {
		if err := k.SetStringValue(n, v); err != nil {
			t.Fatal(err)
		}
	}
	want := func(version, name string) {
		t.Helper()
		v, _, _ := k.GetStringValue("DisplayVersion")
		n, _, _ := k.GetStringValue("DisplayName")
		if v != version || n != name {
			t.Fatal(v, n)
		}
	}
	listed(key, t.TempDir(), "0.9.0") // another copy
	want("0.7.0", "GeekTerm version 0.7.0")
	listed(key, dir, "0.9.0")
	want("0.9.0", "GeekTerm version 0.9.0")
}
