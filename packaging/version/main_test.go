package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestNext(t *testing.T) {
	for _, c := range []struct {
		from string
		by   size
		want string
	}{
		{"0.13.0", patch, "0.13.1"}, {"0.13.1", minor, "0.14.0"}, {"0.13.1", major, "0.14.0"}, {"1.2.3", major, "2.0.0"},
		{"1.2.3", none, "1.2.3"}, {"1.2.3-rc.1", patch, ""}, {"v1.2.3", patch, ""}, {"01.2.3", patch, ""}, {"1.2", patch, ""},
	} {
		got, err := next(c.from, c.by)
		if got != c.want || (err != nil) != (c.want == "") {
			t.Errorf("%s by %s: %q, %v", c.from, c.by, got, err)
		}
	}
}

func TestSizes(t *testing.T) {
	for notes, want := range map[string]size{
		"### Fixes\n- a": patch,
		"### Fixes\n- a\n\n### New features\n- b":       minor,
		"### New features\n\n### Fixes\n- a":            patch,
		"### Breaking changes\n- None.\n### Fixes\n- a": patch,
		"### Breaking changes\n- a":                     major,
		"### Tests\n- a":                                none,
	} {
		if got, err := byNotes(notes); got != want || err != nil {
			t.Errorf("%q: %s, %v", notes, got, err)
		}
	}
	for _, bad := range []string{"- a", "### Something else\n- a"} {
		if _, err := byNotes(bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	for title, want := range map[string]size{"fix: a": patch, "perf(x): a": patch, "feat: a": minor, "docs!: a": major, "docs: a": none, "Add a": none, "Merge x": none} {
		if got := byTitles([]string{"chore: x", title}); got != want {
			t.Errorf("%q: %s", title, got)
		}
	}
}

// project makes a small copy of what is written, in a repository of its own.
func project(t *testing.T, notes string) (string, func(...string)) {
	dir := t.TempDir()
	for name, text := range map[string]string{
		services:                     "package app\n\nconst Version = \"0.13.0\"\n",
		"frontend/package.json":      "{\n  \"version\": \"0.13.0\"\n}\n",
		"frontend/package-lock.json": "{\n  \"version\": \"0.13.0\",\n  \"packages\": {\n    \"\": { \"version\": \"0.13.0\" },\n    \"x\": { \"version\": \"0.13.0\" }\n  }\n}\n",
		changelog:                    "# Changelog\n\n" + notes + "## 0.13.0\n\n### Fixes\n- old\n",
	} {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	do := func(args ...string) {
		t.Helper()
		c := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
		c.Dir = dir
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	do("init", "-q")
	do("add", ".")
	do("commit", "-qm", "start")
	return dir, do
}

func TestRun(t *testing.T) {
	const fixes = "## Unreleased\n\n### Fixes\n- a\n\n"
	want := func(dir, set, v string) {
		t.Helper()
		if _, got, why, err := run(dir, set); got != v || err != nil {
			t.Errorf("got %q (%s), %v; want %s", got, why, err, v)
		}
	}
	dir, do := project(t, fixes)
	want(dir, "", "0.13.0") // it has no tag yet
	do("tag", "v0.13.0")
	want(dir, "", "0.13.1")
	do("commit", "-qm", "feat: b", "--allow-empty")
	want(dir, "", "0.14.0")
	want(dir, "0.14.0-rc.1", "0.14.0-rc.1")
	if _, _, _, err := run(dir, "0.14; rm -rf /"); err == nil {
		t.Error("something that is no version was accepted")
	}

	if err := write(dir, "0.13.0", "0.14.0-rc.1"); err != nil {
		t.Fatal(err)
	}
	do("commit", "-qam", "rc")
	do("tag", "v0.14.0-rc.1")
	want(dir, "", "0.14.0-rc.1")
	if _, _, _, err := run(dir, "0.14.0"); err == nil {
		t.Error("a chosen version without notes was passed over in silence")
	}

	dir, do = project(t, fixes)
	if _, _, _, err := run(dir, "0.15.0"); err == nil {
		t.Error("a version was chosen before the last one had a tag")
	}
	if _, _, _, err := run(dir, "x"); err == nil {
		t.Error("something that is no version was accepted")
	}

	dir, do = project(t, "")
	do("tag", "v0.13.0")
	do("commit", "-qm", "feat: b", "--allow-empty")
	want(dir, "", "0.13.0") // nothing to tell
}

func TestWrite(t *testing.T) {
	dir, _ := project(t, "## Unreleased\n\n### Fixes\n- a\n\n")
	if err := write(dir, "0.13.0", "0.13.1"); err != nil {
		t.Fatal(err)
	}
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for name, n := range map[string]int{services: 1, "frontend/package.json": 1, "frontend/package-lock.json": 2, changelog: 1} {
		if got := strings.Count(read(name), "0.13.1"); got != n {
			t.Errorf("%s has it %d times\n%s", name, got, read(name))
		}
	}
	if !strings.Contains(read("frontend/package-lock.json"), `"x": { "version": "0.13.0" }`) {
		t.Error("the version of a library was changed")
	}

	// One file that disagrees stops all of it.
	before := read(changelog)
	if err := write(dir, "0.13.0", "0.13.2"); err == nil || read(changelog) != before {
		t.Errorf("written though the files disagree: %v", err)
	}
}

// The real files must be ones that it can write.
func TestThisProject(t *testing.T) {
	old, _, _, err := run("../..", "")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, name := range []string{services, "frontend/package.json", "frontend/package-lock.json", changelog} {
		b, err := os.ReadFile(filepath.Join("../..", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := write(dir, old, "99.0.0"); err != nil {
		t.Error(err)
	}
}
