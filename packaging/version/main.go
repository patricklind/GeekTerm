// Works out the next version and writes it where a version is written.
//
//	go run ./packaging/version               says what the next version is, and why
//	go run ./packaging/version -write        writes it to the four files
//	go run ./packaging/version -set 1.2.0-rc.1 -write
//
// The rules are in VERSION.md. The headings under "## Unreleased" in
// CHANGELOG.md and the titles of the commits since the last tag are both read,
// and the larger of the two counts. Without anything under "## Unreleased"
// there is nothing to tell people, and so no new version.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

type size int

const (
	none size = iota
	patch
	minor
	major
)

func (s size) String() string { return [...]string{"none", "patch", "minor", "major"}[s] }

var (
	source  = regexp.MustCompile(`(?m)^const Version = "([^"]+)"$`)
	inJSON  = regexp.MustCompile(`"version": "([^"]+)"`)
	numbers = regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(-(?:alpha|beta|rc|test)(?:\.(?:0|[1-9]\d*))?)?$`)
	title   = regexp.MustCompile(`^([a-z]+)(?:\([^)]*\))?(!)?: `)
)

// unreleased gives the text under "## Unreleased", up to the next version.
func unreleased(changelog string) string {
	var b strings.Builder
	on := false
	for _, l := range strings.Split(changelog, "\n") {
		if strings.HasPrefix(l, "## ") {
			on = strings.TrimSpace(l) == "## Unreleased"
			continue
		}
		if on {
			b.WriteString(l + "\n")
		}
	}
	return strings.TrimSpace(b.String())
}

// byNotes gives the size of what the notes tell. A heading counts only with
// something under it, and an unknown one is an error, as a guess could hide a
// change that breaks something.
func byNotes(notes string) (size, error) {
	found, now := none, none
	seen := false
	for _, l := range strings.Split(notes, "\n") {
		l = strings.TrimSpace(l)
		if h, ok := strings.CutPrefix(l, "### "); ok {
			seen = true
			switch strings.ToLower(strings.TrimSpace(h)) {
			case "breaking changes":
				now = major
			case "new features":
				now = minor
			case "fixes", "improvements", "security", "performance":
				now = patch
			case "tests", "documentation", "known limitations", "installation and upgrade":
				now = none
			default:
				return none, fmt.Errorf("the heading %q in CHANGELOG.md is not one that VERSION.md knows", h)
			}
			continue
		}
		if l == "" {
			continue
		}
		if !seen {
			return none, fmt.Errorf("a line under Unreleased has no heading: %q", l)
		}
		if strings.EqualFold(strings.Trim(l, "- ."), "none") {
			continue
		}
		found = max(found, now)
	}
	return found, nil
}

// byTitles gives the size of the commits. One without a type says nothing.
func byTitles(titles []string) size {
	found := none
	for _, t := range titles {
		m := title.FindStringSubmatch(t)
		switch {
		case m == nil:
		case m[2] != "":
			found = major
		case m[1] == "feat":
			found = max(found, minor)
		case m[1] == "fix" || m[1] == "perf" || m[1] == "security":
			found = max(found, patch)
		}
	}
	return found
}

// next raises a version. Before 1.0.0 a change that breaks something raises the
// number in the middle, as 1.0.0 is a decision and not a result.
func next(v string, by size) (string, error) {
	m := numbers.FindStringSubmatch(v)
	if m == nil {
		return "", fmt.Errorf("%q is not a version", v)
	}
	if m[4] != "" {
		return "", fmt.Errorf("%s is a test version; choose the next one with -set", v)
	}
	var n [3]int
	for i := range n {
		var err error
		if n[i], err = strconv.Atoi(m[i+1]); err != nil {
			return "", err
		}
	}
	if by == major && n[0] == 0 {
		by = minor
	}
	switch by {
	case major:
		n = [3]int{n[0] + 1, 0, 0}
	case minor:
		n = [3]int{n[0], n[1] + 1, 0}
	case patch:
		n[2]++
	default:
		return v, nil
	}
	return fmt.Sprintf("%d.%d.%d", n[0], n[1], n[2]), nil
}

// replace changes the first count places, which must all say the old version.
func replace(text string, re *regexp.Regexp, count int, old, v string) (string, error) {
	places := re.FindAllStringSubmatchIndex(text, count)
	if len(places) != count {
		return "", fmt.Errorf("found the version %d times and not %d", len(places), count)
	}
	for i := len(places) - 1; i >= 0; i-- {
		a, b := places[i][2], places[i][3]
		if text[a:b] != old {
			return "", fmt.Errorf("it says %s and not %s", text[a:b], old)
		}
		text = text[:a] + v + text[b:]
	}
	return text, nil
}

const (
	services  = "internal/app/services.go"
	changelog = "CHANGELOG.md"
)

// write changes all four files, or none of them.
func write(dir, old, v string) error {
	files := []struct {
		name string
		edit func(string) (string, error)
	}{
		{services, func(s string) (string, error) { return replace(s, source, 1, old, v) }},
		{"frontend/package.json", func(s string) (string, error) { return replace(s, inJSON, 1, old, v) }},
		// The first two are of GeekTerm itself, and the rest of the libraries.
		{"frontend/package-lock.json", func(s string) (string, error) { return replace(s, inJSON, 2, old, v) }},
		{changelog, func(s string) (string, error) {
			if strings.Contains(s, "\n## "+v+"\n") {
				return "", fmt.Errorf("it has a section for %s already", v)
			}
			return strings.Replace(s, "\n## Unreleased\n", "\n## "+v+"\n", 1), nil
		}},
	}
	texts := make([]string, len(files))
	for i, f := range files {
		b, err := os.ReadFile(filepath.Join(dir, f.name))
		if err != nil {
			return err
		}
		if texts[i], err = f.edit(string(b)); err != nil {
			return fmt.Errorf("%s: %w", f.name, err)
		}
	}
	for i, f := range files {
		if err := os.WriteFile(filepath.Join(dir, f.name), []byte(texts[i]), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func git(dir string, args ...string) (string, error) {
	c := exec.Command("git", args...)
	c.Dir, c.Stderr = dir, os.Stderr
	out, err := c.Output()
	return strings.TrimSpace(string(out)), err
}

// run gives the current version and the next one; they are the same when there
// is nothing to release.
func run(dir, set string) (old, v, why string, err error) {
	b, err := os.ReadFile(filepath.Join(dir, services))
	if err != nil {
		return
	}
	m := source.FindSubmatch(b)
	if m == nil {
		return "", "", "", fmt.Errorf("%s has no version", services)
	}
	old = string(m[1])
	if b, err = os.ReadFile(filepath.Join(dir, changelog)); err != nil {
		return
	}
	notes := unreleased(string(b))
	// A version that is on its way must be out before the next is chosen.
	tag, err := git(dir, "tag", "-l", "v"+old)
	if err != nil {
		return
	}
	stop := ""
	switch {
	case notes == "":
		stop = "nothing is written under Unreleased in CHANGELOG.md"
	case tag == "":
		stop = "v" + old + " has no tag yet"
	case set == "" && strings.Contains(old, "-"):
		stop = "after a test version a person chooses, with -set"
	}
	if set != "" {
		if !numbers.MatchString(set) {
			return "", "", "", fmt.Errorf("%q is not a version", set)
		}
		if stop != "" {
			return "", "", "", fmt.Errorf("%s cannot be made: %s", set, stop)
		}
		return old, set, "chosen by a person", nil
	}
	n, err := byNotes(notes) // also when it is not used, as it finds mistakes
	if err != nil {
		return
	}
	if stop != "" {
		return old, old, stop, nil
	}
	log, err := git(dir, "log", "--format=%s", tag+"..HEAD")
	if err != nil {
		return
	}
	c := byTitles(strings.Split(log, "\n"))
	why = fmt.Sprintf("the changelog says %s, the commits say %s", n, c)
	// Commits alone make no version, when people would not notice anything.
	if n != none {
		n = max(n, c)
	}
	v, err = next(old, n)
	return
}

func main() {
	save := flag.Bool("write", false, "write the version to the files")
	set := flag.String("set", "", "use this version")
	flag.Parse()
	old, v, why, err := run(".", *set)
	if err == nil && *save && v != old {
		err = write(".", old, v)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Fprintln(os.Stderr, old, "->", v+":", why)
	if v != old {
		fmt.Println(v)
	}
}
