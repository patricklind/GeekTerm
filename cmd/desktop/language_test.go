package main

import (
	"maps"
	"os"
	"regexp"
	"slices"
	"testing"

	"github.com/geekterm/geekterm/internal/app"
)

// Every text of the menus and the questions, as they stand in the code.
func menuTexts(t *testing.T) []string {
	all := map[string]bool{}
	for _, f := range []string{"main.go", "menu.go"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, re := range []string{`\bitem\(\w+, "[^"]*", "([^"]*)"`, `d\.tr\("[^"]*", "([^"]*)"\)`, `\{application\.\w+, "([^"]*)", "[^"]*"\}`} {
			for _, m := range regexp.MustCompile(re).FindAllStringSubmatch(string(b), -1) {
				all[m[1]] = true
			}
		}
	}
	if len(all) < 100 {
		t.Fatalf("only %d texts were found; is the code written in another way?", len(all))
	}
	return slices.Sorted(maps.Keys(all))
}

func TestMenusInEveryLanguage(t *testing.T) {
	want := menuTexts(t)
	files, err := langFiles.ReadDir("lang")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != len(app.Languages)-2 { // English and Danish are in the code
		t.Errorf("%d files for %d languages", len(files), len(app.Languages))
	}
	for _, l := range app.Languages {
		if l == "en" || l == "da" {
			continue
		}
		have := words(l)
		for _, k := range want {
			if have[k] == "" {
				t.Errorf("%s: %q is missing", l, k)
			}
		}
		for k := range have {
			if !slices.Contains(want, k) {
				t.Errorf("%s: %q is not used", l, k)
			}
		}
	}
}

func TestTextThatIsMissingIsInEnglish(t *testing.T) {
	d := &desktop{}
	d.lang.Store("sv")
	if got := d.tr("Findes ikke", "Not there"); got != "Not there" {
		t.Error(got)
	}
	d.lang.Store("xx")
	if got := d.tr("Luk", "Close"); got != "Close" {
		t.Error(got)
	}
}
