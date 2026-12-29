// Command notices collects the licences of everything that is part of the
// program and prints them. Most of them require that. Run it from the root of
// the project, after npm ci.
package main

import (
	"bufio"
	"bytes"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

var licence = regexp.MustCompile(`(?i)^(licen[cs]e|copying|notice)([.-].*)?$`)

func main() {
	log.SetFlags(0)
	dirs := map[string]string{} // name and version -> folder
	for _, target := range []string{"darwin", "windows", "linux"} {
		cmd := exec.Command("go", "list", "-deps", "-f", "{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}\t{{.Dir}}{{end}}{{end}}", "./cmd/desktop")
		cmd.Env = append(os.Environ(), "GOOS="+target, "GOARCH=arm64", "CGO_ENABLED=1")
		for _, l := range output(cmd) {
			name, dir, _ := strings.Cut(l, "\t")
			dirs[name] = dir
		}
	}
	npm := "npm"
	if runtime.GOOS == "windows" {
		npm = "npm.cmd"
	}
	cmd := exec.Command(npm, "ls", "--omit=dev", "--all", "--parseable", "--long")
	cmd.Dir = "frontend"
	for _, l := range output(cmd) {
		// folder:name@version, where a Windows folder has a colon of its own
		i := strings.LastIndex(l, ":")
		if dir := l[:i]; strings.Contains(dir, "node_modules") {
			dirs[l[i+1:]] = dir
		}
	}
	// The interface half of Wails comes without its licence, which is the same.
	for n := range dirs {
		if strings.HasPrefix(n, "@wailsio/runtime@") {
			for m, dir := range dirs {
				if strings.HasPrefix(m, "github.com/wailsapp/wails/v3 ") {
					dirs[n] = dir
				}
			}
		}
	}
	names := []string{}
	for n := range dirs {
		names = append(names, n)
	}
	slices.Sort(names)
	w := bufio.NewWriter(os.Stdout)
	defer w.Flush()
	fmt.Fprintln(w, "GeekTerm contains the following software.")
	goroot := strings.Join(output(exec.Command("go", "env", "GOROOT")), "")
	if _, err := os.Stat(filepath.Join(goroot, "LICENSE")); err != nil {
		goroot = filepath.Dir(goroot) // Homebrew keeps it one level up
	}
	show(w, "Go "+runtime.Version(), goroot)
	for _, n := range names {
		show(w, n, dirs[n])
	}
	showNOC(w)
}

func showNOC(w *bufio.Writer) {
	path := filepath.Join("data", "noc", "THIRD_PARTY_NOTICES-napalm-logs.txt")
	b, err := os.ReadFile(path)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Fprintf(w, "\n%s\n%s\n\n%s\n", strings.Repeat("=", 72), "NOC CLI parser definitions derived from napalm-logs", bytes.TrimSpace(b))
}

func output(cmd *exec.Cmd) []string {
	cmd.Stderr = os.Stderr
	b, err := cmd.Output()
	if err != nil {
		log.Fatal(cmd, ": ", err)
	}
	return strings.FieldsFunc(string(b), func(r rune) bool { return r == '\n' || r == '\r' })
}

func show(w *bufio.Writer, name, dir string) {
	files, err := os.ReadDir(dir)
	if err != nil {
		log.Fatal(err)
	}
	found := false
	for _, f := range files {
		if f.IsDir() || !licence.MatchString(f.Name()) {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, f.Name()))
		if err != nil {
			log.Fatal(err)
		}
		found = true
		fmt.Fprintf(w, "\n%s\n%s (%s)\n\n%s\n", strings.Repeat("=", 72), name, f.Name(), bytes.TrimSpace(b))
	}
	if !found {
		log.Fatal("no licence found for ", name, " in ", dir)
	}
}
