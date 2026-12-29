package keys

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"math/big"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/ssh"
)

var errPPK = errors.New("the PuTTY key file is damaged or not supported")

// ppk is a PuTTY key file, version 2 or 3. The format is described in
// appendix C of the PuTTY manual.
type ppk struct {
	version        int
	alg, enc       string
	comment        string
	kdf            string
	mem            uint32
	passes         uint32
	par            uint8
	salt           []byte
	pub, priv, mac []byte
}

func isPPK(b []byte) bool { return bytes.HasPrefix(b, []byte("PuTTY-User-Key-File-")) }

func readPPK(b []byte) (*ppk, error) {
	text := strings.ReplaceAll(strings.ReplaceAll(string(b), "\r\n", "\n"), "\r", "\n")
	lines := strings.Split(text, "\n")
	next := func(name string) (string, bool) {
		if len(lines) == 0 {
			return "", false
		}
		v, ok := strings.CutPrefix(lines[0], name+": ")
		if ok {
			lines = lines[1:]
		}
		return v, ok
	}
	number := func(name string, limit int) (int, bool) {
		v, _ := next(name)
		n, err := strconv.Atoi(v)
		return n, err == nil && n > 0 && n <= limit
	}
	number32 := func(name string, limit uint32) (uint32, bool) {
		v, _ := next(name)
		n, err := strconv.ParseUint(v, 10, 32)
		if err != nil || n == 0 || n > uint64(limit) {
			return 0, false
		}
		return uint32(n), true
	}
	number8 := func(name string, limit uint8) (uint8, bool) {
		v, _ := next(name)
		n, err := strconv.ParseUint(v, 10, 8)
		if err != nil || n == 0 || n > uint64(limit) {
			return 0, false
		}
		return uint8(n), true
	}
	blob := func(name string) ([]byte, bool) {
		n, ok := number(name, 1000)
		if !ok || n > len(lines) {
			return nil, false
		}
		v, err := base64.StdEncoding.DecodeString(strings.Join(lines[:n], ""))
		lines = lines[n:]
		return v, err == nil
	}
	x := &ppk{}
	var ok [6]bool
	if x.alg, ok[0] = next("PuTTY-User-Key-File-3"); ok[0] {
		x.version = 3
	} else if x.alg, ok[0] = next("PuTTY-User-Key-File-2"); ok[0] {
		x.version = 2
	} else {
		return nil, errPPK
	}
	x.enc, ok[1] = next("Encryption")
	x.comment, ok[2] = next("Comment")
	x.pub, ok[3] = blob("Public-Lines")
	if x.enc != "none" && x.enc != "aes256-cbc" {
		return nil, errPPK
	}
	if x.version == 3 && x.enc != "none" {
		x.kdf, _ = next("Key-Derivation")
		var a, b, c bool
		// The file decides how much work this is, so there must be a limit.
		x.mem, a = number32("Argon2-Memory", 1<<20)
		x.passes, b = number32("Argon2-Passes", 1<<12)
		x.par, c = number8("Argon2-Parallelism", 255)
		s, _ := next("Argon2-Salt")
		var err error
		if x.salt, err = hex.DecodeString(s); err != nil || !a || !b || !c || uint64(x.mem)*uint64(x.passes) > 1<<23 {
			return nil, errPPK
		}
	}
	x.priv, ok[4] = blob("Private-Lines")
	m, _ := next("Private-MAC")
	var err error
	x.mac, err = hex.DecodeString(m)
	ok[5] = err == nil
	for _, y := range ok {
		if !y {
			return nil, errPPK
		}
	}
	return x, nil
}

