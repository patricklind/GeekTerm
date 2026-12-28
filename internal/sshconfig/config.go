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
	when  [][]string // host patterns; every list must match. nil never does
	never bool
	opts  []Option
}

// Config is a configuration with all that it includes.
type Config struct {
	Names []string // hosts written out in full, in order

	home   string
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
	c := &Config{home: home, left: left, named: map[string]bool{}, work: 20_000_000}
	return c, c.load(path, &block{}, 0)
}

// Options are those that apply to a host, in the order they are written.
func (c *Config) Options(host string) (out []Option, err error) {
	for _, b := range c.blocks {
		if !c.matches(b, host) {
			continue
		}
		if c.work -= len(b.opts); c.work < 0 {
			break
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
	cur := &block{when: outer.when, never: outer.never}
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
			cur = &block{when: append(slices.Clone(outer.when), o.Args), never: outer.never}
			c.blocks = append(c.blocks, cur)
			for _, n := range o.Args {
				if !strings.ContainsAny(n, "*?!") && !c.named[n] && c.matches(cur, n) {
					c.Names, c.named[n] = append(c.Names, n), true
				}
			}
		case "match":
			cur = &block{when: outer.when, never: outer.never}
			if len(o.Args) != 1 || !strings.EqualFold(o.Args[0], "all") {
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
			cur = &block{when: cur.when, never: cur.never}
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
		pat = filepath.Join(c.home, ".ssh", pat)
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

func (c *Config) matches(b *block, host string) bool {
	for _, l := range b.when {
		c.work -= len(l)
	}
	if c.work--; b.never || c.work < 0 {
		return false
	}
	for _, list := range b.when {
		ok := false
		for _, p := range list {
			neg := strings.HasPrefix(p, "!")
			if glob(strings.TrimPrefix(p, "!"), host) {
				if neg {
					return false
				}
				ok = true
			}
		}
		if !ok {
			return false
		}
	}
	return true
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
