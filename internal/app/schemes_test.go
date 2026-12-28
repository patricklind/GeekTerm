package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/testssh"
)

func example() Scheme {
	x := Scheme{ID: "own-12345678", Name: "Mine", Dark: true, Background: "#101010", Foreground: "#eeeeee", Cursor: "#ffffff", Selection: "#333333"}
	for i := range 16 {
		x.Colours = append(x.Colours, fmt.Sprintf("#%02x8080", i))
	}
	return x
}

func TestSchemes(t *testing.T) {
	ctx, s := context.Background(), NewSystemService(core(t))
	x := example()
	if err := s.SaveScheme(ctx, x); err != nil {
		t.Fatal(err)
	}
	x.Name = " Other "
	if err := s.SaveScheme(ctx, x); err != nil {
		t.Fatal(err)
	}
	if l, err := s.Schemes(ctx); err != nil || len(l) != 1 || l[0].Name != "Other" {
		t.Error(l, err)
	}
	for what, do := range map[string]func(*Scheme){
		"id":      func(x *Scheme) { x.ID = "server-room" },
		"name":    func(x *Scheme) { x.Name = " " },
		"colour":  func(x *Scheme) { x.Background = "red;background:url(x)" },
		"few":     func(x *Scheme) { x.Colours = x.Colours[:8] },
		"in list": func(x *Scheme) { x.Colours[3] = "#12345" },
	} {
		y := example()
		if do(&y); s.SaveScheme(ctx, y) == nil {
			t.Error("accepted a wrong", what)
		}
	}
	p := defaults()
	p.DarkScheme = x.ID // can be chosen
	if err := p.validate(); err != nil {
		t.Error(err)
	}
	if err := s.DeleteScheme(ctx, x.ID); err != nil {
		t.Error(err)
	}
	if l, _ := s.Schemes(ctx); len(l) != 0 {
		t.Error(l)
	}
}

func TestImportSchemes(t *testing.T) {
	ctx, s, dir := context.Background(), NewSystemService(core(t)), t.TempDir()
	comp := func(r, g, b float64) string {
		return fmt.Sprintf("<dict><key>Color Space</key><string>sRGB</string><key>Blue Component</key><real>%g</real><key>Green Component</key><real>%g</real><key>Red Component</key><real>%g</real></dict>", b, g, r)
	}
	plist := `<?xml version="1.0"?><!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd"><plist version="1.0"><dict>`
	conf, xres := "background #fff\nforeground #202020\n# cursor #000000\n", "! comment\n*.background: #001122\nURxvt*foreground:  #ddeeff\n"
	ghost := "background = 101010\nforeground = #e0e0e0\ncursor-color = ff0000\n"
	for i := range 16 {
		plist += fmt.Sprintf("<key>Ansi %d Color</key>%s", i, comp(1, float64(i)/15, 0))
		conf += fmt.Sprintf("color%d #%02xaa00\n", i, i)
		xres += fmt.Sprintf("*.color%d:\t#%02xbb00\n", i, i)
		ghost += fmt.Sprintf("palette = %d=#%02xcc00\n", i, i)
	}
	plist += "<key>Background Color</key>" + comp(0, 0, 0.2) + "<key>Foreground Color</key>" + comp(1, 1, 1) + "</dict></plist>"
	x := example()
	files := map[string]string{"Night.itermcolors": plist, "paper.conf": conf, "old.Xresources": xres, "ghost": ghost,
		"wt.json":       `{"profiles":{},"schemes":[` + string(x.json()) + `,` + strings.Replace(string(x.json()), "Mine", "Two\\u0007 <b>", 1) + `]}`,
		"one more.json": strings.Replace(string(x.json()), `"name"`, `"title"`, 1)}
	want := map[string]string{"Night": "#000033 #ffffff #ff0000", "paper": "#ffffff #202020 #00aa00", "old": "#001122 #ddeeff #00bb00", "ghost": "#101010 #e0e0e0 #00cc00",
		"Mine": "#101010 #eeeeee #008080", "Two <b>": "#101010 #eeeeee #008080", "one more": "#101010 #eeeeee #008080"}
	var paths []string
	for n, b := range files {
		p := filepath.Join(dir, n)
		os.WriteFile(p, []byte(b), 0o600)
		paths = append(paths, p)
	}
	if names, err := s.importSchemes(ctx, paths); err != nil || len(names) != 7 {
		t.Fatal(names, err)
	}
	l, _ := s.Schemes(ctx)
	for _, x := range l {
		if got := x.Background + " " + x.Foreground + " " + x.Colours[0]; got != want[x.Name] {
			t.Errorf("%q: %s", x.Name, got)
		}
		if x.Dark != (x.Name != "paper") {
			t.Error(x.Name, "dark:", x.Dark)
		}
		delete(want, x.Name)
	}
	if len(want) != 0 {
		t.Error("missing", want)
	}
	for n, b := range map[string]string{"empty": "", "text": "hello", "json": `{"a":1}`, "list": `[1,2]`, "xml": "<plist><dict>", "html": "<html></html>", "half": "background #000\nforeground #fff\ncolor1 #123456", "large": strings.Repeat("x", maxSchemeFile+1)} {
		p := filepath.Join(dir, "bad "+n)
		os.WriteFile(p, []byte(b), 0o600)
		if _, err := s.importSchemes(ctx, []string{p}); err == nil {
			t.Error("accepted", n)
		}
	}
	if k, _ := s.Schemes(ctx); len(k) != 7 {
		t.Error("a file that failed left something", len(k))
	}
}

func FuzzReadSchemes(f *testing.F) {
	x := example()
	f.Add(x.json())
	f.Add([]byte("background #000\ncolor0 #111111"))
	f.Add([]byte("<plist><dict><key>Ansi 0 Color</key><dict><key>Red Component</key><real>1</real></dict></dict></plist>"))
	f.Fuzz(func(t *testing.T, b []byte) {
		l, err := readSchemes(b, "name")
		if err != nil {
			return
		}
		for _, x := range l {
			x.ID = "own-12345678"
			if err := x.check(); err != nil && strings.TrimSpace(x.Name) != "" {
				t.Errorf("%+v: %v", x, err)
			}
		}
	})
}

// One scheme that is not whole, and the comments that Windows Terminal allows.
func TestReadLooseSchemes(t *testing.T) {
	whole := `"background":"#000000","foreground":"#ffffff","black":"#000000","red":"#100000","green":"#200000","yellow":"#300000","blue":"#400000","purple":"#500000","cyan":"#600000","white":"#700000"`
	in := "{ // my settings, \"all\" of them\n/* and\nmore */ \"schemes\": [ {\"name\":\"half\",\"red\":\"#ff0000\"}, {\"name\":\"http://x /* y */, ]\", " + whole + ", }, ], }"
	l, err := readSchemes([]byte(in), "file")
	if err != nil || len(l) != 1 || l[0].Name != "http://x /* y */, ]" {
		t.Errorf("%v %+v", err, l)
	}
	if _, err := readSchemes([]byte(`{"schemes":[{"name":"half","red":"#ff0000"}]}`), "file"); err == nil {
		t.Error("nothing was found, and nothing said")
	}
	start := time.Now()
	l, err = readSchemes([]byte(`{"name":"`+strings.Repeat("\u00e6", 450_000)+`",`+whole+`}`), "file")
	if err != nil || len(l[0].Name) != 64 || time.Since(start) > 5*time.Second*testssh.Slow {
		t.Error(err, len(l), time.Since(start))
	}
}