// open checks the file and returns the key in it.
func (x *ppk) open(pass []byte) (any, error) {
	if x.version == 3 && x.enc != "none" && (x.passes == 0 || x.passes > 1<<12 || x.mem == 0 || x.mem > 1<<20 || x.par == 0 || x.mem > (1<<23)/x.passes) {
		return nil, errPPK
	}
	plain := bytes.Clone(x.priv)
	defer clear(plain)
	var macKey []byte
	var h func() hash.Hash
	var material []byte
	defer func() { clear(material); clear(macKey) }()
	if x.version == 3 {
		h = sha256.New
		if x.enc != "none" {
			switch x.kdf {
			case "Argon2id":
				material = argon2.IDKey(pass, x.salt, x.passes, x.mem, x.par, 80)
			case "Argon2i":
				material = argon2.Key(pass, x.salt, x.passes, x.mem, x.par, 80)
			default:
				return nil, fmt.Errorf("the PuTTY key file uses %s, which is not supported; save it again with Argon2id", x.kdf)
			}
			macKey = bytes.Clone(material[48:])
		}
	} else {
		// PuTTY PPK v2 specifies SHA-1 for its legacy derivation and MAC.
		// PPK v3 uses SHA-256 and Argon2; this is only for opening old files.
		h = sha1.New
		if x.enc == "none" {
			pass = nil
		} else {
			for i := range byte(2) {
				s := sha1.New()
				s.Write([]byte{0, 0, 0, i})
				s.Write(pass)
				material = s.Sum(material)
			}
			material = append(material[:32], make([]byte, 16)...)
		}
		s := sha1.New()
		s.Write([]byte("putty-private-key-file-mac-key"))
		s.Write(pass)
		macKey = s.Sum(nil)
	}
	if x.enc != "none" {
		if len(plain) == 0 || len(plain)%aes.BlockSize != 0 {
			return nil, errPPK
		}
		c, err := aes.NewCipher(material[:32])
		if err != nil {
			return nil, err
		}
		cipher.NewCBCDecrypter(c, material[32:48]).CryptBlocks(plain, plain)
	}
	m := hmac.New(h, macKey)
	for _, f := range [][]byte{[]byte(x.alg), []byte(x.enc), []byte(x.comment), x.pub, plain} {
		binary.Write(m, binary.BigEndian, uint32(len(f)))
		m.Write(f)
	}
	if !hmac.Equal(m.Sum(nil), x.mac) {
		if x.enc != "none" {
			return nil, x509.IncorrectPasswordError
		}
		return nil, errPPK
	}
	k, err := x.key(plain)
	if err != nil {
		return nil, err
	}
	s, err := ssh.NewSignerFromKey(k)
	if err != nil {
		return nil, errPPK
	}
	if !bytes.Equal(s.PublicKey().Marshal(), x.pub) {
		return nil, errPPK
	}
	return k, nil
}

func (x *ppk) key(plain []byte) (any, error) {
	pub, err := ssh.ParsePublicKey(x.pub)
	if err != nil || pub.Type() != x.alg {
		return nil, errPPK
	}
	cp, ok := pub.(ssh.CryptoPublicKey)
	if !ok {
		return nil, errPPK
	}
	switch p := cp.CryptoPublicKey().(type) {
	case *rsa.PublicKey:
		var v struct {
			D, P, Q, Iqmp *big.Int
			Rest          []byte `ssh:"rest"`
		}
		if ssh.Unmarshal(plain, &v) != nil {
			return nil, errPPK
		}
		k := &rsa.PrivateKey{PublicKey: *p, D: v.D, Primes: []*big.Int{v.P, v.Q}}
		if k.Validate() != nil {
			return nil, errPPK
		}
		k.Precompute()
		return k, nil
	case *ecdsa.PublicKey:
		var v struct {
			D    *big.Int
			Rest []byte `ssh:"rest"`
		}
		if ssh.Unmarshal(plain, &v) != nil || v.D.Sign() <= 0 || v.D.Cmp(p.Curve.Params().N) >= 0 {
			return nil, errPPK
		}
		return ecdsa.ParseRawPrivateKey(p.Curve, v.D.FillBytes(make([]byte, (p.Curve.Params().BitSize+7)/8)))
	case ed25519.PublicKey:
		// The seed as a little-endian number, so zeros at the end may be gone.
		var v struct {
			Seed []byte
			Rest []byte `ssh:"rest"`
		}
		if ssh.Unmarshal(plain, &v) != nil || len(v.Seed) > ed25519.SeedSize {
			return nil, errPPK
		}
		seed := make([]byte, ed25519.SeedSize)
		copy(seed, v.Seed)
		return ed25519.NewKeyFromSeed(seed), nil
	}
	return nil, fmt.Errorf("keys of type %s are not supported", x.alg)
}
