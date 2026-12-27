package terminal

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/sessions"
)

func TestLogName(t *testing.T) {
	v := map[string]string{"name": "../a/b", "host": "fe80::1", "date": "2026-12-27", "time": "10:11:12"}
	for in, want := range map[string]string{
		"{name}_{date}_{time}": "_a_b_2026-12-27_101112.log",
		"{date}/{host}.txt":    "2026-12-27/fe80__1.txt",
		"../../x":              "x.log",
		"/etc/..//.hidden":     "etc/hidden.log",
		`C:\con\nul.log`:       "C_/_con/_nul.log",
		"{nope}":               "{nope}.log",
		" . ":                  "session.log",
	} {
		if got := filepath.ToSlash(logName(in, v)); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	if n := logName(strings.Repeat("æ", 400), v); len([]rune(n)) > 160 {
		t.Error("too long")
	}
}

func TestLogTextsAndRotation(t *testing.T) {
	dir := t.TempDir()
	at := time.Date(2026, 12, 31, 23, 59, 58, 0, time.UTC)
	l := newLogger(dir, &sessions.Session{Name: "sw1", Host: "h"}, sessions.Effective{
		LogName: "{name}/{date}", LogDaily: true, LogAppend: true, LogLine: "{time} ", LogHeader: "open {host}", LogFooter: "end"})
	l.now = func() time.Time { return at }
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(l.write([]byte("before the start"))) // nothing is open
	if _, err := l.start(); err != nil {
		t.Fatal(err)
	}
	must(l.write([]byte("one\r\ntw")))
	must(l.write([]byte("o\r\n")))
	l.pause(true)
	must(l.write([]byte("secret\r\n")))
	l.pause(false)
	at = at.Add(3 * time.Second)
	must(l.write([]byte("new\r\nhalf")))
	l.stop()
	read := func(day string) string { b, _ := os.ReadFile(filepath.Join(dir, "sw1", day+".log")); return string(b) }
	if s := read("2026-12-31"); s != "open h\r\n23:59:58 one\r\n23:59:58 two\r\nend\r\n" {
		t.Errorf("%q", s)
	}
	if s := read("2027-01-01"); s != "open h\r\n00:00:01 new\r\n00:00:01 half\r\nend\r\n" {
		t.Errorf("%q", s)
	}
	_, err := l.start() // continues in the file
	must(err)
	l.stop()
	if s := read("2027-01-01"); strings.Count(s, "open h") != 2 {
		t.Errorf("%q", s)
	}
}
