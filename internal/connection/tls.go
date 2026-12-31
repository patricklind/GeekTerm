package connection

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"

	"github.com/geekterm/geekterm/internal/security"
	"golang.org/x/crypto/ssh"
)

// roots is what certificates are checked against; nil is what the operating
// system trusts. Tests set it.
var roots *x509.CertPool

// secure puts TLS on a connection. Nothing is sent before the certificate is
// accepted: because an authority that this computer trusts has signed it for
// this name, or because the user has accepted its key, as with SSH.
func (d *Dialer) secure(ctx context.Context, nc net.Conn, t *Target) (net.Conn, error) {
	host, _, _ := strings.Cut(t.Host, "%")
	cfg := &tls.Config{
		ServerName: host,
		MinVersion: tls.VersionTLS12,
		// The check is made below, where the user can be asked.
		InsecureSkipVerify: true,
	}
	if t.LegacyAlgorithms {
		cfg.MinVersion = tls.VersionTLS10
		for _, s := range append(tls.CipherSuites(), tls.InsecureCipherSuites()...) {
			cfg.CipherSuites = append(cfg.CipherSuites, s.ID)
		}
	}
	limit, stop := context.WithTimeout(ctx, t.timeout())
	defer stop()
	c := tls.Client(nc, cfg)
	if err := c.HandshakeContext(limit); err != nil {
		nc.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if limit.Err() != nil {
			err = errTimeout
		}
		if errors.As(err, new(tls.RecordHeaderError)) {
			return nil, reason{t.addr() + " does not use TLS on this port; check the port, or choose Telnet", err}
		}
		if !t.LegacyAlgorithms && strings.Contains(err.Error(), "protocol version") {
			err = reason{"the equipment only has an old TLS version; if it cannot be updated, choose Advanced > Allow old TLS versions in the session", err}
		}
		return nil, fmt.Errorf("TLS to %s: %w", t.addr(), err)
	}
	if err := d.certificate(ctx, t, c.ConnectionState().PeerCertificates); err != nil {
		nc.Close()
		return nil, err
	}
	return &tlsConn{c}, nil
}

func (d *Dialer) certificate(ctx context.Context, t *Target, chain []*x509.Certificate) error {
	if len(chain) == 0 {
		return errors.New("the server showed no certificate")
	}
	leaf, addr := chain[0], t.addr()
	key, err := ssh.NewPublicKey(leaf.PublicKey)
	if err != nil {
		return fmt.Errorf("the certificate of %s has a key of a kind that cannot be checked: %w", addr, err)
	}
	between := x509.NewCertPool()
	for _, c := range chain[1:] {
		between.AddCert(c)
	}
	host, _, _ := strings.Cut(t.Host, "%")
	_, why := leaf.Verify(x509.VerifyOptions{DNSName: host, Roots: roots, Intermediates: between})
	text := ""
	if why != nil {
		text = distrust(why, leaf, time.Now())
	} else if v, _, err := d.HostKeys.Check(addr, key); err != nil {
		return err
	} else if v == security.Unknown {
		return nil // one that is revoked, or not the one the user accepted, goes on
	}
	sum := sha256.Sum256(leaf.Raw)
	// The limit has no use here: the user may take the time it needs.
	w := &watchdog{timer: time.NewTimer(time.Hour), limit: time.Hour}
	defer w.timer.Stop()
	return d.verify(ctx, addr, key, w, &Certificate{
		Subject: leaf.Subject.String(), Issuer: leaf.Issuer.String(), Until: leaf.NotAfter.Format("2006-01-02"),
		SHA256: strings.ToUpper(hex.EncodeToString(sum[:])), Why: text,
	})
}

// distrust says in plain words why this computer does not trust a certificate.
func distrust(err error, leaf *x509.Certificate, now time.Time) string {
	var invalid x509.CertificateInvalidError
	switch {
	case errors.As(err, &invalid) && invalid.Reason == x509.Expired && now.Before(leaf.NotBefore):
		return "it is not valid yet; check the clock of this computer"
	case errors.As(err, &invalid) && invalid.Reason == x509.Expired:
		return "it has expired"
	case errors.As(err, new(x509.HostnameError)):
		return "it was made for another name"
	case errors.As(err, new(x509.UnknownAuthorityError)):
		return "nobody that this computer trusts has signed it, which is common for network equipment"
	}
	return err.Error()
}

// Certificate is what the user sees of one that this computer does not trust.
type Certificate struct {
	Subject string `json:"subject"`
	Issuer  string `json:"issuer"`
	Until   string `json:"until"`
	SHA256  string `json:"sha256"`
	Why     string `json:"why"`
}

// tlsConn takes a connection that is closed without a goodbye as ended, as many
// devices do that. What is shown in a terminal has no end that could be missed.
type tlsConn struct{ *tls.Conn }

func (c *tlsConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if errors.Is(err, io.ErrUnexpectedEOF) {
		err = io.EOF
	}
	return n, err
}
