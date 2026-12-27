package transfer

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/geekterm/geekterm/internal/sessions"
)

// OpenSSHConfig is the user's own configuration file.
func OpenSSHConfig() (string, error) {
	home, err := os.UserHomeDir()
	return filepath.Join(home, ".ssh", "config"), err
}

type option struct {
	key  string // lower case
	args []string
	rest string // everything after the keyword
}

// block is the options that share the same conditions.
type block struct {
	when  [][]string // host patterns; every list must match. nil never does
	never bool
	opts  []option
}

type reader struct {
	p      *Plan
	home   string
	me     string
	blocks []*block
	names  []string // hosts written out in full, in order
	named  map[string]bool
	work   int // comparisons left; the time grows with hosts times blocks
	err    error
	files  int
	bytes  int

	ids      map[string]string // what has been built, by hop
	building map[string]bool
	unused   map[string]bool // options already reported
}

// readOpenSSH reads a configuration the way ssh does: the first value wins.
// Files are only read and conditions that run a program are never tried.
func readOpenSSH(path string) (*Plan, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	r := &reader{p: newPlan("openssh", "OpenSSH"), home: home, ids: map[string]string{}, named: map[string]bool{}, work: 20_000_000, building: map[string]bool{}, unused: map[string]bool{}}
	if u, err := user.Current(); err == nil {
		r.me = u.Username[strings.LastIndex(u.Username, `\`)+1:]
	}
	if err := r.load(path, &block{}, 0); err != nil {
		return nil, err
	}
	for _, n := range r.names {
		if r.host(n, "", 0, nil); r.err != nil {
			return nil, r.err
		}
	}
	return r.p, nil
}

func (r *reader) load(path string, outer *block, depth int) error {
	if depth > 16 || r.files >= 500 {
		return errors.New("the configuration includes too many files")
	}
	b, err := readFile(path)
	if err != nil {
		return err
	}
	b = bytes.TrimPrefix(b, []byte("\ufeff"))
	if r.files, r.bytes = r.files+1, r.bytes+len(b); r.bytes > 4<<20 {
		return errTooLarge
	}
	cur := &block{when: outer.when, never: outer.never}
	r.blocks = append(r.blocks, cur)
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		o, ok := parseLine(sc.Text())
		if !ok {
			continue
		}
		switch o.key {
		case "host":
			cur = &block{when: append(slices.Clone(outer.when), o.args), never: outer.never}
			r.blocks = append(r.blocks, cur)
			for _, n := range o.args {
				if !strings.ContainsAny(n, "*?!") && !r.named[n] && r.matches(cur, n) {
					r.names, r.named[n] = append(r.names, n), true
				}
			}
		case "match":
			cur = &block{when: outer.when, never: outer.never}
			if len(o.args) != 1 || !strings.EqualFold(o.args[0], "all") {
				cur.never = true
				r.p.left(NoMatch, o.rest, "")
			}
			r.blocks = append(r.blocks, cur)
		case "include":
			for _, pat := range o.args {
				found, ok := r.include(pat)
				if !ok {
					r.p.left(NoOption, "include", pat)
				}
				for _, f := range found {
					if err := r.load(f, cur, depth+1); err != nil {
						return err
					}
				}
			}
			if r.work <= 0 {
				return errTooLarge
			}
			// What follows still belongs to the same conditions.
			cur = &block{when: cur.when, never: cur.never}
			r.blocks = append(r.blocks, cur)
		default:
			cur.opts = append(cur.opts, o)
		}
	}
	if r.work < 0 {
		return errTooLarge
	}
	return sc.Err()
}

var errTooLarge = errors.New("the file is too large")

// network reports a Windows path to another computer. Looking there would
// send the user's Windows login.
func network(path string) bool {
	return strings.HasPrefix(path, `\\`) || strings.HasPrefix(path, "//")
}

// include lists the files a pattern stands for, like the shell does: a hidden
// file only when the pattern says so. Many wildcards could search the disk.
func (r *reader) include(pat string) ([]string, bool) {
	pat = r.expand(pat, nil)
	if network(pat) {
		return nil, false
	}
	if !filepath.IsAbs(pat) {
		pat = filepath.Join(r.home, ".ssh", pat)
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

func parseLine(s string) (option, bool) {
	s = strings.TrimSpace(s)
	if s == "" || s[0] == '#' {
		return option{}, false
	}
	i := strings.IndexAny(s, " \t=")
	if i < 1 {
		return option{}, false
	}
	key, rest := strings.ToLower(s[:i]), strings.TrimLeft(s[i:], " \t")
	rest = strings.TrimSpace(strings.TrimPrefix(rest, "="))
	o := option{key: key, rest: rest, args: words(rest)}
	return o, len(o.args) > 0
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

func (r *reader) matches(b *block, host string) bool {
	for _, l := range b.when {
		r.work -= len(l)
	}
	if r.work--; b.never || r.work < 0 {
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

// expand fills in variables, the home folder and tokens. Only for paths: in a
// host name, a variable would send its value to a name server.
func (r *reader) expand(s string, tokens map[byte]string) string {
	s = variable.ReplaceAllStringFunc(s, func(v string) string { return os.Getenv(v[2 : len(v)-1]) })
	if s == "~" || strings.HasPrefix(s, "~/") {
		s = r.home + s[1:]
	}
	return fill(s, tokens)
}

func fill(s string, tokens map[byte]string) string {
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

// Options that change nothing here, or that this program decides itself.
var ignored = map[string]bool{}

func init() {
	for _, k := range strings.Fields(`addkeystoagent addressfamily batchmode bindaddress bindinterface canonicaldomains canonicalizefallbacklocal
		canonicalizemaxdots checkhostip compression connectionattempts controlmaster controlpath controlpersist enableescapecommandline
		escapechar exitonforwardfailure fingerprinthash globalknownhostsfile hashknownhosts hostkeyalias identitiesonly ignoreunknown ipqos
		kbdinteractiveauthentication challengeresponseauthentication loglevel logverbose nohostauthenticationforlocalhost numberofpasswordprompts
		obscurekeystroketiming passwordauthentication preferredauthentications protocol pubkeyauthentication rekeylimit requesttty serveralivecountmax
		stricthostkeychecking tag tcpkeepalive updatehostkeys usekeychain userknownhostsfile verifyhostkeydns versionaddendum visualhostkey warnweakcrypto`) {
		ignored[k] = true
	}
}

var legacy = regexp.MustCompile(`(?i)sha1|ssh-rsa|ssh-dss|-cbc|md5|3des|arcfour`)

// An old way to write ProxyJump.
var stdio = regexp.MustCompile(`^(?:\S*/)?ssh(?:\s+-q)?\s+(?:-W\s+\[?%h\]?:%p(?:\s+-q)?\s+([^\s-]\S*)|([^\s-]\S*)\s+-W\s+\[?%h\]?:%p)$`)

func seconds(s string) (int, error) {
	unit := 1
	switch {
	case strings.HasSuffix(s, "s"):
		s = s[:len(s)-1]
	case strings.HasSuffix(s, "m"):
		s, unit = s[:len(s)-1], 60
	case strings.HasSuffix(s, "h"):
		s, unit = s[:len(s)-1], 3600
	}
	n, err := strconv.Atoi(s)
	return n * unit, err
}

// host builds the session for one name and returns its ID. via, when given,
// replaces the way there from the configuration.
func (r *reader) host(name, asUser string, asPort int, via *string) string {
	key := fmt.Sprintf("%s\x00%s\x00%d", name, asUser, asPort)
	if via != nil {
		key += "\x00" + *via
	}
	if id := r.ids[key]; id != "" {
		return id
	}
	s := &sessions.Session{ID: fmt.Sprint("s", len(r.ids)), Name: name, Protocol: sessions.ProtocolSSH, Host: name}
	r.ids[key] = s.ID
	r.building[s.ID] = true
	defer delete(r.building, s.ID)

	one, keys, set := map[string]option{}, []string{}, &s.Settings
	for _, b := range r.blocks {
		if !r.matches(b, name) {
			continue
		}
		if r.work -= len(b.opts); r.work < 0 {
			r.err = errTooLarge
			return s.ID
		}
		for _, o := range b.opts {
			switch o.key {
			case "identityfile":
				if len(keys) < 20 { // each is looked for on the disk
					keys = append(keys, o.args[0])
				} else {
					r.p.left(NoKey, name, o.args[0])
				}
				continue
			case "localforward", "remoteforward", "dynamicforward":
				set.Forwards = append(set.Forwards, o.key+" "+o.rest)
				continue
			case "proxyjump", "proxycommand":
				_, a := one["proxyjump"]
				if _, b := one["proxycommand"]; a || b {
					continue // whichever comes first
				}
			}
			if _, ok := one[o.key]; !ok {
				one[o.key] = o
			}
		}
	}
	if r.work < 0 {
		r.err = errTooLarge
		return s.ID
	}
	arg := func(k string) string {
		if o, ok := one[k]; ok {
			return o.args[0]
		}
		return ""
	}
	if h := arg("hostname"); h != "" {
		s.Host = fill(h, map[byte]string{'h': name, '%': "%"})
	}
	port, login1 := asPort, asUser
	if port == 0 {
		if port, _ = strconv.Atoi(arg("port")); port == 0 {
			port = 22
		}
	}
	if port != 22 {
		set.Port = &port
	}
	if login1 == "" {
		if login1 = arg("user"); login1 == "" {
			login1 = r.me
		}
	}
	if login1 != "" {
		set.Username = &login1
	}
	if n, err := seconds(arg("serveraliveinterval")); err == nil && n > 0 {
		n = min(n, 3600)
		set.KeepaliveSec = &n
	}
	if n, err := seconds(arg("connecttimeout")); err == nil && n > 0 {
		n = min(n, 600)
		set.ConnectTimeoutSec = &n
	}
	if a := arg("forwardagent"); a != "" && !strings.EqualFold(a, "no") {
		on := true
		set.AgentForwarding = &on
	}
	for _, k := range []string{"kexalgorithms", "hostkeyalgorithms", "pubkeyacceptedalgorithms", "pubkeyacceptedkeytypes", "ciphers", "macs"} {
		if v := arg(k); v != "" && v[0] != '-' && legacy.MatchString(v) {
			set.LegacyAlgorithms = true
		}
		delete(one, k)
	}

	tokens := map[byte]string{'%': "%", 'd': r.home, 'h': s.Host, 'n': name, 'p': strconv.Itoa(port), 'r': login1, 'u': r.me}
	r.p.logins[s.ID] = r.login(name, keys, arg("identityagent"), tokens)

	if via != nil {
		set.JumpHostID = via
	} else {
		cmd, jump := one["proxycommand"].rest, arg("proxyjump")
		if m := stdio.FindStringSubmatch(cmd); m != nil {
			cmd, jump = "", m[1]+m[2]
		}
		if jump != "" && !strings.EqualFold(jump, "none") {
			r.jump(s, fill(jump, tokens), port)
		}
		if cmd != "" && !strings.EqualFold(cmd, "none") {
			set.ProxyCommand = cmd // only to be listed; see finish
		}
	}
	for _, k := range strings.Fields("hostname port user serveraliveinterval connecttimeout forwardagent identityagent proxyjump proxycommand") {
		delete(one, k)
	}
	for _, k := range slices.Sorted(maps.Keys(one)) {
		o := one[k]
		off := strings.EqualFold(o.args[0], "no") || strings.EqualFold(o.args[0], "none")
		if !ignored[k] && !off && !r.unused[k] {
			r.unused[k] = true
			r.p.left(NoOption, k, "")
		}
	}
	r.p.Sessions = append(r.p.Sessions, s)
	return s.ID
}

// jump sends s through a comma-separated list of hosts, nearest first.
func (r *reader) jump(s *sessions.Session, list string, port int) {
	var via *string
	for _, h := range strings.Split(list, ",") {
		h = strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(h), "ssh://"), "/")
		as, p := "", 0
		if i := strings.LastIndex(h, "@"); i >= 0 {
			as, h = h[:i], h[i+1:]
		}
		if i := strings.LastIndex(h, ":"); i >= 0 && (strings.HasSuffix(h[:i], "]") || strings.Count(h, ":") == 1) {
			p, _ = strconv.Atoi(h[i+1:])
			h = h[:i]
		}
		h = strings.Trim(h, "[]")
		if h == "" {
			continue
		}
		// "Host *" with a ProxyJump also covers the jump host itself.
		if h == s.Name || (h == s.Host && (p == 0 || p == port)) {
			r.p.left(NoJump, s.Name, h)
			return
		}
		id := r.host(h, as, p, via)
		if r.err != nil {
			return
		}
		if r.building[id] {
			r.p.left(NoJump, s.Name, h)
			return
		}
		via = &id
	}
	s.Settings.JumpHostID = via
}

// login picks the key and agent. ssh tries every key; a profile has one.
func (r *reader) login(name string, keys []string, agent string, tokens map[byte]string) (l login) {
	switch {
	case strings.EqualFold(agent, "none"):
		l.agent = "none"
	case agent == "SSH_AUTH_SOCK" || agent == "$SSH_AUTH_SOCK":
	case strings.HasPrefix(agent, "$") && !strings.HasPrefix(agent, "${"):
		l.agent = os.Getenv(agent[1:])
	case agent != "":
		l.agent = filepath.FromSlash(r.expand(agent, tokens))
	}
	for _, k := range keys {
		k = r.expand(k, tokens)
		// A public key names a key that the agent has.
		if strings.EqualFold(k, "none") || strings.HasSuffix(k, ".pub") {
			continue
		}
		if network(k) {
			r.p.left(NoKey, name, k)
			continue
		}
		if !filepath.IsAbs(k) {
			k = filepath.Join(r.home, ".ssh", k)
		}
		if st, err := os.Stat(k); err != nil || !st.Mode().IsRegular() || l.key != "" {
			r.p.left(NoKey, name, k)
			continue
		}
		l.key = filepath.Clean(k)
	}
	return l
}
