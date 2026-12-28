package keys

import (
	"bytes"
	"context"
	"crypto"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/testssh"
	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/ssh"
)

// writePPK follows appendix C of the PuTTY manual. PuTTY itself has not made
// any of these files.
func writePPK(t *testing.T, k crypto.Signer, version int, kdf, comment string, pass []byte) string {
	s, err := ssh.NewSignerFromSigner(k)
	if err != nil {
		t.Fatal(err)
	}
	pub, alg := s.PublicKey().Marshal(), s.PublicKey().Type()
	var priv []byte
	switch k := k.(type) {
	case *rsa.PrivateKey:
		priv = ssh.Marshal(struct{ D, P, Q, I *big.Int }{k.D, k.Primes[0], k.Primes[1], k.Precomputed.Qinv})
	case *ecdsa.PrivateKey:
		b, _ := k.Bytes()
		priv = ssh.Marshal(struct{ D *big.Int }{new(big.Int).SetBytes(b)})
	case ed25519.PrivateKey:
		priv = ssh.Marshal(struct{ D []byte }{bytes.TrimRight(k.Seed(), "\x00")})
	}
	enc, derive := "none", ""
	var key, iv, macKey []byte
	if pass != nil {
		enc = "aes256-cbc"
		pad := make([]byte, (16-len(priv)%16)%16)
		rand.Read(pad)
		priv = append(priv, pad...)
	}
	newHash := sha256.New
	if version == 3 && pass != nil {
		salt := []byte("0123456789abcdef")
		f := argon2.IDKey
		if kdf == "Argon2i" {
			f = argon2.Key
		}
		m := f(pass, salt, 2, 64, 1, 80)
		key, iv, macKey = m[:32], m[32:48], m[48:]
		derive = fmt.Sprintf("Key-Derivation: %s\nArgon2-Memory: 64\nArgon2-Passes: 2\nArgon2-Parallelism: 1\nArgon2-Salt: %x\n", kdf, salt)
	} else if version == 2 {
		newHash = sha1.New
		a, b := sha1.Sum(append([]byte{0, 0, 0, 0}, pass...)), sha1.Sum(append([]byte{0, 0, 0, 1}, pass...))
		key, iv = append(a[:], b[:12]...), make([]byte, 16)
		m := sha1.Sum(append([]byte("putty-private-key-file-mac-key"), pass...))
		macKey = m[:]
	}
	mac := hmac.New(newHash, macKey)
	for _, f := range [][]byte{[]byte(alg), []byte(enc), []byte(comment), pub, priv} {
		mac.Write(binary.BigEndian.AppendUint32(nil, uint32(len(f))))
		mac.Write(f)
	}
	if pass != nil {
		c, _ := aes.NewCipher(key)
		cipher.NewCBCEncrypter(c, iv).CryptBlocks(priv, priv)
	}
	lines := func(b []byte) string {
		var out []string
		for l := range slices.Chunk([]byte(base64.StdEncoding.EncodeToString(b)), 64) {
			out = append(out, string(l))
		}
		return fmt.Sprintf("%d\n%s\n", len(out), strings.Join(out, "\n"))
	}
	return fmt.Sprintf("PuTTY-User-Key-File-%d: %s\nEncryption: %s\nComment: %s\nPublic-Lines: %s%sPrivate-Lines: %sPrivate-MAC: %x\n",
		version, alg, enc, comment, lines(pub), derive, lines(priv), mac.Sum(nil))
}

