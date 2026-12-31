package connection

import (
	"context"
	"crypto/rand"
	"encoding/pem"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/credentials"
	"github.com/geekterm/geekterm/internal/keys"
	"github.com/geekterm/geekterm/internal/testssh"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

func certServer(t *testing.T, ca ssh.PublicKey) *testssh.Server {
	check := &ssh.CertChecker{IsUserAuthority: func(k ssh.PublicKey) bool { return string(k.Marshal()) == string(ca.Marshal()) }}
	return testssh.Start(t, testssh.Options{Config: func(c *ssh.ServerConfig) {
		c.PublicKeyCallback = func(m ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) { return check.Authenticate(m, k) }
	}})
}

func sign(t *testing.T, ca ssh.Signer, pub ssh.PublicKey, from, to time.Duration) []byte {
	c := &ssh.Certificate{Key: pub, CertType: ssh.UserCert, KeyId: "me", ValidPrincipals: []string{"admin"},
		ValidAfter: uint64(time.Now().Add(from).Unix()), ValidBefore: uint64(time.Now().Add(to).Unix())}
	if err := c.SignCert(rand.Reader, ca); err != nil {
		t.Fatal(err)
	}
	return ssh.MarshalAuthorizedKey(c)
}

func TestCertificates(t *testing.T) {
	ca := testssh.NewKey(t)
	srv := certServer(t, ca.PublicKey())
	for _, kind := range []string{"ed25519", "rsa-3072"} {
		k, err := keys.Generate(kind)
		if err != nil {
			t.Fatal(err)
		}
		pub, _ := ssh.NewPublicKey(k.Public())
		dir := t.TempDir()
		p, other := filepath.Join(dir, "k"), filepath.Join(dir, "elsewhere.pub")
		if err := keys.Save(p, k, "", nil); err != nil {
			t.Fatal(err)
		}
		try := func(pr credentials.Profile) (*ui, error) {
			d, u := dialer(t, yes)
			c, err := d.SSH(ctxT(t), []Target{target(srv, &pr)}, "xterm", 80, 24)
			if err == nil {
				c.Close()
			}
			return u, err
		}
		if _, err := try(credentials.Profile{KeyPath: p}); err == nil {
			t.Fatal("the bare key was enough")
		}
		os.WriteFile(other, sign(t, ca, pub, -time.Hour, time.Hour), 0o600)
		if _, err := try(credentials.Profile{KeyPath: p, CertPath: other}); err != nil {
			t.Error(kind, "separate:", err)
		}
		os.Rename(other, p+"-cert.pub")
		if _, err := try(credentials.Profile{KeyPath: p}); err != nil {
			t.Error(kind, "beside:", err)
		}
		os.WriteFile(p+"-cert.pub", sign(t, ca, pub, -2*time.Hour, -time.Hour), 0o600)
		if u, err := try(credentials.Profile{KeyPath: p}); err == nil || !strings.Contains(strings.Join(u.notices, "\n"), "expired") {
			t.Error(kind, err, u.notices)
		}
	}
}

// The agent has the key; the certificate is a file, as some gateways do it.
func TestAgentAndCertificate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix socket")
	}
	dir, err := os.MkdirTemp("/tmp", "gt") // a socket path must be short
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	sock := filepath.Join(dir, "a")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	ring := agent.NewKeyring()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go agent.ServeAgent(ring, c)
		}
	}()
	k, _ := keys.Generate("rsa-3072")
	pub, _ := ssh.NewPublicKey(k.Public())
	ca := testssh.NewKey(t)
	line := sign(t, ca, pub, -time.Hour, time.Hour)
	if err := AddToAgent(context.Background(), sock, k, nil, "min", time.Hour); err != nil {
		t.Fatal(err)
	}
	if l, _ := ring.List(); len(l) != 1 || l[0].Comment != "min" {
		t.Error(l)
	}
	p := filepath.Join(dir, "c.pub")
	os.WriteFile(p, line, 0o600)
	srv := certServer(t, ca.PublicKey())
	d, u := dialer(t, yes)
	c, err := d.SSH(ctxT(t), []Target{target(srv, &credentials.Profile{AgentSocket: sock, CertPath: p})}, "xterm", 80, 24)
	if err != nil {
		t.Fatal(err, u.notices)
	}
	c.Close()
	ring.RemoveAll()
	if _, err := d.SSH(ctxT(t), []Target{target(srv, &credentials.Profile{AgentSocket: sock, CertPath: p})}, "xterm", 80, 24); err == nil || !strings.Contains(strings.Join(u.notices, "\n"), "neither in the key file") {
		t.Error(err, u.notices)
	}
	cert, _ := keys.Certificate(p)
	if err := AddToAgent(context.Background(), sock, k, cert, "min", 0); err != nil {
		t.Error(err)
	}
	if l, _ := ring.List(); len(l) != 2 {
		t.Error(l)
	}
	if AddToAgent(context.Background(), filepath.Join(dir, "none"), k, nil, "", 0) == nil {
		t.Error("no agent, no error")
	}
}

