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

// OpenSSH takes names without regard to capital letters. A key that differs
// from the one on record must be reported however either name is written.
func TestCapitalLetters(t *testing.T) {
	a, b := newKey(t), newKey(t)
	for _, name := range []string{"Core1", "CORE1,10.0.0.1", "*ORE1", knownhosts.HashHostname("core1")} {
		dir := t.TempDir()
		theirs := filepath.Join(dir, "theirs")
		if err := os.WriteFile(theirs, []byte("# Mine\n"+name+" "+string(ssh.MarshalAuthorizedKey(a))), 0o600); err != nil {
			t.Fatal(err)
		}
		h := &HostKeys{Path: filepath.Join(dir, "known_hosts"), ReadOnly: []string{theirs}}
		for _, addr := range []string{"core1:22", "Core1:22"} {
			verdict(t, h, addr, a, Trusted)
			verdict(t, h, addr, b, Changed)
		}
		verdict(t, h, "core2:22", b, Unknown)
	}
	// What a pattern keeps out is out however it is written.
	for line, addrs := range map[string][]string{
		"*,!CORE1": {"CORE1:22", "core1:22", "Core1:22"}, "*,!core1": {"CORE1:22"}, "*.lab,!Core1.lab": {"Core1.lab:22", "core1.LAB:22"},
	} {
		h := &HostKeys{Path: filepath.Join(t.TempDir(), "known_hosts")}
		if err := os.WriteFile(h.Path, []byte(line+" "+string(ssh.MarshalAuthorizedKey(a))+knownhosts.HashHostname("other")+" "+string(ssh.MarshalAuthorizedKey(a))), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, addr := range addrs {
			verdict(t, h, addr, a, Unknown)
		}
	}
	// A scrambled name can have been made from capitals.
	odd := &HostKeys{Path: filepath.Join(t.TempDir(), "known_hosts")}
	if err := os.WriteFile(odd.Path, []byte(knownhosts.HashHostname("Core1")+" "+string(ssh.MarshalAuthorizedKey(a))), 0o600); err != nil {
		t.Fatal(err)
	}
	verdict(t, odd, "Core1:22", a, Trusted)
	verdict(t, odd, "Core1:22", b, Changed)
	h := &HostKeys{Path: filepath.Join(t.TempDir(), "known_hosts")}
	if err := os.WriteFile(h.Path, []byte("SW1 "+string(ssh.MarshalAuthorizedKey(a))+"@revoked *.Lab "+string(ssh.MarshalAuthorizedKey(b))), 0o600); err != nil {
		t.Fatal(err)
	}
	verdict(t, h, "x.lab:22", b, Revoked)
	c := newKey(t)
	if err := h.Trust("Sw1:22", c); err != nil { // replaces the one of SW1
		t.Fatal(err)
	}
	verdict(t, h, "sw1:22", c, Trusted)
	verdict(t, h, "sw1:22", a, Changed)
	if err := h.Forget("SW1"); err != nil {
		t.Fatal(err)
	}
	verdict(t, h, "sw1:22", c, Unknown)
}

// An answer counts only for what was on record when the question was asked.
func TestAcceptLooksAgain(t *testing.T) {
	h := &HostKeys{Path: filepath.Join(t.TempDir(), "known_hosts")}
	a, b := newKey(t), newKey(t)
	if ok, err := h.Accept("sw1:22", a, Unknown, nil); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if ok, err := h.Accept("sw1:22", b, Unknown, nil); ok || err != nil {
		t.Fatal("another key was replaced without a question", err)
	}
	verdict(t, h, "sw1:22", a, Trusted)
	_, old, _ := h.Check("sw1:22", b)
	if ok, err := h.Accept("sw1:22", b, Changed, old); !ok || err != nil {
		t.Fatal(ok, err)
	}
	verdict(t, h, "sw1:22", b, Trusted)
	// It was a change then too, but from another key.
	c := newKey(t)
	if ok, err := h.Accept("sw1:22", c, Changed, old); ok || err != nil {
		t.Fatal("a key was replaced that the user has not seen", err)
	}
}

// When the files cannot be looked through, that is an error, and not a new host.
func TestNoRoomForCopies(t *testing.T) {
	dir := t.TempDir()
	theirs := filepath.Join(dir, "theirs")
	a := newKey(t)
	if err := os.WriteFile(theirs, []byte("@revoked * "+string(ssh.MarshalAuthorizedKey(a))), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(v, filepath.Join(dir, "none"))
	}
	verdict(t, &HostKeys{Path: filepath.Join(dir, "own"), ReadOnly: []string{theirs}}, "sw1:22", a, Revoked)
	h := &HostKeys{Path: filepath.Join(dir, "gone", "own"), ReadOnly: []string{theirs}}
	if v, _, err := h.Check("sw1:22", a); err == nil {
		t.Error("it was passed over:", v)
	}
}

// A line that makes no sense must not take the others with it.
func TestBrokenScrambledLine(t *testing.T) {
	a, b, c := newKey(t), newKey(t), newKey(t)
	good := "core1 " + string(ssh.MarshalAuthorizedKey(a)) + "@revoked * " + string(ssh.MarshalAuthorizedKey(b))
	for _, bad := range []string{"|1|cut ssh-ed25519 AAAA\n", knownhosts.HashHostname("x") + " ssh-new AAAA\n"} {
		dir := t.TempDir()
		theirs := filepath.Join(dir, "theirs")
		if err := os.WriteFile(theirs, []byte(good+bad), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, h := range []*HostKeys{{Path: filepath.Join(dir, "own"), ReadOnly: []string{theirs}}, {Path: theirs}} {
			for _, addr := range []string{"core1:22", "Core1:22"} {
				verdict(t, h, addr, a, Trusted)
				verdict(t, h, addr, b, Revoked)
				verdict(t, h, addr, c, Changed)
			}
		}
	}
}

// Lines with scrambled names are looked up as typed as well. They do not know
// the authority of a certificate, and must not take back what the others said.
func TestCertificateBesideScrambledNames(t *testing.T) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ca, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	cert := &ssh.Certificate{Key: newKey(t), CertType: ssh.HostCert, ValidPrincipals: []string{"core1.lab"}, ValidBefore: ssh.CertTimeInfinity}
	if err := cert.SignCert(rand.Reader, ca); err != nil {
		t.Fatal(err)
	}
	trusted := "@cert-authority *.Lab " + string(ssh.MarshalAuthorizedKey(ca.PublicKey())) + knownhosts.HashHostname("other") + " " + string(ssh.MarshalAuthorizedKey(newKey(t)))
	h := &HostKeys{Path: filepath.Join(t.TempDir(), "known_hosts")}
	for lines, good := range map[string]bool{
		trusted: true,
		trusted + "@revoked * " + string(ssh.MarshalAuthorizedKey(ca.PublicKey())):                              false,
		trusted + "@revoked " + knownhosts.HashHostname("x") + " " + string(ssh.MarshalAuthorizedKey(cert.Key)): false,
	} {
		if err := os.WriteFile(h.Path, []byte(lines), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, addr := range []string{"core1.lab:22", "Core1.lab:22"} {
			if v, _, err := h.Check(addr, cert); (v == Trusted && err == nil) != good {
				t.Error(addr, good, v, err)
			}
		}
	}
}
