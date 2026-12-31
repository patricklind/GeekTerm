package security

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func TestImport(t *testing.T) {
	dir := t.TempDir()
	h := &HostKeys{Path: filepath.Join(dir, "own"), ReadOnly: []string{filepath.Join(dir, "openssh")}}
	same, other, fresh, bad := newKey(t), newKey(t), newKey(t), newKey(t)
	line := func(k ssh.PublicKey, hosts ...string) string { return knownhosts.Line(hosts, k) + "\n" }
	os.WriteFile(h.ReadOnly[0], []byte(line(same, "ssh-knows")+line(same, "ssh-other")), 0o600)
	for _, a := range []string{"same:22", "changed:22", "kept:22"} {
		if err := h.Trust(a, same); err != nil {
			t.Fatal(err)
		}
	}
	file := "\ufeff# a comment\r\n\r\n" +
		line(same, "same") + line(same, "ssh-knows") +
		line(other, "changed") + line(other, "kept") + line(other, "ssh-other") +
		line(fresh, "new1", "10.0.0.1") + line(other, "[new1]:2222") + line(fresh, "[fe80::1]:22") +
		line(bad, "evil") + "@revoked * " + string(ssh.MarshalAuthorizedKey(bad)) +
		"@cert-authority *.example " + string(ssh.MarshalAuthorizedKey(other)) +
		line(fresh, "*.example", "!x", "a?") + knownhosts.HashHostname("secret") + " " + string(ssh.MarshalAuthorizedKey(fresh)) +
		"nonsense\n"
	in, err := h.Read([]byte(file))
	if err != nil {
		t.Fatal(err)
	}
	names := func(l []*NewHost) (s string) {
		for _, x := range l {
			s += x.Host + " "
		}
		return
	}
	if got := names(in.New); !strings.Contains(got, "10.0.0.1 ") || !strings.Contains(got, "[new1]:2222 ") || !strings.Contains(got, "new1 ") || !strings.Contains(got, "fe80::1") || len(in.New) != 4 {
		t.Errorf("new: %q", got)
	}
	if got := names(in.Changed); got != "changed kept ssh-other " || !strings.Contains(in.Changed[0].Old[0], ssh.FingerprintSHA256(same)) {
		t.Errorf("changed: %q", got)
	}
	if in.Same != 2 || strings.Join(in.Refused, " ") != "evil" || in.Revoked != 1 || in.Hidden != 1 || in.Skipped != 5 {
		t.Errorf("%+v", in)
	}
	verdict(t, h, "new1:22", fresh, Unknown) // reading trusts nothing

	if n, err := h.Add(in, []string{"changed", "not-in-the-file"}); err != nil || n != 5 {
		t.Fatal(n, err)
	}
	verdict(t, h, "new1:22", fresh, Trusted)
	verdict(t, h, "new1:2222", other, Trusted)
	verdict(t, h, "10.0.0.1:22", fresh, Trusted)
	verdict(t, h, "[fe80::1]:22", fresh, Trusted)
	verdict(t, h, "changed:22", other, Trusted)
	verdict(t, h, "changed:22", same, Changed)
	verdict(t, h, "kept:22", same, Trusted)
	verdict(t, h, "kept:22", other, Changed)
	verdict(t, h, "ssh-other:22", other, Changed)
	verdict(t, h, "evil:22", bad, Revoked)
	verdict(t, h, "x.example:22", fresh, Unknown)

	// Out and in again gives nothing new.
	b, n, err := h.Export()
	if err != nil || n != 8 {
		t.Fatal(n, err)
	}
	if again, err := h.Read(b); err != nil || len(again.New)+len(again.Changed)+again.Revoked+again.Skipped != 0 || again.Same != 7 {
		t.Errorf("%+v %v", again, err)
	}
	// On another computer it gives the same trust.
	h2 := &HostKeys{Path: filepath.Join(t.TempDir(), "own")}
	in2, err := h2.Read(b)
	if err != nil || len(in2.New) != 7 {
		t.Fatal(in2, err)
	}
	if _, err := h2.Add(in2, nil); err != nil {
		t.Fatal(err)
	}
	verdict(t, h2, "kept:22", same, Trusted)
	verdict(t, h2, "any:22", bad, Revoked)

	list, _ := h.List()
	for _, e := range list {
		if e.Revoked {
			if err := h.Unrevoke(e); err != nil {
				t.Fatal(err)
			}
		}
	}
	verdict(t, h, "evil:22", bad, Unknown)
	verdict(t, h, "new1:22", fresh, Trusted)
}

func TestImportIsLookedAtAgain(t *testing.T) {
	h := &HostKeys{Path: filepath.Join(t.TempDir(), "own")}
	a, b := newKey(t), newKey(t)
	in, err := h.Read([]byte(knownhosts.Line([]string{"sw1"}, a)))
	if err != nil {
		t.Fatal(err)
	}
	h.Trust("sw1:22", b) // while the user was reading
	if _, err := h.Add(in, nil); err == nil {
		t.Error("a key was replaced without a question")
	}
	verdict(t, h, "sw1:22", b, Trusted)

	for _, s := range []string{"", "# only\n", "hello world\n", string(make([]byte, MaxKnownHosts+1))} {
		if _, err := h.Read([]byte(s)); err == nil {
			t.Errorf("%.20q was read", s)
		}
	}
	if _, _, err := (&HostKeys{Path: filepath.Join(t.TempDir(), "none")}).Export(); err == nil {
		t.Error("nothing was exported")
	}
}

