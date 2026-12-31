// Package keys reads, makes and installs SSH keys.
package keys

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"golang.org/x/crypto/ssh"
)

// maxFile is far more than any key needs.
const maxFile = 256 << 10

// Read reads a key file. The caller should clear the result.
func Read(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if i, err := f.Stat(); err != nil {
		return nil, err
	} else if !i.Mode().IsRegular() || i.Size() > maxFile {
		return nil, errors.New("this is not a key file")
	}
	return io.ReadAll(io.LimitReader(f, maxFile))
}

// Parse returns the private key in an OpenSSH, PEM or PuTTY file. Without a
// passphrase it fails with *ssh.PassphraseMissingError if one is needed.
func Parse(b, pass []byte) (crypto.Signer, error) {
	var k any
	var err error
	if isPPK(b) {
		x, e := readPPK(b)
		if e != nil {
			return nil, e
		}
		if x.enc != "none" && pass == nil {
			pub, _ := ssh.ParsePublicKey(x.pub)
			return nil, &ssh.PassphraseMissingError{PublicKey: pub}
		}
		k, err = x.open(pass)
	} else if k, err = ssh.ParseRawPrivateKey(b); pass != nil {
		var missing *ssh.PassphraseMissingError
		if errors.As(err, &missing) {
			k, err = ssh.ParseRawPrivateKeyWithPassphrase(b, pass)
		}
	}
	if err != nil {
		return nil, err
	}
	if p, ok := k.(*ed25519.PrivateKey); ok {
		return *p, nil
	}
	switch s := k.(type) {
	case *rsa.PrivateKey:
		return s, nil
	case *ecdsa.PrivateKey:
		return s, nil
	case ed25519.PrivateKey:
		return s, nil
	}
	return nil, errors.New("keys of this type are not supported")
}

// Info is what may be shown of a key.
type Info struct {
	ID          string `json:"id"`
	Path        string `json:"path"`
	Type        string `json:"type"`
	Fingerprint string `json:"fingerprint"`
	Comment     string `json:"comment"`
	Public      string `json:"public"` // a line for authorized_keys
	Encrypted   bool   `json:"encrypted"`
	PuTTY       bool   `json:"putty"`
	Cert        string `json:"cert"` // about the certificate beside it
}

// Look describes a private key file without opening it.
func Look(path string) (*Info, error) {
	b, err := Read(path)
	if err != nil {
		return nil, err
	}
	defer clear(b)
	if !isPPK(b) && !bytes.Contains(b, []byte("-----BEGIN ")) {
		return nil, errors.New("this is not a private key")
	}
	x := &Info{Path: path, PuTTY: isPPK(b)}
	var pub ssh.PublicKey
	k, err := Parse(b, nil)
	var missing *ssh.PassphraseMissingError
	switch {
	case errors.As(err, &missing):
		x.Encrypted, pub = true, missing.PublicKey
	case err != nil:
		return nil, err
	default:
		if pub, err = ssh.NewPublicKey(k.Public()); err != nil {
			return nil, err
		}
	}
	if x.PuTTY {
		p, _ := readPPK(b)
		x.Comment = p.comment
	} else if line, err := Read(path + ".pub"); err == nil {
		// Only believed when it cannot be checked: older encrypted files do not
		// tell their public key.
		if p, c, _, _, err := ssh.ParseAuthorizedKey(line); err == nil && (pub == nil || bytes.Equal(p.Marshal(), pub.Marshal())) {
			pub, x.Comment = p, c
		}
	}
	if pub == nil {
		x.Type = "?"
		return x, nil
	}
	x.Comment = clean(x.Comment)
	x.Type, x.Fingerprint, x.Public = Name(pub), ssh.FingerprintSHA256(pub), Line(pub, x.Comment)
	if c, err := Certificate(CertFor(path)); err == nil && bytes.Equal(c.Key.Marshal(), pub.Marshal()) {
		x.Cert = CertText(c, time.Now())
	}
	return x, nil
}

// clean keeps a comment on one line.
func clean(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) || r == unicode.ReplacementChar {
			return -1
		}
		return r
	}, s))
}

// Line is a public key as authorized_keys has it.
func Line(p ssh.PublicKey, comment string) string {
	return strings.TrimSpace(strings.TrimSpace(string(ssh.MarshalAuthorizedKey(p))) + " " + clean(comment))
}

