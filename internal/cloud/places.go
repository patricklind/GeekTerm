// Package cloud keeps several computers alike through a folder that the user's
// own cloud program carries between them. It talks to no server and needs no
// account: it reads and writes encrypted files, one for each computer.
package cloud

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Place is a folder that a cloud program keeps alike on several computers.
type Place struct {
	Kind string `json:"kind"` // icloud, onedrive, google, dropbox
	Name string `json:"name"`
	Path string `json:"path"`
}

// Google calls the folder by a name in the user's language.
var myDrive = []string{"My Drive", "Mit drev"}

// Places finds the cloud programs that this computer has.
func Places() []Place {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	return places(runtime.GOOS, home, os.Getenv)
}

func places(system, home string, env func(string) string) []Place {
	out, seen := []Place{}, map[string]bool{}
	add := func(kind, name, path string) {
		if st, err := os.Stat(path); path == "" || err != nil || !st.IsDir() {
			return
		}
		// One folder may be there under two names.
		if real, err := filepath.EvalSymlinks(path); err == nil && !seen[real] {
			seen[real] = true
			out = append(out, Place{kind, name, path})
		}
	}
	google := func(name, root string) {
		for _, m := range myDrive {
			add("google", name, filepath.Join(root, m))
		}
	}
	switch system {
	case "darwin":
		add("icloud", "iCloud Drive", filepath.Join(home, "Library", "Mobile Documents", "com~apple~CloudDocs"))
		root := filepath.Join(home, "Library", "CloudStorage")
		list, _ := os.ReadDir(root)
		for _, e := range list {
			n, p := e.Name(), filepath.Join(root, e.Name())
			brand, account, _ := strings.Cut(n, "-")
			label := func(s string) string {
				if account != "" {
					return s + " · " + account
				}
				return s
			}
			switch brand {
			case "OneDrive":
				add("onedrive", label("OneDrive"), p)
			case "GoogleDrive":
				google(label("Google Drive"), p)
			case "Dropbox":
				add("dropbox", label("Dropbox"), p)
			}
		}
	case "windows":
		add("onedrive", "OneDrive · Business", env("OneDriveCommercial"))
		add("onedrive", "OneDrive", env("OneDriveConsumer"))
		add("onedrive", "OneDrive", env("OneDrive"))
		add("icloud", "iCloud Drive", filepath.Join(home, "iCloudDrive"))
		google("Google Drive", `G:\`)
	default:
		add("onedrive", "OneDrive", filepath.Join(home, "OneDrive"))
	}
	add("dropbox", "Dropbox", filepath.Join(home, "Dropbox"))
	google("Google Drive", filepath.Join(home, "Google Drive"))
	return out
}

// In tells which cloud program carries a folder, or "" for none.
func In(path string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return in(runtime.GOOS, home, path, os.Getenv)
}

func in(system, home, path string, env func(string) string) string {
	path = real(path)
	list := places(system, home, env)
	if system == "darwin" {
		storage := filepath.Join(home, "Library", "CloudStorage")
		if list = append(list, Place{Name: "a cloud service", Path: storage}); len(list) > 1 && list[0].Kind == "icloud" {
			// With "Desktop & Documents Folders" on, these are in iCloud Drive.
			for _, d := range []string{"Desktop", "Documents"} {
				if _, err := os.Lstat(filepath.Join(list[0].Path, d)); err == nil {
					list = append(list, Place{"icloud", "iCloud Drive", filepath.Join(home, d)})
				}
			}
		}
	}
	for _, p := range list {
		rel, err := filepath.Rel(real(p.Path), path)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return p.Name
		}
	}
	return ""
}

// real follows links, also when the last part is not made yet.
func real(path string) string {
	if p, err := filepath.EvalSymlinks(path); err == nil {
		return p
	}
	if up := filepath.Dir(path); up != path {
		return filepath.Join(real(up), filepath.Base(path))
	}
	return path
}
