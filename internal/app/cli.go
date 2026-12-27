package app

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/geekterm/geekterm/internal/sessions"
)

// Usage explains the command line.
const Usage = `GeekTerm ` + Version + `

  GeekTerm                      start, or open another window
  GeekTerm NAME ...             open saved sessions by name, or Folder/Name
  GeekTerm [USER@]HOST[:PORT]   connect with SSH; also ssh://...
  GeekTerm --session NAME       only look for a saved session

  -s, --session NAME   -h, --help   -V, --version
  --forget-lock                 start without the password for the lock;
                                only when GeekTerm is not running

A session that is found wins over a host with the same name. Passwords are
never taken from the command line.`

// ErrUsage and ErrVersion are requests for a text instead of a window.
var ErrUsage, ErrVersion = errors.New("usage"), errors.New("version")

// ErrForgetLock asks for a start without the lock. A program that is running
// already must not follow it.
var ErrForgetLock = errors.New("quit GeekTerm before the password for the lock is removed")

const maxTargets = 20

// Quick is an address to connect to without a saved session.
type Quick struct {
	Host string `json:"host"`
	Port int    `json:"port"`
	User string `json:"user"`
}

// Target is one thing to open from the command line.
type Target struct {
	Name  string // to look for among the sessions, unless empty
	Quick *Quick // used when no session has the name
}

// ParseArgs reads the command line, without the program's own name.
func ParseArgs(args []string) ([]Target, error) {
	var out []Target
	session := func(n string) error {
		if n = strings.TrimSpace(n); n == "" {
			return errors.New("--session needs a name")
		}
		out = append(out, Target{Name: n})
		return nil
	}
	flags := true
	for i := 0; i < len(args); i++ {
		a := args[i]
		name, value, given := strings.Cut(a, "=")
		var err error
		switch {
		case a == "" || flags && strings.HasPrefix(a, "-psn_"): // added by macOS
		case flags && a == "--":
			flags = false
		case flags && (a == "-h" || a == "--help"):
			return nil, ErrUsage
		case flags && (a == "-V" || a == "--version"):
			return nil, ErrVersion
		case flags && a == "--forget-lock":
			if len(args) > 1 {
				return nil, errors.New("--forget-lock must be alone")
			}
			return nil, ErrForgetLock
		case flags && given && name == "--session":
			err = session(value)
		case flags && (a == "-s" || a == "--session"):
			if i++; i == len(args) {
				return nil, errors.New("--session needs a name")
			}
			err = session(args[i])
		case flags && strings.HasPrefix(a, "-"):
			return nil, fmt.Errorf("unknown option %s; see --help", a)
		default:
			var q *Quick
			q, err = parseAddress(a)
			switch {
			case err == nil && strings.Contains(a, "://"):
				out = append(out, Target{Quick: q})
			case err == nil:
				out = append(out, Target{Name: a, Quick: q})
			case !errors.Is(err, errSecret) && !strings.Contains(a, "://"):
				out, err = append(out, Target{Name: a}), nil // such as a name with a space
			}
		}
		if err != nil {
			return nil, err
		}
		if len(out) > maxTargets {
			return nil, fmt.Errorf("at most %d can be opened at once", maxTargets)
		}
	}
	return out, nil
}

var errSecret = errors.New("do not write passwords on the command line; other programs can read them there")

func parseAddress(s string) (*Quick, error) {
	if scheme, rest, ok := strings.Cut(s, "://"); ok {
		if !strings.EqualFold(scheme, "ssh") {
			return nil, fmt.Errorf("%s:// cannot be opened from the command line; make a session for it", scheme)
		}
		s = strings.TrimSuffix(rest, "/")
	}
	q := &Quick{}
	if at := strings.LastIndexByte(s, '@'); at >= 0 {
		q.User, s = s[:at], s[at+1:]
		if strings.Contains(q.User, ":") {
			return nil, errSecret
		}
	}
	host, port := s, ""
	if net.ParseIP(s) == nil && strings.Contains(s, ":") {
		var err error
		if host, port, err = net.SplitHostPort(s); err != nil {
			return nil, errors.New("the address is not valid")
		}
		if q.Port, err = strconv.Atoi(port); err != nil || q.Port < 1 || q.Port > 65535 {
			return nil, errors.New("port must be between 1 and 65535")
		}
	}
	var err error
	q.Host, err = sessions.NormalizeHost(host)
	return q, err
}

// Opening tells a window what to open.
type Opening struct {
	Sessions []sessions.Item `json:"sessions"`
	Quick    []Quick         `json:"quick"`
	Errors   []string        `json:"errors"`
}

// Open finds the targets and returns the action for a window.
func (c *Core) Open(ctx context.Context, targets []Target) string {
	o := Opening{Sessions: []sessions.Item{}, Quick: []Quick{}, Errors: []string{}}
	for _, t := range targets {
		if t.Name != "" {
			s, err := c.Sessions.Named(ctx, t.Name)
			if err == nil {
				o.Sessions = append(o.Sessions, *s)
				continue
			}
			if t.Quick == nil || !errors.Is(err, sessions.ErrNotFound) {
				o.Errors = append(o.Errors, fmt.Sprintf("%s: %v", t.Name, err))
				continue
			}
		}
		o.Quick = append(o.Quick, *t.Quick)
	}
	b, _ := json.Marshal(o)
	return "open:" + string(b)
}

// InstanceKey protects what a second start tells the running program, so that
// only programs that can read the user's data can make it open something.
func InstanceKey(dir string) (key [32]byte, err error) {
	p := filepath.Join(dir, "instance.key")
	b, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		if err = os.MkdirAll(dir, 0o700); err != nil {
			return key, err
		}
		b = make([]byte, len(key))
		rand.Read(b)
		// Written under another name first: two starts at the same time must
		// end up with one key, and never see half of it.
		tmp := filepath.Join(dir, "instance."+rand.Text())
		if err = os.WriteFile(tmp, b, 0o600); err != nil {
			return key, err
		}
		err = os.Link(tmp, p)
		os.Remove(tmp)
		if err != nil && !errors.Is(err, fs.ErrExist) { // no links on this disk
			err = os.WriteFile(p, b, 0o600)
		} else {
			b, err = os.ReadFile(p)
		}
	}
	if err == nil && len(b) != len(key) {
		err = fmt.Errorf("%s is damaged; delete it and start again", p)
	}
	copy(key[:], b)
	return key, err
}