func TestRememberedPassword(t *testing.T) {
	for _, o := range []testssh.Options{{Password: "right"}, {Interactive: map[string]string{"Password: ": "right"}}} {
		srv := testssh.Start(t, o)
		answer, remember := "wrong", true
		d, u := dialer(t, func(q Question) Answer {
			if q.Kind != "auth" {
				return Answer{OK: true}
			}
			if !q.Remember {
				t.Error("no offer to remember")
			}
			a := Answer{OK: true, Values: []string{answer}, Remember: remember}
			answer = "right"
			return a
		})
		d.Memory = &credentials.Memory{}
		tg := []Target{target(srv, nil)}
		login := func() int {
			t.Helper()
			before := len(u.asked)
			c, err := d.SSH(ctxT(t), tg, "xterm", 80, 24)
			if err != nil {
				t.Fatal(err)
			}
			c.Close()
			n := 0
			for _, q := range u.asked[before:] {
				if q.Kind == "auth" {
					n++
				}
			}
			return n
		}
		if n := login(); n != 2 { // a wrong one, then the right one
			t.Error(n)
		}
		if n := login(); n != 0 {
			t.Error("asked again", n)
		}
		what := "password\x00admin\x00" + srv.Addr
		d.Memory.Put(what, "old", d.Memory.Generation()) // changed on the server
		if n := login(); n != 1 {
			t.Error(n)
		}
		if v, _ := d.Memory.Get(what); v != "right" {
			t.Error("not replaced")
		}
		d.Memory.Clear()
		remember = false
		if a, b := login(), login(); a != 1 || b != 1 {
			t.Error("remembered without being asked to", a, b)
		}
		tg[0].Username = "other"
		remember = true
		if login() != 1 {
			t.Error("used for another user")
		}
	}
}

func TestRememberedPassphrase(t *testing.T) {
	k, _ := keys.Generate("ed25519")
	pub, _ := ssh.NewPublicKey(k.Public())
	srv := testssh.Start(t, testssh.Options{Authorized: pub})
	b, err := ssh.MarshalPrivateKeyWithPassphrase(k, "", []byte("ord"))
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "k")
	os.WriteFile(p, pem.EncodeToMemory(b), 0o600)
	d, u := dialer(t, func(q Question) Answer { return Answer{OK: true, Values: []string{"ord"}, Remember: true} })
	d.Memory = &credentials.Memory{}
	for range 2 {
		c, err := d.SSH(ctxT(t), []Target{target(srv, &credentials.Profile{KeyPath: p})}, "xterm", 80, 24)
		if err != nil {
			t.Fatal(err)
		}
		c.Close()
	}
	if len(u.asked) != 2 || !u.asked[1].Remember { // the host key and one passphrase
		t.Errorf("%+v", u.asked)
	}
}
