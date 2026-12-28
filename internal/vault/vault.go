// Package vault locks a key with a password, and keeps the key of the encrypted
// database: in the keychain for daily use, and locked with the password for the
// day the keychain is gone.
package vault

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// KeySize is the length of the keys that are locked here.
const KeySize = 32

// MinPassword is higher than for the lock of the window: whoever has the file
// can try passwords for as long as they like.
const MinPassword = 12

var (
	ErrPassword = errors.New("the password is wrong")
	ErrShort    = errors.New("the password must have at least 12 characters")
)

// Locked is a key that a password opens. How much work it takes to try a
// password is stored with it, so that it can be raised later.
type Locked struct {
	Salt    []byte `json:"salt"`
	Time    uint32 `json:"time"`
	Memory  uint32 `json:"memory"` // KiB
	Threads uint8  `json:"threads"`
	Sealed  []byte `json:"sealed"`
}

// NewKey makes a key.
func NewKey() []byte {
	k := make([]byte, KeySize)
	rand.Read(k)
	return k
}

// Lock locks key. what says what it is for, and must be the same when opened.
func Lock(password string, key []byte, what string) (*Locked, error) {
	if utf8.RuneCountInString(password) < MinPassword {
		return nil, ErrShort
	}
	l := &Locked{Salt: make([]byte, 16), Time: 3, Memory: 128 << 10, Threads: 4}
	rand.Read(l.Salt)
	k := l.key(password)
	defer clear(k)
	var err error
	if l.Sealed, err = Seal(k, key, []byte("geekterm "+what)); err != nil {
		return nil, err
	}
	return l, nil
}

// Open gives the key. The file may come from others, so it cannot ask for any
// amount of memory.
func (l *Locked) Open(password, what string) ([]byte, error) {
	if l == nil || len(l.Salt) < 8 || l.Time < 1 || l.Time > 20 || l.Memory < 8<<10 || l.Memory > 1<<20 || l.Threads < 1 {
		return nil, errors.New("the file with the key is damaged")
	}
	k := l.key(password)
	defer clear(k)
	key, err := Unseal(k, l.Sealed, []byte("geekterm "+what))
	if err != nil {
		return nil, ErrPassword
	}
	if len(key) != KeySize {
		return nil, errors.New("the file with the key is damaged")
	}
	return key, nil
}

func (l *Locked) key(password string) []byte {
	return argon2.IDKey([]byte(password), l.Salt, l.Time, l.Memory, l.Threads, KeySize)
}

// Seal encrypts plain with AES-256-GCM and a new nonce, which it puts first. with
// is not encrypted, but must be the same when it is opened.
func Seal(key, plain, with []byte) ([]byte, error) {
	b, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	g, err := cipher.NewGCMWithRandomNonce(b)
	if err != nil {
		return nil, err
	}
	return g.Seal(nil, nil, plain, with), nil
}

// Unseal opens what Seal has made, and fails if anything in it was changed.
func Unseal(key, sealed, with []byte) ([]byte, error) {
	b, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	g, err := cipher.NewGCMWithRandomNonce(b)
	if err != nil {
		return nil, err
	}
	return g.Open(nil, nil, sealed, with)
}