func made(t *testing.T) []crypto.Signer {
	var out []crypto.Signer
	for _, k := range Kinds[:3] {
		s, err := Generate(k)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	for _, c := range []elliptic.Curve{elliptic.P384(), elliptic.P521()} {
		s, _ := ecdsa.GenerateKey(c, rand.Reader)
		out = append(out, s)
	}
	seed := bytes.Repeat([]byte{7}, 32)
	seed[31], seed[30] = 0, 0 // stored shorter
	return append(out, ed25519.NewKeyFromSeed(seed))
}

func TestPuTTYKeys(t *testing.T) {
	for _, k := range made(t) {
		for _, v := range []struct {
			version int
			kdf     string
			pass    []byte
		}{{2, "", nil}, {2, "", []byte("hemmelig æ")}, {3, "", nil}, {3, "Argon2id", []byte("hemmelig æ")}, {3, "Argon2i", []byte("x")}} {
			text := writePPK(t, k, v.version, v.kdf, "core sw", v.pass)
			b := []byte(strings.ReplaceAll(text, "\n", "\r\n")) // as on Windows
			if v.pass != nil {
				var missing *ssh.PassphraseMissingError
				if _, err := Parse(b, nil); !errors.As(err, &missing) || missing.PublicKey == nil {
					t.Fatal(err)
				}
				if _, err := Parse(b, []byte("no")); err != x509.IncorrectPasswordError {
					t.Fatal(err)
				}
			}
			got, err := Parse(b, v.pass)
			if err != nil {
				t.Fatalf("%T %+v: %v", k, v, err)
			}
			if !got.Public().(interface{ Equal(crypto.PublicKey) bool }).Equal(k.Public()) {
				t.Error("another key")
			}
			// Nothing in the file can be changed without being noticed.
			if _, err := Parse([]byte(strings.Replace(text, "Comment: core", "Comment: Core", 1)), v.pass); err == nil {
				t.Error("a changed file was accepted")
			}
		}
	}
}

func TestDamagedPuTTYKeys(t *testing.T) {
	_, k, _ := ed25519.GenerateKey(rand.Reader)
	text := writePPK(t, k, 3, "Argon2id", "x", []byte("p"))
	for _, r := range [][2]string{{"Memory: 64", "Memory: 999999999"}, {"Passes: 2", "Passes: 4097"}, {"Passes: 2", "Passes: 0"}, {"Parallelism: 1", "Parallelism: 256"},
		{"Key-File-3", "Key-File-4"}, {"aes256-cbc", "rot13"}, {"Private-Lines: 1", "Private-Lines: 99"}, {"Private-Lines: 1", "Private-Lines: -1"}, {"Argon2id", "Argon2d"}, {"Private-MAC: ", "Private-MAC: zz"}} {
		from := time.Now()
		x := strings.Replace(text, r[0], r[1], 1)
		if x == text {
			t.Fatal(r)
		}
		if _, err := Parse([]byte(x), []byte("p")); err == nil || time.Since(from) > 2*time.Second*testssh.Slow {
			t.Error(r, err, time.Since(from))
		}
	}
	for i := range len(text) {
		Parse([]byte(text[:i]), []byte("p")) // must not panic
	}
}

func FuzzPuTTY(f *testing.F) {
	f.Add([]byte("PuTTY-User-Key-File-3: ssh-ed25519\nEncryption: none\nComment: x\nPublic-Lines: 1\nAAAA\nPrivate-Lines: 1\nAAAA\nPrivate-MAC: 00\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		if x, err := readPPK(b); err == nil && x.enc == "none" {
			x.open(nil)
			x.key(x.priv)
		}
	})
}

func keygen(t *testing.T, args ...string) string {
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("no ssh-keygen")
	}
	out, err := exec.Command("ssh-keygen", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %v %s", args, err, out)
	}
	return string(out)
}

func TestSaveAgainstOpenSSH(t *testing.T) {
	dir := t.TempDir()
	for i, k := range made(t) {
		for _, pass := range []string{"", "to ord"} {
			p := filepath.Join(dir, fmt.Sprintf("k%d%d", i, len(pass)))
			if err := Save(p, k, "mig\n@her", []byte(pass)); err != nil {
				t.Fatal(err)
			}
			if err := Save(p, k, "", nil); err == nil || !strings.Contains(err.Error(), "already exists") {
				t.Error("replaced a key", err)
			}
			if s, _ := os.Stat(p); runtime.GOOS != "windows" && s.Mode().Perm() != 0o600 {
				t.Error(s.Mode())
			}
			x, err := Look(p)
			if err != nil || x.Encrypted != (pass != "") || x.Comment != "mig@her" {
				t.Fatal(x, err)
			}
			pub, _ := os.ReadFile(p + ".pub")
			if got := keygen(t, "-y", "-P", pass, "-f", p); strings.Fields(got)[1] != strings.Fields(string(pub))[1] || x.Public != strings.TrimSpace(string(pub)) {
				t.Error(got, string(pub))
			}
			if !strings.Contains(keygen(t, "-l", "-f", p+".pub"), x.Fingerprint) {
				t.Error(x.Fingerprint)
			}
		}
	}
	// The public key file is in the way, so no half pair is left.
	p := filepath.Join(dir, "half")
	os.WriteFile(p+".pub", []byte("x"), 0o600)
	if Save(p, made(t)[0], "", nil) == nil {
		t.Error("replaced a public key")
	}
	if _, err := os.Stat(p); err == nil {
		t.Error("left a key without its public key")
	}
}

