package security

import (
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func newKey(t *testing.T) ssh.PublicKey {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	k, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func verdict(t *testing.T, h *HostKeys, addr string, k ssh.PublicKey, want Verdict) {
	t.Helper()
	got, _, err := h.Check(addr, k)
	if err != nil || got != want {
		t.Fatalf("%s: verdict %v, error %v, want %v", addr, got, err, want)
	}
}

func TestTrustReplaceForget(t *testing.T) {
	h := &HostKeys{Path: filepath.Join(t.TempDir(), "known_hosts")}
	a, b := newKey(t), newKey(t)
	verdict(t, h, "sw1:22", a, Unknown)
	if err := h.Trust("sw1:22", a); err != nil {
		t.Fatal(err)
	}
	verdict(t, h, "sw1:22", a, Trusted)
	verdict(t, h, "sw1:22", b, Changed)
	verdict(t, h, "sw1:2222", a, Unknown)
	if err := h.Trust("sw1:22", b); err != nil {
		t.Fatal(err)
	}
	verdict(t, h, "sw1:22", a, Changed)
	if err := h.Forget("sw1:22"); err != nil {
		t.Fatal(err)
	}
	verdict(t, h, "sw1:22", b, Unknown)
}

// An address must never add patterns or lines of its own to known_hosts.
func TestTrustRefusesPatterns(t *testing.T) {
	h := &HostKeys{Path: filepath.Join(t.TempDir(), "known_hosts")}
	k := newKey(t)
	for _, addr := range []string{"[::1%1,*]:22", "*:22", "a?:22", "!a:22", "a b:22", "a\n*:22", "|1|x:22", "#a:22", "@revoked:22", ""} {
		if h.Trust(addr, k) == nil {
			t.Errorf("%q was recorded", addr)
		}
	}
	verdict(t, h, "other:22", k, Unknown)
	if err := h.Trust("[fe80::1%en0]:22", k); err != nil {
		t.Fatal(err)
	}
}

func TestRevokedWinsOverTrusted(t *testing.T) {
	dir := t.TempDir()
	h := &HostKeys{Path: filepath.Join(dir, "own"), ReadOnly: []string{filepath.Join(dir, "openssh")}}
	k := newKey(t)
	if err := h.Trust("sw1:22", k); err != nil {
		t.Fatal(err)
	}
	line := "@revoked " + knownhosts.Line([]string{"sw1:22"}, k) + "\n"
	if err := os.WriteFile(h.ReadOnly[0], []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	verdict(t, h, "sw1:22", k, Revoked)
}
