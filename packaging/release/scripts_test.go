//go:build !windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// place is a project with a remote of its own and a gh that writes down what it
// is asked, so that nothing here can reach GitHub.
type place struct {
	t            *testing.T
	dir, scripts string
	env          []string
}

const fakeGH = `#!/bin/sh
echo "$*" >> "$GH_LOG"
case "$1 $2" in
"release view") printf '%s\n' "$GH_RELEASE"; case $GH_RELEASE in published|"a draft"|"without files") exit 0 ;; esac; exit 1 ;;
"run list") echo "${GH_RUNNING:-0}" ;;
"issue list") case $* in *"--author github-actions[bot] "*) ;; *) echo "wrong author" >&2; exit 1 ;; esac; printf '%s\n' "$GH_ISSUES" ;;
"issue view") printf '%s\n' "$GH_ISSUE" ;;
esac
`

func newPlace(t *testing.T) *place {
	t.Helper()
	scripts, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []string{"git", "sh", "jq"} {
		if _, err := exec.LookPath(x); err != nil {
			t.Skip(err)
		}
	}
	root := t.TempDir()
	p := &place{t: t, dir: filepath.Join(root, "work"), scripts: scripts}
	bin := filepath.Join(root, "bin")
	for _, d := range []string{bin, filepath.Join(p.dir, "internal/app"), filepath.Join(p.dir, ".github/workflows")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(fakeGH), 0o755); err != nil {
		t.Fatal(err)
	}
	p.env = []string{"PATH=" + bin + ":" + os.Getenv("PATH"), "HOME=" + root, "GH_LOG=" + filepath.Join(root, "log"),
		"GIT_CONFIG_NOSYSTEM=1", "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t.invalid", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t.invalid",
		"GITHUB_RUN_ID=100", "GITHUB_SERVER_URL=https://g.invalid", "GITHUB_REPOSITORY=o/r", "GITHUB_SHA=abc"}
	p.git("init", "-q", "-b", "main")
	p.git("init", "-q", "--bare", "../origin")
	p.git("remote", "add", "origin", "../origin")
	p.version("1.0.0")
	return p
}

func (p *place) run(env []string, name string, args ...string) (string, error) {
	c := exec.Command(name, args...)
	c.Dir, c.Env = p.dir, append(append([]string{}, p.env...), env...)
	b, err := c.CombinedOutput()
	return string(b), err
}

func (p *place) git(args ...string) {
	p.t.Helper()
	if out, err := p.run(nil, "git", args...); err != nil {
		p.t.Fatal(args, out)
	}
}

// commit writes a file and pushes it to main.
func (p *place) commit(name, text string) {
	p.t.Helper()
	if err := os.WriteFile(filepath.Join(p.dir, name), []byte(text), 0o644); err != nil {
		p.t.Fatal(err)
	}
	p.git("add", "-A")
	p.git("commit", "-q", "-m", name)
	p.git("push", "-q", "origin", "main")
}

func (p *place) version(v string) {
	p.t.Helper()
	p.commit("internal/app/services.go", "package app\n\nconst Version = \""+v+"\"\n")
	p.commit("CHANGELOG.md", "## "+v+"\n\n- Something.\n")
}

func (p *place) tag(env ...string) (string, error) {
	return p.run(env, "sh", filepath.Join(p.scripts, "tag.sh"))
}

