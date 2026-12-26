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

func (h *HostKeys) check(file, addr string, remote net.Addr, key ssh.PublicKey) (Verdict, []string, error) {
	if _, err := os.Stat(file); errors.Is(err, os.ErrNotExist) {
		return Unknown, nil, nil
	}
	cb, err := knownhosts.New(file)
	if err != nil {
		return Unknown, nil, fmt.Errorf("read %s: %w", file, err)
	}
	err = cb(addr, remote, key)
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
	verdict, recorded := Unknown, []string(nil)
	for _, f := range append([]string{h.Path}, h.ReadOnly...) {
		v, old, err := h.check(f, addr, noAddr, key)
		if err != nil {
			if f != h.Path {
				continue // an unreadable OpenSSH file must not grant or block trust
			}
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
func (h *HostKeys) Prefer(addr string, algs []string) []string {
	_, old, _ := h.Check(addr, probeKey{})
	known := map[string]bool{}
	for _, o := range old {
		t, _, _ := strings.Cut(o, " ")
		known[t] = true
		if t == ssh.KeyAlgoRSA {
			known[ssh.KeyAlgoRSASHA256], known[ssh.KeyAlgoRSASHA512] = true, true
		}
	}
	out := slices.Clone(algs)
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
	// These have a meaning in known_hosts and could make the entry match more.
	if addr == "" || strings.ContainsAny(addr, " \t\r\n,*?!|#@") {
		return fmt.Errorf("%q cannot be recorded as a host", addr)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.rewrite(addr, knownhosts.Line([]string{addr}, key))
}

// Forget removes GeekTerm's record for addr.
func (h *HostKeys) Forget(addr string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.rewrite(addr, "")
}

func (h *HostKeys) rewrite(addr, add string) error {
	b, err := os.ReadFile(h.Path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var out []string
	for l := range strings.Lines(string(b)) {
		l = strings.TrimRight(l, "\r\n")
		host, _, _ := strings.Cut(l, " ")
		if l != "" && host != knownhosts.Normalize(addr) {
			out = append(out, l)
		}
	}
	if add != "" {
		out = append(out, add)
	}
	body := strings.Join(out, "\n")
	if body != "" {
		body += "\n"
	}
	if err := os.MkdirAll(filepath.Dir(h.Path), 0o700); err != nil {
		return err
	}
	tmp := h.Path + ".tmp"
	if err := os.WriteFile(tmp, []byte(body), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, h.Path)
}

type HostKeyEntry struct {
	Host        string `json:"host"`
	Type        string `json:"type"`
	Fingerprint string `json:"fingerprint"`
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
		_, hosts, key, _, rest, err := ssh.ParseKnownHosts(b)
		if err != nil {
			break
		}
		out = append(out, HostKeyEntry{strings.Join(hosts, ","), key.Type(), ssh.FingerprintSHA256(key)})
		b = rest
	}
	return out, nil
}
