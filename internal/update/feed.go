// Package update finds a new version of GeekTerm among its releases and
// fetches it. Only what the key of the project has signed is used.
package update

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Name is the file of a release that describes it.
const Name = "update.json"

const (
	purpose   = "GeekTerm update 1\n" // what is signed can be used for nothing else
	maxFeed   = 256 << 10
	maxFile   = 500 << 20
	digestLen = 64
)

// Feed describes a release. All of it is signed, and not only the files, so
// that an old version cannot be offered as a new one.
type Feed struct {
	Version   string    `json:"version"`
	Published time.Time `json:"published"`
	Notes     string    `json:"notes"`
	Files     []File    `json:"files"`
}

// File is the program for one kind of computer.
type File struct {
	OS     string `json:"os"`
	Arch   string `json:"arch"` // "" is any
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA512 string `json:"sha512"`
}

type envelope struct {
	Feed      []byte `json:"feed"`
	Signature []byte `json:"signature"`
}

var (
	versions   = regexp.MustCompile(`^(0|[1-9]\d{0,5})\.(0|[1-9]\d{0,5})\.(0|[1-9]\d{0,5})$`)
	fileNames  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)
	errForeign = errors.New("the description of the new version is not signed by GeekTerm; nothing was changed")
)

// Seal signs a feed.
func Seal(f Feed, key ed25519.PrivateKey) ([]byte, error) {
	if err := f.check(); err != nil {
		return nil, err
	}
	b, err := json.Marshal(f)
	if err != nil {
		return nil, err
	}
	return json.Marshal(envelope{b, ed25519.Sign(key, append([]byte(purpose), b...))})
}

// Open reads a feed that the key has signed.
func Open(b []byte, key ed25519.PublicKey) (*Feed, error) {
	var e envelope
	if json.Unmarshal(b, &e) != nil || len(key) != ed25519.PublicKeySize || !ed25519.Verify(key, append([]byte(purpose), e.Feed...), e.Signature) {
		return nil, errForeign
	}
	var f Feed
	if err := json.Unmarshal(e.Feed, &f); err != nil {
		return nil, err
	}
	return &f, f.check()
}

func (f *Feed) check() error {
	if !versions.MatchString(f.Version) {
		return errors.New("the version is not valid: " + f.Version)
	}
	for _, x := range f.Files {
		if d, err := hex.DecodeString(x.SHA512); err != nil || len(d) != digestLen || !fileNames.MatchString(x.Name) || x.Size <= 0 || x.Size > maxFile {
			return errors.New("the description of a file is not valid: " + x.Name)
		}
	}
	return nil
}

func (f *Feed) file(os, arch string) *File {
	for i, x := range f.Files {
		if x.OS == os && (x.Arch == arch || x.Arch == "") {
			return &f.Files[i]
		}
	}
	return nil
}

func public() (ed25519.PublicKey, error) {
	b, err := base64.StdEncoding.DecodeString(Key)
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil, errors.New("this copy of GeekTerm cannot look for updates")
	}
	return b, nil
}

// Enabled tells whether this copy was built with a key.
func Enabled() bool { _, err := public(); return err == nil }

// Newer compares two versions. One with something after the numbers, such as
// 1.2.0-test, comes before the same without.
func Newer(a, than string) bool {
	x, pre1, ok1 := numbers(a)
	y, pre2, ok2 := numbers(than)
	if !ok1 || !ok2 {
		return false
	}
	for i := range x {
		if x[i] != y[i] {
			return x[i] > y[i]
		}
	}
	return !pre1 && pre2
}

func numbers(v string) (n [3]int, pre, ok bool) {
	v, _, pre = strings.Cut(v, "-")
	m := versions.FindStringSubmatch(v)
	if m == nil {
		return n, pre, false
	}
	for i := range n {
		n[i], _ = strconv.Atoi(m[i+1])
	}
	return n, pre, true
}