// asked gives what gh was asked to do, apart from looking, and forgets it.
func (p *place) asked() string {
	log := filepath.Join(filepath.Dir(p.dir), "log")
	b, _ := os.ReadFile(log)
	os.Remove(log)
	var out []string
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if l != "" && !strings.HasPrefix(l, "release view") && !strings.HasPrefix(l, "run list") && !strings.HasPrefix(l, "issue list") && !strings.HasPrefix(l, "issue view") {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

func TestTag(t *testing.T) {
	const none = "GH_RELEASE=release not found"
	const started = "workflow run release.yml --ref v1.0.0-release.100 -f release_tag=v1.0.0 -f source_run_id=100"
	p := newPlace(t)
	want := func(what, out string, err error, good bool, says, asks string) {
		t.Helper()
		if (err == nil) != good || !strings.Contains(out, says) {
			t.Errorf("%s: %v %s", what, err, out)
		}
		if got := p.asked(); got != asks {
			t.Errorf("%s asked for %q", what, got)
		}
	}
	out, err := p.tag("DRY_RUN=1", none)
	want("a pull request with a new version", out, err, true, "Merging this publishes v1.0.0", "")
	out, err = p.tag(none)
	want("a new version", out, err, true, "", started)
	out, err = p.tag(none)
	want("the same once more, as nothing came out", out, err, true, "", started)

	out, err = p.tag(none, "GH_RUNNING=1")
	want("the release is running", out, err, true, "is being published", "")
	out, err = p.tag("DRY_RUN=1", none)
	want("a pull request after a failed release", out, err, true, "its release is none", "")

	for _, x := range []string{"a draft", "without files"} {
		out, err = p.tag("GH_RELEASE=" + x)
		want(x, out, err, false, "is "+x, "")
	}
	out, err = p.tag("GH_RELEASE=HTTP 502")
	want("GitHub does not answer", out, err, false, "is unknown", "")
	out, err = p.tag("GH_RELEASE=published")
	want("published", out, err, true, "the program is the same", "")

	p.commit("README.md", "x")
	out, err = p.tag("GH_RELEASE=published")
	want("only text", out, err, true, "the program is the same", "")
	out, err = p.tag(none)
	want("main has moved on", out, err, false, "main has moved on", "")
	p.commit("internal/app/x_test.go", "package app\n")
	out, err = p.tag("GH_RELEASE=published")
	want("only a test", out, err, true, "the program is the same", "")
	p.commit("internal/app/x.go", "package app\n")
	out, err = p.tag("GH_RELEASE=published")
	want("a change without a version", out, err, true, "come out when the version is raised", "")
	out, err = p.tag("DRY_RUN=1", "GH_RELEASE=published")
	want("a pull request without a version", out, err, true, "come out when the version is raised", "")

	p.version("0.9.0")
	out, err = p.tag(none)
	want("an older version", out, err, false, "not newer", "")
	p.version("1.1.0")
	p.commit("CHANGELOG.md", "## 1.0.0\n")
	out, err = p.tag(none)
	want("no notes", out, err, false, "says nothing about 1.1.0", "")
	p.commit("CHANGELOG.md", "## 1.1.0\n\n- Something.\n")
	p.commit(".github/workflows/x.yml", "x")
	p.git("checkout", "-q", "HEAD~1")
	out, err = p.tag(none)
	want("main has newer workflows", out, err, true, "was not tagged here", "")
	if out, _ := p.run(nil, "git", "ls-remote", "--tags", "origin"); strings.Contains(out, "v1.1.0") {
		t.Error(out)
	}
}

func TestReport(t *testing.T) {
	const about = "https://g.invalid/o/r/actions/runs/100 at abc"
	const mine = `GH_ISSUES=[{"number":3,"title":"Other"},{"number":7,"title":"It fails"}]`
	issue := func(run, by string) string {
		return `GH_ISSUE={"body":"x/actions/runs/50 at a","comments":[{"author":{"login":"` + by + `"},"body":"x/actions/runs/` + run + ` at b"}]}`
	}
	p := newPlace(t)
	for _, x := range []struct {
		name    string
		env     []string
		results []string
		asks    string
	}{
		{"the first time", []string{"GH_ISSUES=[]"}, []string{"failure", "skipped"}, "issue create -R o/r --title It fails --body " + about},
		{"only the tag failed", []string{"GH_ISSUES=[]"}, []string{"success", "failure"}, "issue create -R o/r --title It fails --body " + about},
		{"again", []string{mine}, []string{"failure"}, "issue comment 7 -R o/r --body Again: " + about},
		{"good again", []string{mine, issue("60", "github-actions")}, []string{"success", "success"}, "issue close 7 -R o/r --comment Good again: " + about},
		{"an older good one", []string{mine, issue("200", "github-actions")}, []string{"success"}, ""},
		{"somebody else's number", []string{mine, issue("200", "someone")}, []string{"success"}, "issue close 7 -R o/r --comment Good again: " + about},
		{"good, and nothing was wrong", []string{"GH_ISSUES=[]"}, []string{"success"}, ""},
		{"the same one, run again", []string{mine, issue("100", "github-actions")}, []string{"success"}, "issue close 7 -R o/r --comment Good again: " + about},
		{"too slow", []string{mine}, []string{"success", "cancelled"}, "issue comment 7 -R o/r --body Again: " + about},
		{"not meant to run", []string{mine}, []string{"skipped"}, ""},
	} {
		out, err := p.run(x.env, "sh", append([]string{filepath.Join(p.scripts, "report.sh"), "It fails"}, x.results...)...)
		if got := p.asked(); err != nil || got != x.asks {
			t.Errorf("%s: %v %s asked for %q", x.name, err, out, got)
		}
	}
}
