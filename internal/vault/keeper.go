package vault

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/geekterm/geekterm/internal/credentials"
)

// Chain is the keychain of the operating system.
type Chain interface {
	Store(value string) (string, error)
	Resolve(ctx context.Context, ref string) (*credentials.Secret, error)
	Delete(ref string) error
}

// FileName is the file beside the database that tells where its key is.
const FileName = "geekterm.key"

const forDatabase = "database"

// ErrNoKey means that the keychain did not give the key. The password does.
var ErrNoKey = errors.New("the key to the data is not in the keychain")

type file struct {
	Version  int     `json:"version"`
	Ref      string  `json:"ref"`      // in the keychain
	Recovery *Locked `json:"recovery"` // opened with the password
}

// Keeper keeps the key of the database in Dir.
type Keeper struct {
	Dir   string
	Chain Chain
	File  string // "" is FileName; a backup has it under another name
}

func (k Keeper) path() string { return filepath.Join(k.Dir, cmp.Or(k.File, FileName)) }

func (k Keeper) read() (*file, error) {
	b, err := os.ReadFile(k.path())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("the data is encrypted, and %s is missing. Put it back from a copy", k.path())
	}
	if err != nil {
		return nil, err
	}
	f := &file{}
	if json.Unmarshal(b, f) != nil || f.Recovery == nil {
		return nil, fmt.Errorf("%s is damaged. Put it back from a copy", k.path())
	}
	if f.Version != 1 {
		return nil, errors.New("the data was encrypted by a newer version of GeekTerm")
	}
	return f, nil
}

// Key gets the key from the keychain.
func (k Keeper) Key(ctx context.Context) ([]byte, error) {
	f, err := k.read()
	if err != nil {
		return nil, err
	}
	key, err := FromChain(ctx, k.Chain, f.Ref)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrNoKey, err)
	}
	return key, nil
}

// Make makes a key and keeps it in both places. undo takes it away again.
func (k Keeper) Make(password string) (key []byte, undo func(), err error) {
	key = NewKey()
	f := &file{Version: 1}
	if f.Recovery, err = Lock(password, key, forDatabase); err != nil {
		return nil, nil, err
	}
	if err := k.put(f, key); err != nil {
		return nil, nil, err
	}
	return key, func() { _ = k.Forget() }, nil
}

// Recover opens the key with the password and puts it in the keychain again.
func (k Keeper) Recover(password string) error {
	key, err := k.Open(password)
	if err != nil {
		return err
	}
	defer clear(key)
	return k.Renew(key)
}

// Open gives the key with the password.
func (k Keeper) Open(password string) ([]byte, error) {
	f, err := k.read()
	if err != nil {
		return nil, err
	}
	return f.Recovery.Open(password, forDatabase)
}

// Renew puts the key in the keychain as a new entry, which the file then names.
// The entry it named before stays, as another copy of the file may name it.
func (k Keeper) Renew(key []byte) error {
	f, err := k.read()
	if err != nil {
		return err
	}
	return k.put(f, key)
}

func (k Keeper) put(f *file, key []byte) error {
	ref, err := ToChain(k.Chain, key)
	if err != nil {
		return err
	}
	f.Ref = ref
	b, _ := json.MarshalIndent(f, "", "  ")
	if err := WriteFile(k.path(), b); err != nil {
		_ = k.Chain.Delete(ref)
		return err
	}
	return nil
}

// Check tells whether the password is right.
func (k Keeper) Check(password string) error {
	f, err := k.read()
	if err != nil {
		return err
	}
	key, err := f.Recovery.Open(password, forDatabase)
	clear(key)
	return err
}

// Password changes the password. The key stays the same.
func (k Keeper) Password(old, next string) error {
	f, err := k.read()
	if err != nil {
		return err
	}
	key, err := f.Recovery.Open(old, forDatabase)
	if err != nil {
		return err
	}
	defer clear(key)
	if f.Recovery, err = Lock(next, key, forDatabase); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(f, "", "  ")
	return WriteFile(k.path(), b)
}

// Forget removes both. The database must not be encrypted any more.
func (k Keeper) Forget() error {
	f, err := k.read()
	if err != nil {
		return err
	}
	return errors.Join(os.Remove(k.path()), k.Chain.Delete(f.Ref))
}

// CanCopyTo tells whether CopyTo would write to path. Another key that is there
// may be the only one to an older backup.
func (k Keeper) CanCopyTo(path string) error {
	b, err := os.ReadFile(k.path())
	if err != nil {
		return err
	}
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return k.same(path, b)
}

// same tells whether path is there and is a copy of the key b, and why not.
func (k Keeper) same(path string, b []byte) error {
	at, err := os.Stat(path)
	if err != nil { // a link that goes nowhere, too
		return fmt.Errorf("the file for the key cannot be read. Choose another name for the backup: %w", err)
	}
	if own, err := os.Stat(k.path()); err != nil || os.SameFile(at, own) {
		return errors.Join(err, errors.New("the key of the data in use has the name that the key of the backup would get. Choose another name for the backup"))
	}
	old, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if bytes.Equal(old, b) {
		return nil
	}
	return fmt.Errorf("there is another key in %s already, and an older backup may need it. Choose another name for the backup", path)
}

// CopyTo writes the file beside a copy of the database. It never replaces one:
// made tells whether the file is new, or was there with the same key.
func (k Keeper) CopyTo(path string) (made bool, err error) {
	b, err := os.ReadFile(k.path())
	if err != nil {
		return false, err
	}
	// Not by renaming, which would replace one that came there meanwhile.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return false, k.same(path, b)
	}
	if err != nil {
		return false, err
	}
	_, err = f.Write(b)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		os.Remove(path)
	}
	return err == nil, err
}

// ToChain and FromChain keep a key in the keychain, which holds text.
func ToChain(c Chain, key []byte) (string, error) {
	return c.Store(base64.StdEncoding.EncodeToString(key))
}

func FromChain(ctx context.Context, c Chain, ref string) ([]byte, error) {
	v, err := c.Resolve(ctx, ref)
	if err != nil {
		return nil, err
	}
	defer v.Wipe()
	key, err := base64.StdEncoding.DecodeString(string(v.Bytes()))
	if err != nil || len(key) != KeySize {
		return nil, errors.New("the key in the keychain is damaged")
	}
	return key, nil
}

// WriteFile replaces a file in one step, so that nobody sees half of it.
func WriteFile(path string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".geekterm-*.partial") // mode 0600
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err = errors.Join(err, f.Sync(), f.Close()); err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}
