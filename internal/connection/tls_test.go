package connection

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"io"
	"math/big"
	"net"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/testssh"
	"golang.org/x/crypto/ssh"
)

func certificate(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	c := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "old switch"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}}
	der, err := x509.CreateCertificate(rand.Reader, c, c, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, _ := x509.ParseCertificate(der)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}
}

func TestTelnetTLS(t *testing.T) {
	cert, other := certificate(t), certificate(t)
	var now atomic.Pointer[tls.Config]
	use := func(c tls.Certificate, newest uint16) {
		now.Store(&tls.Config{Certificates: []tls.Certificate{c}, MinVersion: tls.VersionTLS10, MaxVersion: newest})
	}
	use(cert, tls.VersionTLS13)
	early := make(chan int, 10)
	tg := listen(t, func(c net.Conn) {
		s := tls.Server(c, now.Load())
		b := make([]byte, 10)
		if s.Handshake() != nil {
			return
		}
		s.Write([]byte{iac, do, optTType})
		n, _ := s.Read(b)
		early <- n
		if n > 0 {
			s.Write([]byte("login: "))
			// Closed as many devices do it, without telling TLS.
		}
	})
	answer := Answer{OK: true}
	d, u := dialer(t, func(Question) Answer { return answer })
	connect := func() (string, error) {
		t.Helper()
		c, err := d.Plain(ctxT(t), nil, tg, TelnetTLS, "xterm", 80, 24)
		if err != nil {
			return "", err
		}
		defer c.Close()
		b, err := io.ReadAll(c)
		if err != nil {
			t.Error(err)
		}
		if w := c.Wait(); w == Lost {
			t.Error(w)
		}
		<-early
		return string(b), nil
	}
	questions := func(want ...string) {
		t.Helper()
		u.mu.Lock()
		defer u.mu.Unlock()
		var got []string
		for _, q := range u.asked {
			got = append(got, q.Kind)
		}
		if strings.Join(got, " ") != strings.Join(want, " ") {
			t.Errorf("asked %q, want %q", got, want)
		}
	}

	answer.OK = false
	if _, err := connect(); err == nil {
		t.Error("connected although the user said no")
	}
	if n := <-early; n != 0 {
		t.Error("something was sent before the certificate was accepted")
	}
	questions("hostkey")
	if c := u.asked[0].Certificate; c == nil || c.Subject != "CN=old switch" || len(c.SHA256) != 64 || c.Why == "" {
		t.Errorf("%+v", c)
	}
	answer.OK = true
	if s, err := connect(); err != nil || s != "login: " {
		t.Error(s, err)
	}
	if _, err := connect(); err != nil { // remembered
		t.Error(err)
	}
	questions("hostkey", "hostkey")
	if len(u.notices) == 0 || strings.Contains(strings.Join(u.notices, "\n"), "not encrypted") {
		t.Error(u.notices)
	}

	// Another key is never accepted by a click, also when it is signed by someone trusted.
	use(other, tls.VersionTLS13)
	roots = x509.NewCertPool()
	roots.AddCert(cert.Leaf)
	roots.AddCert(other.Leaf)
	t.Cleanup(func() { roots = nil })
	if _, err := connect(); err == nil {
		t.Error("a changed key was accepted")
	}
	<-early
	questions("hostkey", "hostkey", "hostkey-changed")

	// A server that is new, and signed by someone trusted, needs no question.
	path := d.HostKeys.Path
	d.HostKeys.Path += "2"
	if _, err := connect(); err != nil {
		t.Error(err)
	}
	questions("hostkey", "hostkey", "hostkey-changed")
	key, _ := ssh.NewPublicKey(other.Leaf.PublicKey)
	os.WriteFile(d.HostKeys.Path, append([]byte("@revoked * "), ssh.MarshalAuthorizedKey(key)...), 0o600)
	if _, err := connect(); err == nil || !strings.Contains(err.Error(), "revoked") {
		t.Error(err)
	}
	<-early
	d.HostKeys.Path = path

	use(cert, tls.VersionTLS11)
	if _, err := connect(); err == nil || !strings.HasPrefix(err.Error(), "TLS to 127.0.0.1:") {
		t.Error("an old version was used without permission", err)
	}
	tg.LegacyAlgorithms = true
	if s, err := connect(); err != nil || s != "login: " {
		t.Error(s, err)
	}
}

// What answers with something else than TLS, or with nothing, ends in time.
func TestTelnetTLSRefused(t *testing.T) {
	d, u := dialer(t, yes)
	tg := listen(t, func(c net.Conn) { c.Write([]byte("login: ")); io.Copy(io.Discard, c) })
	if _, err := d.Plain(ctxT(t), nil, tg, TelnetTLS, "xterm", 80, 24); err == nil {
		t.Error("connected")
	}
	quietly := listen(t, func(c net.Conn) { io.Copy(io.Discard, c) })
	quietly.TimeoutSec = 1
	from := time.Now()
	if _, err := d.Plain(ctxT(t), nil, quietly, TelnetTLS, "xterm", 80, 24); err == nil || !strings.Contains(err.Error(), "in time") || time.Since(from) > 4*time.Second {
		t.Error(err, time.Since(from))
	}
	if len(u.asked) > 0 {
		t.Error(u.asked)
	}
}

func TestTelnetTLSThroughAJumpHost(t *testing.T) {
	cert := certificate(t)
	tg := listen(t, func(c net.Conn) {
		s := tls.Server(c, &tls.Config{Certificates: []tls.Certificate{cert}})
		s.Write([]byte("inside"))
		s.Close()
	})
	srv := testssh.Start(t, testssh.Options{Password: "pw"})
	d := passwordDialer(t)
	c, err := d.Plain(ctxT(t), []Target{{Host: srv.Host, Port: srv.Port, Username: "a", TimeoutSec: 5}}, tg, TelnetTLS, "xterm", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if b, err := io.ReadAll(c); err != nil || !bytes.Equal(b, []byte("inside")) {
		t.Errorf("%q %v", b, err)
	}
}