// Whatever is in a file, the records can be read afterwards, and what was
// trusted still is.
func FuzzImport(f *testing.F) {
	k := "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIGPKSUuyfCJWkDNTRuYgEJmEqWOmBtPq4HYUJz0yLHQc"
	for _, s := range []string{"a " + k, "[a]:22,b,[::1]:2222 " + k, "@revoked *,!b " + k, "[a " + k, "[]:22 " + k, "a]:99999 " + k, "%:: " + k, "|1|x|y " + k} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		h := &HostKeys{Path: filepath.Join(t.TempDir(), "own")}
		mine := newKey(t)
		if err := h.Trust("mine:22", mine); err != nil {
			t.Fatal(err)
		}
		in, err := h.Read([]byte(s))
		if err != nil {
			return
		}
		if _, err := h.Add(in, nil); err != nil {
			return
		}
		verdict(t, h, "mine:22", mine, Trusted)
		for _, x := range in.New {
			for _, k := range x.keys {
				if v, _, err := h.Check(x.addr(), k); err != nil || v != Trusted && v != Revoked {
					t.Errorf("%q: %v %v", x.Host, v, err)
				}
			}
		}
	})
}

// The mark is kept whatever names it has, since the key is refused everywhere.
func TestImportKeepsEveryRevocation(t *testing.T) {
	for _, names := range []string{"*,!lab", "|1|F1E1KeoE/eEWhi10WpGv4OdiO6Y=|3988QV0VE8wmZL7suNrYQLITLCg=", "sw1"} {
		h, bad := &HostKeys{Path: filepath.Join(t.TempDir(), "known")}, newKey(t)
		in, err := h.Read([]byte("@revoked " + names + " " + string(ssh.MarshalAuthorizedKey(bad))))
		if err != nil || in.Revoked != 1 || in.Skipped != 0 {
			t.Fatal(names, in, err)
		}
		if _, err := h.Add(in, nil); err != nil {
			t.Fatal(err)
		}
		if l, err := h.List(); err != nil || len(l) != 1 || !l[0].Revoked {
			t.Error(names, l, err)
		}
		if in, err := h.Read([]byte("other " + string(ssh.MarshalAuthorizedKey(bad)))); err != nil || len(in.Refused) != 1 || len(in.New) != 0 {
			t.Error(names, in, err)
		}
	}
}

// Scrambled names are recognised when they are those of a session, and only then.
func TestImportScrambled(t *testing.T) {
	h := &HostKeys{Path: filepath.Join(t.TempDir(), "own")}
	a, b, c := newKey(t), newKey(t), newKey(t)
	line := func(k ssh.PublicKey, host string) string {
		return knownhosts.HashHostname(knownhosts.Normalize(host)) + " " + string(ssh.MarshalAuthorizedKey(k))
	}
	if err := h.Trust("sw2:22", a); err != nil {
		t.Fatal(err)
	}
	file := line(a, "sw1") + line(b, "sw1:2222") + line(b, "sw2") + line(c, "unknown") + "|1|x|y " + string(ssh.MarshalAuthorizedKey(c))
	in, err := h.Read([]byte(file), "SW1:22", "sw1:2222", "sw2:22", "sw1:22", "bad name:22")
	if err != nil {
		t.Fatal(err)
	}
	if len(in.New) != 2 || in.New[0].Host != "[sw1]:2222" || in.New[1].Host != "sw1" || len(in.Changed) != 1 || in.Changed[0].Host != "sw2" || in.Hidden != 2 {
		t.Fatalf("%+v", in)
	}
	if _, err := h.Add(in, nil); err != nil {
		t.Fatal(err)
	}
	verdict(t, h, "sw1:22", a, Trusted)
	verdict(t, h, "sw1:2222", b, Trusted)
	verdict(t, h, "sw2:22", b, Changed)
}

func TestTooManyScrambled(t *testing.T) {
	was := maxScrambled
	maxScrambled = 1000
	t.Cleanup(func() { maxScrambled = was })
	h := &HostKeys{Path: filepath.Join(t.TempDir(), "own")}
	line := knownhosts.HashHostname("sw1") + " " + string(ssh.MarshalAuthorizedKey(newKey(t)))
	known := make([]string, maxScrambled/2+1)
	for i := range known {
		known[i] = "h" + strconv.Itoa(i) + ":22"
	}
	in, err := h.Read([]byte(line+line+line), known...)
	if err != nil || in.Hidden != 1 || in.Untried != 2 {
		t.Fatalf("%+v %v", in, err)
	}
}

// A name in capitals is the same host as the one on record.
func TestImportCapitals(t *testing.T) {
	h := &HostKeys{Path: filepath.Join(t.TempDir(), "own")}
	a, b := newKey(t), newKey(t)
	if err := h.Trust("sw1:22", a); err != nil {
		t.Fatal(err)
	}
	in, err := h.Read([]byte("SW1 " + string(ssh.MarshalAuthorizedKey(b)) + "SW2 " + string(ssh.MarshalAuthorizedKey(b))))
	if err != nil {
		t.Fatal(err)
	}
	if len(in.Changed) != 1 || in.Changed[0].Host != "sw1" || len(in.New) != 1 || in.New[0].Host != "sw2" {
		t.Fatalf("%+v", in)
	}
}
