// Package security holds host key trust decisions.
package security

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

type Verdict int

const (
	Trusted Verdict = iota
	Unknown
	Changed
	Revoked
)

// HostKeys checks GeekTerm's own known_hosts file first, then the user's
// OpenSSH file. The latter is never written to. A revoked key is refused no
// matter which of the files says so.
type HostKeys struct {
	Path     string
	ReadOnly []string
	mu       sync.Mutex
}

// names is what one file says. All names in it are in small letters, as OpenSSH
// takes them without regard to that, and the library does not.
type names struct {
	all ssh.HostKeyCallback
	// Scrambled names cannot be changed. Other programs may have made them from
	// a name as it was typed, so they are also looked up like that. Nothing else
	// is: a pattern such as !core1 would then not keep Core1 out.
	scrambled ssh.HostKeyCallback
}

// open reads the files, GeekTerm's own first.
func (h *HostKeys) open() (out []names, err error) {
	for _, f := range append([]string{h.Path}, h.ReadOnly...) {
		b, err := os.ReadFile(f)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		var n names
		if err == nil {
			low, scrambled := lowered(string(b))
			n.all, err = h.parse(low)
			if err == nil && scrambled != "" {
				n.scrambled, err = h.parse(scrambled)
				if err != nil && !errors.Is(err, errCopy) {
					n.scrambled, err = nil, nil // these lines make no sense, but the others have been read
				}
			}
		}
		if err != nil {
			if f != h.Path && !errors.Is(err, errCopy) {
				continue // an unreadable OpenSSH file must not grant or block trust
			}
			return nil, fmt.Errorf("read %s: %w", f, err)
		}
		out = append(out, n)
	}
	return out, nil
}

// errCopy is no fault of the file. What it says must then not be passed over,
// as it may be that a key is revoked.
var errCopy = errors.New("no room for a temporary file")

// parse reads lines as the library does, which takes them from files only.
func (h *HostKeys) parse(lines string) (ssh.HostKeyCallback, error) {
	f, err := os.CreateTemp("", "geekterm-hosts-")
	if err != nil {
		f, err = os.CreateTemp(filepath.Dir(h.Path), "geekterm-hosts-")
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errCopy, err)
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(lines)
	if err = errors.Join(err, f.Close()); err != nil {
		return nil, fmt.Errorf("%w: %w", errCopy, err)
	}
	return knownhosts.New(f.Name())
}

// lowered writes the names of all hosts in small letters. The lines with
// scrambled names, |1|, are kept, and also returned by themselves.
func lowered(file string) (all, scrambled string) {
	var out, own strings.Builder
	for l := range strings.Lines(file) {
		rest := strings.TrimLeft(l, " \t")
		if strings.HasPrefix(rest, "@") {
			if i := strings.IndexAny(rest, " \t"); i >= 0 {
				rest = strings.TrimLeft(rest[i:], " \t")
			}
		}
		end := strings.IndexAny(rest, " \t")
		if end < 0 || rest[0] == '#' {
			out.WriteString(l)
			continue
		}
		if rest[0] == '|' {
			own.WriteString(l)
			if !strings.HasSuffix(l, "\n") {
				own.WriteString("\n")
			}
		}
		names := strings.Split(rest[:end], ",")
		for i, n := range names {
			if !strings.HasPrefix(n, "|") {
				names[i] = strings.ToLower(n)
			}
		}
		out.WriteString(l[:len(l)-len(rest)] + strings.Join(names, ",") + rest[end:])
	}
	return out.String(), own.String()
}

func ask(cb ssh.HostKeyCallback, addr string, key ssh.PublicKey) (Verdict, []string, error) {
	err := cb(addr, noAddr, key)
	var ke *knownhosts.KeyError
	var re *knownhosts.RevokedError
	switch {
	case err == nil:
		return Trusted, nil, nil
	case errors.As(err, &re):
		return Revoked, nil, nil
	case errors.As(err, &ke) && len(ke.Want) == 0:
		return Unknown, nil, nil
	case errors.As(err, &ke):
		var old []string
		for _, k := range ke.Want {
			old = append(old, k.Key.Type()+" "+ssh.FingerprintSHA256(k.Key))
		}
		return Changed, old, nil
	}
	return Unknown, nil, err
}

// noAddr keeps matching on the name the user asked for only. Matching the
// resolved address too would let a stale IP entry shadow the real name, and
// is meaningless behind a jump host.
var noAddr net.Addr = &net.TCPAddr{IP: net.IPv4zero}

// Check returns the verdict for key and, when Changed, the recorded keys.
func (h *HostKeys) Check(addr string, key ssh.PublicKey) (Verdict, []string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	files, err := h.open()
	if err != nil {
		return Unknown, nil, err
	}
	v, old, err := judge(files, addr, key)
	// With no file at all nothing has looked at it as a certificate.
	if _, ok := key.(*ssh.Certificate); ok && err == nil && v == Unknown {
		err = errors.New("the server only shows a certificate, and its authority is not known")
	}
	return v, old, err
}

func judge(files []names, addr string, key ssh.PublicKey) (Verdict, []string, error) {
	verdict, recorded := Unknown, []string(nil)
	low := strings.ToLower(addr)
	_, cert := key.(*ssh.Certificate)
	for _, f := range files {
		v, old, err := ask(f.all, low, key)
		// A certificate that is good stays so. The scrambled lines need not know its
		// authority, and all has the marks that revoke, which hold for every name.
		if err == nil && v != Revoked && low != addr && f.scrambled != nil && !cert {
			var also Verdict
			var more []string
			if also, more, err = ask(f.scrambled, addr, key); v == Unknown || also == Revoked {
				v, old = also, more
			}
		}
		if err != nil {
			return Unknown, nil, err
		}
		if v == Revoked {
			return v, nil, nil
		}
		if verdict == Unknown {
			verdict, recorded = v, old
		}
	}
	return verdict, recorded, nil
}

