package transfer

import (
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
	"github.com/geekterm/geekterm/internal/sshconfig"
)

// OpenSSHConfig is the user's own configuration file.
func OpenSSHConfig() (string, error) {
	home, err := os.UserHomeDir()
	return filepath.Join(home, ".ssh", "config"), err
}

type reader struct {
	p    *Plan
	home string
	me   string
	c    *sshconfig.Config
	err  error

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
	r := &reader{p: newPlan("openssh", "OpenSSH"), home: home, ids: map[string]string{}, building: map[string]bool{}, unused: map[string]bool{}}
	if u, err := user.Current(); err == nil {
		r.me = u.Username[strings.LastIndex(u.Username, `\`)+1:]
	}
	if r.c, err = sshconfig.Read(path, home, func(what, text string) {
		if what == "match" {
			r.p.left(NoMatch, text, "")
		} else {
			r.p.left(NoOption, what, text)
		}
	}); err != nil {
		return nil, err
	}
	for _, n := range r.c.Names {
		if r.host(n, "", 0, nil); r.err != nil {
			return nil, r.err
		}
	}
	return r.p, nil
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

	one, keys, set := map[string]sshconfig.Option{}, []string{}, &s.Settings
	opts, err := r.c.Options(name, asUser)
	if err != nil {
		r.err = err
		return s.ID
	}
	for _, o := range opts {
		switch o.Key {
		case "identityfile":
			if len(keys) < 20 { // each is looked for on the disk
				keys = append(keys, o.Args[0])
			} else {
				r.p.left(NoKey, name, o.Args[0])
			}
			continue
		case "localforward", "remoteforward", "dynamicforward":
			set.Forwards = append(set.Forwards, o.Key+" "+o.Rest)
			continue
		case "proxyjump", "proxycommand":
			_, a := one["proxyjump"]
			if _, b := one["proxycommand"]; a || b {
				continue // whichever comes first
			}
		}
		if _, ok := one[o.Key]; !ok {
			one[o.Key] = o
		}
	}
	arg := func(k string) string {
		if o, ok := one[k]; ok {
			return o.Args[0]
		}
		return ""
	}
	if h := arg("hostname"); h != "" {
		s.Host = sshconfig.Fill(h, map[byte]string{'h': name, '%': "%"})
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
		cmd, jump := one["proxycommand"].Rest, arg("proxyjump")
		if m := stdio.FindStringSubmatch(cmd); m != nil {
			cmd, jump = "", m[1]+m[2]
		}
		if jump != "" && !strings.EqualFold(jump, "none") {
			r.jump(s, sshconfig.Fill(jump, tokens), port)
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
		off := strings.EqualFold(o.Args[0], "no") || strings.EqualFold(o.Args[0], "none")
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
		l.agent = filepath.FromSlash(r.c.Expand(agent, tokens))
	}
	for _, k := range keys {
		k = r.c.Expand(k, tokens)
		// A public key names a key that the agent has.
		if strings.EqualFold(k, "none") || strings.HasSuffix(k, ".pub") {
			continue
		}
		if sshconfig.Network(k) {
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
