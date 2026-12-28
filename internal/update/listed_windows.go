package update

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// The name that the installer gives GeekTerm; see AppId in geekterm.iss.
const listing = `Software\Microsoft\Windows\CurrentVersion\Uninstall\{7D3E0F0B-5B0C-4E39-9C1E-6A0C3B6E52D1}_is1`

// Listed corrects the version in the list of installed programs, which only the
// installer writes otherwise. Nothing is done for a copy that is not in the list.
func Listed(version string) {
	if exe, err := self(); err == nil {
		listed(listing, filepath.Dir(exe), version)
	}
}

func listed(key, dir, version string) {
	k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	at, _, err := k.GetStringValue("InstallLocation")
	was, _, err2 := k.GetStringValue("DisplayVersion")
	if err != nil || err2 != nil || was == version {
		return
	}
	// A folder can be written in more than one way, such as with a short name.
	a, err := os.Stat(at)
	b, err2 := os.Stat(dir)
	if err != nil || err2 != nil || !os.SameFile(a, b) {
		return
	}
	if name, _, err := k.GetStringValue("DisplayName"); err == nil && was != "" && strings.Contains(name, was) {
		_ = k.SetStringValue("DisplayName", strings.Replace(name, was, version, 1))
	}
	_ = k.SetStringValue("DisplayVersion", version)
}
