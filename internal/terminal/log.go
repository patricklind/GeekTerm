package terminal

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/geekterm/geekterm/internal/sessions"
)

// logger writes what a terminal shows to a file.
type logger struct {
	dir       string
	set       sessions.Effective
	name      string
	host      string
	now       func() time.Time
	mu        sync.Mutex
	f         *os.File
	day       string
	lineStart bool
	paused    bool
	finished  bool
}

func newLogger(dir string, s *sessions.Session, eff sessions.Effective) *logger {
	return &logger{dir: dir, set: eff, name: s.Name, host: s.Host, now: time.Now}
}

func (l *logger) state() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	switch {
	case l.f == nil:
		return "off"
	case l.paused:
		return "paused"
	}
	return "on"
}

// start opens the file, or a new one if it is open already.
func (l *logger) start() (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.open()
}

func (l *logger) open() (string, error) {
	if l.finished {
		return "", errors.New("the terminal has ended")
	}
	if l.dir == "" {
		return "", errors.New("no log folder")
	}
	at := l.now()
	f, err := createLog(filepath.Join(l.dir, logName(l.set.LogName, l.values(at))), l.set.LogAppend)
	if err != nil {
		return "", err
	}
	l.end()
	l.f, l.day, l.lineStart, l.paused = f, at.Format(time.DateOnly), true, false
	return f.Name(), l.extra(l.set.LogHeader, at)
}

func (l *logger) stop() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.end()
}

// finish is stop for good: a late request cannot open the log again.
func (l *logger) finish() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.finished = true
	l.end()
}

func (l *logger) end() {
	if l.f != nil {
		if l.set.LogFooter != "" && !l.lineStart {
			_, _ = l.f.WriteString("\r\n")
		}
		_ = l.extra(l.set.LogFooter, l.now())
		l.f.Close()
		l.f = nil
	}
}

func (l *logger) pause(on bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.paused = on
}

// extra writes one of the user's own lines.
func (l *logger) extra(text string, at time.Time) error {
	if text == "" {
		return nil
	}
	_, err := l.f.WriteString(sessions.Fill(text, l.values(at)) + "\r\n")
	return err
}

func (l *logger) values(at time.Time) map[string]string {
	return map[string]string{
		"name": l.name, "host": l.host, "date": at.Format(time.DateOnly), "time": at.Format(time.TimeOnly), "ms": at.Format(".000")[1:],
		"year": at.Format("2006"), "month": at.Format("01"), "day": at.Format("02"), "hour": at.Format("15"), "minute": at.Format("04"), "second": at.Format("05"),
	}
}

// write adds output. After an error the log is closed.
func (l *logger) write(b []byte) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil || l.paused {
		return nil
	}
	err := l.add(b)
	if err != nil && l.f != nil {
		l.f.Close()
		l.f = nil
	}
	return err
}

func (l *logger) add(b []byte) error {
	at := l.now()
	if l.set.LogDaily && at.Format(time.DateOnly) != l.day {
		if _, err := l.open(); err != nil {
			return err
		}
	}
	if l.set.LogLine != "" {
		prefix, out := sessions.Fill(l.set.LogLine, l.values(at)), make([]byte, 0, len(b)+256)
		for _, c := range b {
			if l.lineStart {
				out = append(out, prefix...)
			}
			out = append(out, c)
			l.lineStart = c == '\n'
		}
		b = out
	} else if len(b) > 0 {
		l.lineStart = b[len(b)-1] == '\n'
	}
	_, err := l.f.Write(b)
	return err
}

// Names that Windows keeps for devices, also with an extension.
var reserved = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com\d|lpt\d)(\.|$)`)

// logName makes a path below the log folder. A slash in the pattern makes a
// folder; one in a value, which may come from anywhere, does not.
func logName(pattern string, values map[string]string) string {
	safe := map[string]string{}
	for k, v := range values {
		if k == "time" {
			v = strings.ReplaceAll(v, ":", "")
		}
		safe[k] = strings.Map(func(r rune) rune {
			if unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("-_.", r) {
				return r
			}
			return '_'
		}, v)
		if r := []rune(safe[k]); len(r) > 80 {
			safe[k] = string(r[:80])
		}
	}
	var parts []string
	for _, p := range strings.FieldsFunc(pattern, func(r rune) bool { return r == '/' || r == '\\' }) {
		p = strings.Map(func(r rune) rune {
			if unicode.IsControl(r) || strings.ContainsRune(`<>:"|?*/\`, r) {
				return '_'
			}
			return r
		}, sessions.Fill(p, safe))
		if r := []rune(p); len(r) > 150 {
			p = string(r[:150])
		}
		if p = strings.Trim(p, ". "); p == "" {
			continue
		}
		if reserved.MatchString(p) {
			p = "_" + p
		}
		parts = append(parts, p)
	}
	if len(parts) == 0 {
		parts = []string{"session"}
	}
	name := filepath.Join(parts...)
	if e := strings.ToLower(filepath.Ext(name)); e != ".log" && e != ".txt" {
		name += ".log"
	}
	return name
}

// createLog opens a new file. One that exists is only touched when the user
// wants to continue in it; else the new one gets a number.
func createLog(path string, more bool) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	if more {
		return os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	}
	ext := filepath.Ext(path)
	base, name := strings.TrimSuffix(path, ext), path
	for i := 2; ; i++ {
		f, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if !errors.Is(err, os.ErrExist) || i > 10000 {
			return f, err
		}
		name = fmt.Sprintf("%s_%d%s", base, i, ext)
	}
}

// FileName makes a name that is safe for a file on every system.
func FileName(s string) string {
	return strings.TrimSuffix(logName("{name}", map[string]string{"name": s}), ".log")
}