func TestReadOpenSSHKeysAndCertificates(t *testing.T) {
	dir := t.TempDir()
	ca, k := filepath.Join(dir, "ca"), filepath.Join(dir, "k")
	keygen(t, "-q", "-t", "ed25519", "-N", "", "-f", ca)
	keygen(t, "-q", "-t", "rsa", "-b", "2048", "-m", "PEM", "-N", "et ord", "-C", "c1", "-f", k)
	keygen(t, "-q", "-s", ca, "-I", "patrol", "-n", "admin,noc", "-V", "-1h:+1h", k+".pub")
	x, err := Look(k)
	if err != nil || !x.Encrypted || x.Type != "RSA 2048" || !strings.HasPrefix(x.Cert, "patrol (admin, noc), until 20") {
		t.Fatalf("%+v %v", x, err)
	}
	b, _ := Read(k)
	if _, err := Parse(b, []byte("et ord")); err != nil {
		t.Error(err)
	}
	c, err := Certificate(CertFor(k))
	if err != nil || Expired(c, time.Now()) || !Expired(c, time.Now().Add(2*time.Hour)) || !Expired(c, time.Now().Add(-2*time.Hour)) {
		t.Error(err)
	}
	if _, err := Certificate(k + ".pub"); err == nil {
		t.Error("a plain key passed as a certificate")
	}
	keygen(t, "-q", "-s", ca, "-h", "-I", "host", ca+".pub")
	if _, err := Certificate(ca + "-cert.pub"); err == nil {
		t.Error("a host certificate was accepted")
	}
	// A public key that belongs to another key is not shown as this one's.
	k2 := filepath.Join(dir, "k2")
	keygen(t, "-q", "-t", "ed25519", "-N", "", "-f", k2)
	os.Rename(ca+".pub", k2+".pub")
	if x, err := Look(k2); err != nil || strings.Contains(keygen(t, "-l", "-f", k2+".pub"), x.Fingerprint) {
		t.Error(x, err)
	}
	if _, err := Look(k + ".pub"); err == nil {
		t.Error("a public key passed as a private one")
	}
}

func TestInstall(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the server's shell is run here")
	}
	home := t.TempDir()
	broken := false
	srv := testssh.Start(t, testssh.Options{Config: func(c *ssh.ServerConfig) { c.NoClientAuth = true }, Exec: func(cmd string, c ssh.Channel) uint32 {
		if broken {
			return 0 // equipment that says yes to everything
		}
		x := exec.Command("/bin/sh", "-c", cmd)
		x.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin"}
		in, _ := x.StdinPipe()
		x.Stdout, x.Stderr = c, c.Stderr()
		go func() {
			b := make([]byte, 4096)
			for {
				n, err := c.Read(b)
				in.Write(b[:n])
				if err != nil {
					in.Close()
					return
				}
			}
		}()
		if x.Run() != nil {
			return 1
		}
		return 0
	}})
	cl, err := ssh.Dial("tcp", srv.Addr, &ssh.ClientConfig{User: "a", HostKeyCallback: ssh.FixedHostKey(srv.Key.PublicKey())})
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	pub := func(k crypto.Signer) ssh.PublicKey { p, _ := ssh.NewPublicKey(k.Public()); return p }
	all := made(t)
	one, two := Line(pub(all[0]), "it's $(touch pwned) `x`"), Line(pub(all[1]), "")
	ctx := context.Background()
	file := filepath.Join(home, ".ssh", "authorized_keys")
	for i, want := range []bool{true, false} {
		if ok, err := Install(ctx, cl, one, 10*time.Second); err != nil || ok != want {
			t.Fatal(i, ok, err)
		}
	}
	if s, err := os.Stat(file); err != nil || s.Mode().Perm() != 0o600 {
		t.Error(err, s.Mode())
	}
	// An old file whose last line has no end, and the same key with a limit.
	old := "# mine\ncommand=\"date\" " + two + "\n" + one
	os.WriteFile(file, []byte(old), 0o600)
	if ok, err := Install(ctx, cl, two, 10*time.Second); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if b, _ := os.ReadFile(file); string(b) != old+"\n"+two+"\n" {
		t.Errorf("%s", b)
	}
	if _, err := os.Stat(filepath.Join(home, "pwned")); err == nil {
		t.Error("the comment was run")
	}
	if _, err := Install(ctx, cl, one+"\n"+two, 10*time.Second); err == nil {
		t.Error("two lines accepted")
	}
	os.RemoveAll(filepath.Join(home, ".ssh"))
	os.WriteFile(filepath.Join(home, ".ssh"), nil, 0o600)
	if _, err := Install(ctx, cl, one, 10*time.Second); err == nil || !strings.Contains(err.Error(), "could not run") {
		t.Error(err)
	}
	broken = true
	if _, err := Install(ctx, cl, one, 10*time.Second); err == nil || !strings.Contains(err.Error(), "did not keep") {
		t.Error(err)
	}
}
