// Package sshconfig reads the configuration of OpenSSH the way ssh does: the
// first value wins. Files are only read, and conditions that run a program are
// never tried.
package sshconfig

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Option is one line.
type Option struct {
	Key  string // lower case
	Args []string
	Rest string // everything after the keyword
}

// block is the options that share the same conditions.
type block struct {
	in    *block   // the one that includes it, and has to apply as well
	when  []string // host patterns, or nil
	match []test   // of Match, and all of them must be true
	never bool
	opts  []Option
}

// after is what follows an Include, or stands first in the included file. It
// applies when b does.
func (b *block) after() *block {
	if b.when == nil && b.match == nil && !b.never && b.in != nil {
		b = b.in
	}
	return &block{in: b}
}

// test is one condition of a Match line.
type test struct {
	what  string // host, originalhost, user or localuser
	not   bool
	lists []string
}

// Config is a configuration with all that it includes.
type Config struct {
	Names []string // hosts written out in full, in order

	home   string
	base   string // where an Include without a full path is looked for
	me     string // the user of this computer
	left   func(what, text string)
	blocks []*block
	named  map[string]bool
	work   int // comparisons left; the time grows with hosts times blocks
	files  int
	bytes  int
}

// Read reads the file and what it includes. left, if set, is told of a
// "match" or an "include" that is not followed.
func Read(path, home string, left func(what, text string)) (*Config, error) {
	if left == nil {
		left = func(string, string) {}
	}
	c := &Config{home: home, base: filepath.Join(home, ".ssh"), left: left, named: map[string]bool{}, work: 20_000_000}
	if u, err := user.Current(); err == nil {
		c.me = u.Username[strings.LastIndex(u.Username, `\`)+1:]
	}
	return c, c.load(path, &block{}, 0)
}

// Also reads one more file, such as that of the system. What is there already
// comes first.
func (c *Config) Also(path string) error {
	was, names := c.base, c.Names
	c.base = filepath.Dir(path)
	defer func() { c.base, c.Names = was, names }()
	return c.load(path, &block{}, 0)
}

// who is what the conditions are about. It changes on the way, as ssh uses the
// values that it has found so far.
type who struct {
	typed, host, user string
	fixed             bool // the user name is given, and not from the file
}

// Options are those that apply to a host, in the order they are written. login
// is the user name when it does not come from the configuration.
func (c *Config) Options(host, login string) (out []Option, err error) {
	w := who{typed: host, host: host, user: login, fixed: login != ""}
	if !w.fixed {
		w.user = c.me
	}
	named, known := false, map[*block]bool{}
	for _, b := range c.blocks {
		if !c.matches(b, w, known) {
			continue
		}
		if c.work -= len(b.opts); c.work < 0 {
			break
		}
		for _, o := range b.opts {
			switch {
			case o.Key == "hostname" && !named:
				w.host, named = Fill(o.Args[0], map[byte]string{'h': host, '%': "%"}), true
			case o.Key == "user" && !w.fixed:
				w.user, w.fixed = o.Args[0], true
			}
		}
		out = append(out, b.opts...)
	}
	if c.work < 0 {
		return nil, ErrTooLarge
	}
	return out, nil
}

func readFile(path string) ([]byte, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, errors.New("this is not an ordinary file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, maxBytes+1))
}

const maxBytes = 4 << 20

func (c *Config) load(path string, outer *block, depth int) error {
	if depth > 16 || c.files >= 500 {
		return errors.New("the configuration includes too many files")
	}
	b, err := readFile(path)
	if err != nil {
		return err
	}
	b = bytes.TrimPrefix(b, []byte("\ufeff"))
	if c.files, c.bytes = c.files+1, c.bytes+len(b); c.bytes > maxBytes {
		return ErrTooLarge
	}
	cur := outer.after()
	c.blocks = append(c.blocks, cur)
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		o, ok := parseLine(sc.Text())
		if !ok {
			continue
		}
		switch o.Key {
		case "host":
			cur = &block{in: outer, when: o.Args}
			c.blocks = append(c.blocks, cur)
			for _, n := range o.Args {
				if !strings.ContainsAny(n, "*?!") && !c.named[n] && c.matches(cur, who{typed: n, host: n, user: c.me}, map[*block]bool{}) {
					c.Names, c.named[n] = append(c.Names, n), true
				}
			}
		case "match":
			cur = &block{in: outer}
			if tests, ok := conditions(o.Args); ok {
				cur.match = tests
			} else {
				cur.never = true
				c.left("match", o.Rest)
			}
			c.blocks = append(c.blocks, cur)
		case "include":
			for _, pat := range o.Args {
				found, ok := c.include(pat)
				if !ok {
					c.left("include", pat)
				}
				for _, f := range found {
					if err := c.load(f, cur, depth+1); err != nil {
						return err
					}
				}
			}
			if c.work <= 0 {
				return ErrTooLarge
			}
			// What follows still belongs to the same conditions.
			cur = cur.after()
			c.blocks = append(c.blocks, cur)
		default:
			cur.opts = append(cur.opts, o)
		}
	}
	if c.work < 0 {
		return ErrTooLarge
	}
	return sc.Err()
}

// ErrTooLarge is also for a file that would take too long.
var ErrTooLarge = errors.New("the file is too large")

// Network reports a Windows path to another computer. Looking there would
// send the user's Windows login.
func Network(path string) bool {
	path = strings.ReplaceAll(path, `\`, "/")
	return strings.HasPrefix(path, "//") || strings.HasPrefix(path, "/??/")
}

// LocalPipe reports the name of a Windows pipe on this computer.
func LocalPipe(path string) bool {
	path = strings.ReplaceAll(path, "/", `\`)
	return strings.HasPrefix(strings.ToLower(path), `\\.\pipe\`) && !strings.Contains(path+`\`, `\..\`)
}

// include lists the files a pattern stands for, like the shell does: a hidden
// file only when the pattern says so. Many wildcards could search the disk.
func (c *Config) include(pat string) ([]string, bool) {
	pat = c.Expand(pat, nil)
	if Network(pat) {
		return nil, false
	}
	if !filepath.IsAbs(pat) {
		pat = filepath.Join(c.base, pat)
	}
	parts := strings.Split(filepath.ToSlash(pat), "/")
	wild := 0
	for _, p := range parts {
		if strings.ContainsAny(p, "*?[") {
			wild++
		}
	}
	if wild > 2 {
		return nil, false
	}
	all, err := filepath.Glob(pat)
	if err != nil {
		return nil, false
	}
	var out []string
next:
	for _, f := range all {
		for i, p := range strings.Split(filepath.ToSlash(f), "/") {
			if strings.HasPrefix(p, ".") && i < len(parts) && !strings.HasPrefix(parts[i], ".") {
				continue next
			}
		}
		if st, err := os.Stat(f); err == nil && st.Mode().IsRegular() {
			out = append(out, f)
		}
	}
	return out, true
}

func parseLine(s string) (Option, bool) {
	s = strings.TrimSpace(s)
	if s == "" || s[0] == '#' {
		return Option{}, false
	}
	i := strings.IndexAny(s, " \t=")
	if i < 1 {
		return Option{}, false
	}
	key, rest := strings.ToLower(s[:i]), strings.TrimLeft(s[i:], " \t")
	rest = strings.TrimSpace(strings.TrimPrefix(rest, "="))
	o := Option{Key: key, Rest: rest, Args: words(rest)}
	return o, len(o.Args) > 0
}

// words splits at spaces, respects quotes and stops at a comment.
func words(s string) (out []string) {
	var w strings.Builder
	quote, in := rune(0), false
	for _, c := range s {
		switch {
		case quote != 0 && c == quote:
			quote = 0
		case quote != 0:
			w.WriteRune(c)
		case c == '"' || c == '\'':
			quote, in = c, true
		case c == ' ' || c == '\t':
			if in {
				out = append(out, w.String())
				w.Reset()
				in = false
			}
		case c == '#' && !in:
			return out
		default:
			w.WriteRune(c)
			in = true
		}
	}
	if in {
		out = append(out, w.String())
	}
	return out
}

// conditions reads those of a Match line. It reports false when there is one
// that is not known here, runs a program or asks about the network.
func conditions(args []string) (out []test, ok bool) {
	var words []string
	for _, a := range args { // host=name is the same as host name
		if k, v, two := strings.Cut(a, "="); two && len(words)%2 == 0 {
			words = append(words, k, v)
		} else if a != "=" {
			words = append(words, a)
		}
	}
	if len(words) == 1 && strings.EqualFold(words[0], "all") {
		return nil, true
	}
	if len(words) == 0 || len(words)%2 != 0 {
		return nil, false
	}
	for i := 0; i < len(words); i += 2 {
		what, not := strings.CutPrefix(strings.ToLower(words[i]), "!")
		switch what {
		case "host", "originalhost", "user", "localuser":
		default:
			return nil, false
		}
		list := strings.Split(words[i+1], ",")
		if slices.Contains(list, "") {
			return nil, false
		}
		out = append(out, test{what: what, not: not, lists: list})
	}
	return out, true
}

func (x test) holds(w who, me string) bool {
	v, lower := "", false
	switch x.what {
	case "host":
		v, lower = w.host, true
	case "originalhost":
		v, lower = w.typed, true
	case "user":
		v = w.user
	case "localuser":
		v = me
	}
	if !lower {
		return anyOf(x.lists, v) != x.not
	}
	list := make([]string, len(x.lists))
	for i, p := range x.lists {
		list[i] = strings.ToLower(p)
	}
	return anyOf(list, strings.ToLower(v)) != x.not
}

// matches decides once for each block, as ssh does: a name that is found inside
// it does not change whether the rest of it applies.
func (c *Config) matches(b *block, w who, known map[*block]bool) (yes bool) {
	if was, ok := known[b]; ok {
		return was
	}
	defer func() { known[b] = yes }()
	if b.in != nil && !c.matches(b.in, w, known) {
		return false
	}
	c.work -= 1 + len(b.when)
	for _, x := range b.match {
		c.work -= len(x.lists)
	}
	if b.never || c.work < 0 || b.when != nil && !anyOf(b.when, w.typed) {
		return false
	}
	for _, x := range b.match {
		if !x.holds(w, c.me) {
			return false
		}
	}
	return true
}

// anyOf reports whether a pattern fits, and none with a ! before it.
func anyOf(list []string, s string) bool {
	ok := false
	for _, p := range list {
		neg := strings.HasPrefix(p, "!")
		if glob(strings.TrimPrefix(p, "!"), s) {
			if neg {
				return false
			}
			ok = true
		}
	}
	return ok
}

// glob matches * and ?, in time proportional to the lengths multiplied.
func glob(p, s string) bool {
	star, mark, i, j := -1, 0, 0, 0
	for j < len(s) {
		switch {
		case i < len(p) && p[i] == '*':
			star, mark = i, j
			i++
		case i < len(p) && (p[i] == '?' || p[i] == s[j]):
			i, j = i+1, j+1
		case star >= 0:
			mark++
			i, j = star+1, mark
		default:
			return false
		}
	}
	return strings.Trim(p[i:], "*") == ""
}

var variable = regexp.MustCompile(`\$\{(\w+)\}`)

// Expand fills in variables, the home folder and tokens. Only for paths: in a
// host name, a variable would send its value to a name server.
func (c *Config) Expand(s string, tokens map[byte]string) string {
	s = variable.ReplaceAllStringFunc(s, func(v string) string { return os.Getenv(v[2 : len(v)-1]) })
	if s == "~" || strings.HasPrefix(s, "~/") {
		s = c.home + s[1:]
	}
	return Fill(s, tokens)
}

// Fill puts in what the tokens stand for.
func Fill(s string, tokens map[byte]string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+1 < len(s) {
			if v, ok := tokens[s[i+1]]; ok {
				b.WriteString(v)
				i++
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