type probeKey struct{}

func (probeKey) Type() string                        { return "geekterm-probe" }
func (probeKey) Marshal() []byte                     { return []byte("geekterm-probe") }
func (probeKey) Verify([]byte, *ssh.Signature) error { return errors.New("probe") }

// Prefer orders algs so that key types already on record for addr come first.
// Otherwise a server with several keys could look as if its key had changed.
// Without any line for addr there is no authority either that could vouch for a
// certificate, so the server is asked for its plain key before that.
func (h *HostKeys) Prefer(addr string, algs []string) []string {
	_, old, err := h.Check(addr, probeKey{})
	known := map[string]bool{}
	for _, o := range old {
		t, _, _ := strings.Cut(o, " ")
		known[t] = true
		if t == ssh.KeyAlgoRSA {
			known[ssh.KeyAlgoRSASHA256], known[ssh.KeyAlgoRSASHA512] = true, true
		}
	}
	out := slices.Clone(algs)
	if err == nil && len(old) == 0 {
		cert := func(alg string) bool { return strings.Contains(alg, "-cert-v01@") }
		return append(slices.DeleteFunc(slices.Clone(algs), cert), slices.DeleteFunc(out, func(alg string) bool { return !cert(alg) })...)
	}
	slices.SortStableFunc(out, func(a, b string) int {
		switch {
		case known[a] == known[b]:
			return 0
		case known[a]:
			return -1
		}
		return 1
	})
	return out
}

// Trust records key for addr, replacing whatever GeekTerm had recorded.
func (h *HostKeys) Trust(addr string, key ssh.PublicKey) error {
	if !plainHost(addr) {
		return fmt.Errorf("%q cannot be recorded as a host", addr)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.trust(addr, key)
}

func (h *HostKeys) trust(addr string, key ssh.PublicKey) error {
	addr = strings.ToLower(addr)
	return h.rewrite(map[string]bool{knownhosts.Normalize(addr): true}, knownhosts.Line([]string{addr}, key))
}

// Accept records key after the user has answered a question about it. was and
// old are what Check said before the question. It returns false, and records
// nothing, when something else is on record now: the answer was not about that.
func (h *HostKeys) Accept(addr string, key ssh.PublicKey, was Verdict, old []string) (bool, error) {
	if !plainHost(addr) {
		return false, fmt.Errorf("%q cannot be recorded as a host", addr)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	files, err := h.open()
	if err != nil {
		return false, err
	}
	v, now, err := judge(files, addr, key)
	switch {
	case err != nil:
		return false, err
	case v == Trusted: // answered in another terminal
		return true, nil
	case v != was || !slices.Equal(now, old):
		return false, nil
	}
	return true, h.trust(addr, key)
}

// plainHost refuses what has a meaning in known_hosts and could make the entry
// match more.
func plainHost(addr string) bool {
	return addr != "" && !strings.ContainsAny(addr, " \t\r\n,*?!|#@")
}

// Forget removes GeekTerm's record for addr.
func (h *HostKeys) Forget(addr string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.rewrite(map[string]bool{knownhosts.Normalize(addr): true})
}

// rewrite removes the lines of some hosts, by their name in the file, and adds
// others. A mark that a key is revoked is no such line, and stays.
func (h *HostKeys) rewrite(names map[string]bool, add ...string) error {
	drop := map[string]bool{}
	for n := range names {
		drop[strings.ToLower(n)] = true
	}
	b, err := os.ReadFile(h.Path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var out []string
	for l := range strings.Lines(string(b)) {
		l = strings.TrimRight(l, "\r\n")
		host, _, _ := strings.Cut(l, " ")
		if l != "" && !drop[strings.ToLower(host)] {
			out = append(out, l)
		}
	}
	return h.replace(append(out, add...))
}

// replace writes the file so that a failure leaves the old one.
func (h *HostKeys) replace(lines []string) error {
	body := strings.Join(lines, "\n")
	if body != "" {
		body += "\n"
	}
	if err := os.MkdirAll(filepath.Dir(h.Path), 0o700); err != nil {
		return err
	}
	tmp := h.Path + ".tmp"
	if err := writeSynced(tmp, body); err != nil {
		return err
	}
	// One that cannot be read would stop every connection.
	if _, err := knownhosts.New(tmp); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, h.Path)
}

// writeSynced also waits for the disk: a power cut must not lose the marks.
func writeSynced(path, body string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(body)
	return errors.Join(err, f.Sync(), f.Close())
}

type HostKeyEntry struct {
	Host        string `json:"host"`
	Type        string `json:"type"`
	Fingerprint string `json:"fingerprint"`
	Revoked     bool   `json:"revoked"` // the key is refused
}

// List returns the entries GeekTerm itself has recorded.
func (h *HostKeys) List() ([]HostKeyEntry, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	b, err := os.ReadFile(h.Path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	out := []HostKeyEntry{}
	for len(b) > 0 {
		mark, hosts, key, _, rest, err := ssh.ParseKnownHosts(b)
		if err != nil {
			break
		}
		out = append(out, HostKeyEntry{strings.Join(hosts, ","), key.Type(), ssh.FingerprintSHA256(key), mark == markRevoked})
		b = rest
	}
	return out, nil
}