// Name is a type for people.
func Name(p ssh.PublicKey) string {
	if c, ok := p.(ssh.CryptoPublicKey); ok {
		switch k := c.CryptoPublicKey().(type) {
		case *rsa.PublicKey:
			return fmt.Sprintf("RSA %d", k.N.BitLen())
		case *ecdsa.PublicKey:
			return fmt.Sprintf("ECDSA %d", k.Curve.Params().BitSize)
		case ed25519.PublicKey:
			return "Ed25519"
		}
	}
	return p.Type()
}

// Kinds are the keys that can be made.
var Kinds = []string{"ed25519", "ecdsa-256", "rsa-3072", "rsa-4096"}

func Generate(kind string) (crypto.Signer, error) {
	switch kind {
	case "ed25519":
		_, k, err := ed25519.GenerateKey(rand.Reader)
		return k, err
	case "ecdsa-256":
		return ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	case "rsa-3072":
		return rsa.GenerateKey(rand.Reader, 3072)
	case "rsa-4096":
		return rsa.GenerateKey(rand.Reader, 4096)
	}
	return nil, errors.New("unknown type of key")
}

// Save writes the key in OpenSSH's format, and the public key beside it. It
// never replaces a file: a lost key cannot be made again.
func Save(path string, k crypto.Signer, comment string, pass []byte) error {
	comment = clean(comment)
	var p *pem.Block
	var err error
	if len(pass) > 0 {
		p, err = ssh.MarshalPrivateKeyWithPassphrase(k, comment, pass)
	} else {
		p, err = ssh.MarshalPrivateKey(k, comment)
	}
	if err != nil {
		return err
	}
	defer clear(p.Bytes)
	pub, err := ssh.NewPublicKey(k.Public())
	if err != nil {
		return err
	}
	if _, err := os.Lstat(path + ".pub"); err == nil {
		return fmt.Errorf("%s already exists; choose another name", filepath.Base(path+".pub"))
	}
	b := pem.EncodeToMemory(p)
	defer clear(b)
	if err := create(path, b, 0o600); err != nil {
		return err
	}
	if err := create(path+".pub", []byte(Line(pub, comment)+"\n"), 0o644); err != nil {
		os.Remove(path) // made above
		return err
	}
	return nil
}

func create(path string, b []byte, mode os.FileMode) error {
	open := os.OpenFile
	if mode&0o077 == 0 {
		open = createPrivate
	}
	f, err := open(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("%s already exists; choose another name", filepath.Base(path))
	}
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		os.Remove(path)
	}
	return err
}

// CertFor is where OpenSSH looks for the certificate of a key.
func CertFor(path string) string {
	if strings.EqualFold(filepath.Ext(path), ".ppk") {
		path = path[:len(path)-4]
	}
	return path + "-cert.pub"
}

// Certificate reads an OpenSSH user certificate.
func Certificate(path string) (*ssh.Certificate, error) {
	b, err := Read(path)
	if err != nil {
		return nil, err
	}
	p, _, _, _, err := ssh.ParseAuthorizedKey(b)
	if err != nil {
		return nil, errors.New("this is not an OpenSSH certificate")
	}
	c, ok := p.(*ssh.Certificate)
	if !ok || c.CertType != ssh.UserCert {
		return nil, errors.New("this is not an OpenSSH user certificate")
	}
	return c, nil
}

// Expired tells whether a certificate can be used at a time.
func Expired(c *ssh.Certificate, at time.Time) bool {
	n := uint64(at.Unix())
	return n < c.ValidAfter || c.ValidBefore != ssh.CertTimeInfinity && n >= c.ValidBefore
}

// CertText is a short description: who it is for and until when.
func CertText(c *ssh.Certificate, now time.Time) string {
	s := clean(c.KeyId)
	if p := clean(strings.Join(c.ValidPrincipals, ", ")); p != "" {
		s += " (" + p + ")"
	}
	switch {
	case uint64(now.Unix()) < c.ValidAfter:
		s += ", not valid yet"
	case Expired(c, now):
		s += ", expired " + time.Unix(int64(c.ValidBefore), 0).Format("2006-01-02 15:04")
	case c.ValidBefore != ssh.CertTimeInfinity:
		s += ", until " + time.Unix(int64(c.ValidBefore), 0).Format("2006-01-02 15:04")
	}
	return s
}
