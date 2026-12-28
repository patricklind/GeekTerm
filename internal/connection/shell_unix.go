//go:build !windows

package connection

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// known are those that can be started as a login shell. The list of the system
// may also have programs such as tmux and git-shell.
var known = []string{"bash", "zsh", "fish", "sh", "dash", "ksh", "mksh", "tcsh", "csh", "nu", "pwsh"}

func standardShell() (Shell, error) {
	p := os.Getenv("SHELL")
	if p == "" {
		p = "/bin/sh"
	}
	return Shell{Name: filepath.Base(p), path: p, args: []string{p, "-l"}}, nil
}

// Shells are those that this computer has, apart from the choice of the standard one.
func Shells() []Shell {
	b, _ := os.ReadFile("/etc/shells")
	list := strings.Split(string(b), "\n")
	for _, dir := range []string{"/opt/homebrew/bin", "/usr/local/bin"} {
		for _, n := range known {
			list = append(list, filepath.Join(dir, n))
		}
	}
	return shells(list)
}

func shells(list []string) []Shell {
	out, seen := []Shell{}, map[string]bool{}
	for _, p := range list {
		p = strings.TrimSpace(p)
		name := filepath.Base(p)
		if !filepath.IsAbs(p) || !slices.Contains(known, name) {
			continue
		}
		if st, err := os.Stat(p); err != nil || st.IsDir() || st.Mode()&0o111 == 0 {
			continue
		}
		// /bin is often another name for /usr/bin.
		dir, err := filepath.EvalSymlinks(filepath.Dir(p))
		if err != nil || seen[filepath.Join(dir, name)] {
			continue
		}
		seen[filepath.Join(dir, name)] = true
		s := Shell{ID: p, Name: name + " (" + p + ")", path: p, args: []string{p, "-l"}}
		if name == "sh" || name == "dash" { // older ones do not know -l
			s.args = []string{"-" + name}
		}
		out = append(out, s)
	}
	return out
}
