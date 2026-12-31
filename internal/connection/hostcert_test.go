package connection

import (
	"crypto/rand"
	"strings"
	"testing"

	"github.com/geekterm/geekterm/internal/credentials"
	"github.com/geekterm/geekterm/internal/testssh"
	"golang.org/x/crypto/ssh"
)

// A server has a certificate beside its key. No authority is known for it, so
// it is met like any other: its key is shown, recorded, and guarded.
func TestServerWithAHostCertificate(t *testing.T) {
	key, ca := testssh.NewKey(t), testssh.NewKey(t)
	cert := &ssh.Certificate{Key: key.PublicKey(), CertType: ssh.HostCert, ValidPrincipals: []string{"127.0.0.1"}, ValidBefore: ssh.CertTimeInfinity}
	if err := cert.SignCert(rand.Reader, ca); err != nil {
		t.Fatal(err)
	}
	certified, err := ssh.NewCertSigner(cert, key)
	if err != nil {
		t.Fatal(err)
	}
	s := testssh.Start(t, testssh.Options{Password: "s3cret", Key: key, Config: func(c *ssh.ServerConfig) { c.AddHostKey(certified) }})
	d, u := dialer(t, yes)
	tg := target(s, &credentials.Profile{PasswordRef: "op://a/b/pw"})
	for range 2 {
		c, err := d.SSH(ctxT(t), []Target{tg}, "xterm", 80, 24)
		if err != nil {
			t.Fatal(err)
		}
		c.Close()
	}
	if len(u.asked) != 1 || u.asked[0].Kind != "hostkey" || !strings.HasSuffix(u.asked[0].Fingerprint, ssh.FingerprintSHA256(key.PublicKey())) {
		t.Fatalf("%+v", u.asked)
	}

	// Only a certificate, of an unknown authority: refused without a question.
	only := testssh.Start(t, testssh.Options{Password: "s3cret", Key: certified})
	d, u = dialer(t, yes)
	if c, err := d.SSH(ctxT(t), []Target{target(only, &credentials.Profile{PasswordRef: "op://a/b/pw"})}, "xterm", 80, 24); err == nil {
		c.Close()
		t.Error("a certificate was accepted without its authority")
	}
	if len(u.asked) != 0 {
		t.Errorf("%+v", u.asked)
	}
}
