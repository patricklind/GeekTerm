package security

import (
	"bytes"
	"cmp"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"errors"
	"net"
	"os"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

const (
	markRevoked = "revoked"

	// MaxKnownHosts is the size of a file that can be imported.
	MaxKnownHosts = 8 << 20
	maxNewHosts   = 50_000
)

// NewHost is a host in a file that is about to be imported.
type NewHost struct {
	Host string   `json:"host"`
	Keys []string `json:"keys"` // type and fingerprint
	Old  []string `json:"old"`  // what is recorded now, when it is not the same
	keys []ssh.PublicKey
}

var hostName = regexp.MustCompile(`^(\[[\p{L}\p{N}._:%-]+\](:\d{1,5})?|[\p{L}\p{N}._:%-]+)$`)

// addr is the host with its port, as when connecting.
func (x *NewHost) addr() string {
	if _, _, err := net.SplitHostPort(x.Host); err == nil {
		return x.Host
	}
	return net.JoinHostPort(strings.Trim(x.Host, "[]"), "22")
}

// Import is a known_hosts file that has been read. Nothing is trusted by
// reading it.
type Import struct {
	New     []*NewHost `json:"new"`
	Changed []*NewHost `json:"changed"` // recorded with another key
	Same    int        `json:"same"`    // trusted already
	// Refused hosts have a key that is marked as revoked, here or in the file.
	Refused []string `json:"refused"`
	Revoked int      `json:"revoked"` // new marks that a key is revoked
	Hidden  int      `json:"hidden"`  // names that are scrambled, and not known from the sessions
	Untried int      `json:"untried"` // scrambled names that would take too long to look for
	Skipped int      `json:"skipped"` // patterns, authorities and lines that make no sense

	marks []string // lines
}

// maxScrambled is how many times a name is tried against a scrambled one.
var maxScrambled = 5_000_000

// scrambled is a name of HashKnownHosts, |1|salt|hash. Nobody can read it, but
// a name that is known already can be recognised.
type scrambled struct{ salt, sum []byte }

func unscramble(s string) (x scrambled, ok bool) {
	p := strings.Split(s, "|")
	if len(p) != 4 || p[0] != "" || p[1] != "1" {
		return x, false
	}
	var err, err2 error
	x.salt, err = base64.StdEncoding.DecodeString(p[2])
	x.sum, err2 = base64.StdEncoding.DecodeString(p[3])
	return x, err == nil && err2 == nil && len(x.sum) == sha1.Size
}

func (x scrambled) is(name string) bool {
	m := hmac.New(sha1.New, x.salt) // what the format uses
	m.Write([]byte(name))
	return hmac.Equal(m.Sum(nil), x.sum)
}

// Read compares a file in the format of known_hosts with what is recorded.
// known are addresses with a port that the user connects to; a scrambled name
// that is one of them is taken for it.
func (h *HostKeys) Read(b []byte, known ...string) (*Import, error) {
	if len(b) > MaxKnownHosts {
		return nil, errors.New("the file is too large")
	}
	names, tries := []string{}, maxScrambled
	for _, n := range known {
		if n = knownhosts.Normalize(strings.ToLower(n)); hostName.MatchString(n) {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	names = slices.Compact(names)
	in := &Import{New: []*NewHost{}, Changed: []*NewHost{}, Refused: []string{}}
	byHost, revoked, lines := map[string]*NewHost{}, map[string]bool{}, 0
	var order []*NewHost
	for l := range bytes.Lines(bytes.TrimPrefix(b, []byte("\ufeff"))) {
		l = bytes.TrimSpace(l)
		if len(l) == 0 || l[0] == '#' {
			continue
		}
		mark, hosts, key, _, _, err := ssh.ParseKnownHosts(l)
		if err != nil {
			in.Skipped++
			continue
		}
		lines++
		if mark == markRevoked {
			// A pattern is fine here: it can only refuse more.
			if slices.ContainsFunc(hosts, func(n string) bool { return strings.ContainsAny(n, "|!") }) {
				hosts = []string{"*"} // a revoked key is refused everywhere anyway
			}
			in.marks = append(in.marks, "@"+markRevoked+" "+strings.Join(hosts, ",")+" "+strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))))
			revoked[string(key.Marshal())] = true
			continue
		}
		if mark != "" {
			in.Skipped++
			continue
		}
		for _, n := range hosts {
			if strings.HasPrefix(n, "|") {
				x, ok := unscramble(n)
				if !ok {
					in.Hidden++
					continue
				}
				if tries -= len(names); tries < 0 {
					in.Untried++
					continue
				}
				i := slices.IndexFunc(names, x.is)
				if i < 0 {
					in.Hidden++
					continue
				}
				n = names[i]
			}
			if n = knownhosts.Normalize(strings.ToLower(n)); !hostName.MatchString(n) {
				in.Skipped++
				continue
			}
			x := byHost[n]
			if x == nil {
				if len(byHost) == maxNewHosts {
					return nil, errors.New("the file is too large")
				}
				x = &NewHost{Host: n, Old: []string{}}
				byHost[n] = x
				order = append(order, x)
			}
			if !slices.ContainsFunc(x.keys, func(k ssh.PublicKey) bool { return bytes.Equal(k.Marshal(), key.Marshal()) }) {
				x.keys = append(x.keys, key)
				x.Keys = append(x.Keys, key.Type()+" "+ssh.FingerprintSHA256(key))
			}
		}
	}
	if lines == 0 {
		return nil, errors.New("no host keys were found in the file")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	files, err := h.open()
	if err != nil {
		return nil, err
	}
	have, err := h.marks()
	if err != nil {
		return nil, err
	}
	in.marks = slices.DeleteFunc(in.marks, func(l string) bool {
		was := have[l]
		have[l] = true
		return was
	})
	in.Revoked = len(in.marks)
	for _, x := range order {
		v := Trusted
		if slices.ContainsFunc(x.keys, func(k ssh.PublicKey) bool { return revoked[string(k.Marshal())] }) {
			v = Revoked
		} else if v, x.Old, err = x.judge(files); err != nil {
			return nil, err
		}
		switch v {
		case Trusted:
			in.Same++
		case Unknown:
			in.New = append(in.New, x)
		case Changed:
			in.Changed = append(in.Changed, x)
		case Revoked:
			in.Refused = append(in.Refused, x.Host)
		}
	}
	for _, l := range [][]*NewHost{in.New, in.Changed} {
		slices.SortFunc(l, func(a, b *NewHost) int { return cmp.Compare(a.Host, b.Host) })
	}
	return in, nil
}

// judge takes all the keys of a host together: it is trusted only if each of
// them is, and has changed if any of them is another than what is recorded.
func (x *NewHost) judge(files []names) (Verdict, []string, error) {
	out, was := Trusted, []string{}
	for _, k := range x.keys {
		v, old, err := judge(files, x.addr(), k)
		if err != nil {
			return v, nil, err
		}
		for _, o := range old {
			if !slices.Contains(was, o) {
				was = append(was, o)
			}
		}
		out = max(out, v)
	}
	return out, was, nil
}

func (h *HostKeys) marks() (map[string]bool, error) {
	b, err := os.ReadFile(h.Path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	out := map[string]bool{}
	for l := range strings.Lines(string(b)) {
		if strings.HasPrefix(l, "@") {
			out[strings.TrimSpace(l)] = true
		}
	}
	return out, nil
}

// Add records the new hosts of a file, its marks of revoked keys, and those of
// the changed hosts that the user has chosen by name. It looks again at what is
// recorded, as that may have changed since the user saw it.
func (h *HostKeys) Add(in *Import, replace []string) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	files, err := h.open()
	if err != nil {
		return 0, err
	}
	have, err := h.marks()
	if err != nil {
		return 0, err
	}
	drop, add, n := map[string]bool{}, []string{}, 0
	take := func(x *NewHost, want Verdict) error {
		v, old, err := x.judge(files)
		if err != nil {
			return err
		}
		if v != want || !slices.Equal(old, x.Old) {
			return errors.New("the saved host keys have changed since the file was read; choose the file again")
		}
		for _, k := range x.keys {
			add = append(add, knownhosts.Line([]string{x.addr()}, k))
		}
		n++
		return nil
	}
	for _, x := range in.New {
		if err := take(x, Unknown); err != nil {
			return 0, err
		}
	}
	for _, x := range in.Changed {
		if slices.Contains(replace, x.Host) {
			if err := take(x, Changed); err != nil {
				return 0, err
			}
			drop[x.Host] = true
		}
	}
	for _, l := range in.marks {
		if !have[l] {
			add = append(add, l)
		}
	}
	return n, h.rewrite(drop, add...)
}

// Unrevoke removes marks that a key is revoked.
func (h *HostKeys) Unrevoke(e HostKeyEntry) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	b, err := os.ReadFile(h.Path)
	if err != nil {
		return err
	}
	var keep []string
	for l := range strings.Lines(string(b)) {
		if l = strings.TrimSpace(l); l == "" {
			continue
		}
		mark, hosts, key, _, _, err := ssh.ParseKnownHosts([]byte(l))
		if err == nil && mark == markRevoked && strings.Join(hosts, ",") == e.Host && ssh.FingerprintSHA256(key) == e.Fingerprint {
			continue
		}
		keep = append(keep, l)
	}
	return h.replace(keep)
}

// Export returns GeekTerm's own records in the format of known_hosts.
func (h *HostKeys) Export() ([]byte, int, error) {
	list, err := h.List()
	if err != nil {
		return nil, 0, err
	}
	if len(list) == 0 {
		return nil, 0, errors.New("there are no host keys to export")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	b, err := os.ReadFile(h.Path)
	return b, len(list), err
}
