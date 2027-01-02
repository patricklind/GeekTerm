package cloud

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/geekterm/geekterm/internal/vault"
	"github.com/google/uuid"
)

// Peer is how the other computers know a computer, and where it can be reached.
type Peer struct {
	Key   ed25519.PublicKey `json:"key"`
	Port  int               `json:"port"`
	Addrs []string          `json:"addrs"`
}

const (
	// MaxBlob is the largest file that computers send each other directly.
	MaxBlob   = 16 << 20
	maxDirect = 64 << 20 // unpacked
	// MaxComputers can take part, when no cloud program is used.
	MaxComputers = 64
	// MaxFiles is how many files there may be, with those of computers that have
	// left: a computer gets a new name each time it is turned on again.
	MaxFiles = 512
	// MaxNamed is how many others the file of one computer names.
	MaxNamed = 1000
)

// Direct is a folder on this computer only. The computers send each other the
// files in it themselves (package direct), instead of a cloud program.
//
// There is no password in it: a computer gets the key from one that takes part
// already. As whoever has been removed still has that key, each file is also
// signed by the computer that wrote it, and the name of a computer is made from
// its key. So no computer can write the file of another.
func Direct(dir, id string, key []byte, sign ed25519.PrivateKey) *Folder {
	return &Folder{Dir: dir, ID: id, Key: key, sign: sign}
}

// IsDirect tells whether no cloud program carries it.
func (f *Folder) IsDirect() bool { return f.sign != nil }

// Device is the name of the computer with a key.
func Device(key ed25519.PublicKey) string {
	h := sha256.Sum256(append([]byte("geekterm computer\n"), key...))
	id := uuid.UUID(h[:16])
	id[6], id[8] = id[6]&0x0f|0x80, id[8]&0x3f|0x80 // version 8: made in a way of our own
	return id.String()
}

func toSign(head, sealed []byte) []byte {
	h := sha256.Sum256(sealed)
	return slices.Concat([]byte("geekterm file\n"), head, h[:])
}

func (f *Folder) signature(head, sealed []byte) []byte {
	return ed25519.Sign(f.sign, toSign(head, sealed))
}

func signed(x *File, head, signature, sealed []byte) bool {
	return x.Peer != nil && len(x.Peer.Key) == ed25519.PublicKeySize && Device(x.Peer.Key) == x.Device &&
		x.Seq > 0 && x.Seq < math.MaxInt64/2 && len(x.Removed) <= MaxNamed && len(x.Vouched) <= MaxNamed &&
		ed25519.Verify(x.Peer.Key, toSign(head, sealed), signature)
}

// Proper tells whether a name can be one of a computer, and so of a file.
func Proper(device string) bool {
	id, err := uuid.Parse(device)
	return err == nil && id.String() == device
}

// FileName is the name of the file of one computer.
func FileName(device string) string { return device + ext }

// head reads the file of one computer without its records. f.store is locked.
func (f *Folder) head(device string) *File {
	path := filepath.Join(f.Dir, device+ext)
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() > MaxBlob {
		return nil
	}
	if c, ok := f.heads[device]; ok && c.size == st.Size() && c.at.Equal(st.ModTime()) {
		return c.file
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	x, err := f.open(b)
	if err != nil || x.Device != device {
		return nil
	}
	f.keep(x, st)
	return x
}

func (f *Folder) keep(x *File, st os.FileInfo) {
	x.Records = nil
	if f.heads == nil {
		f.heads = map[string]cached{}
	}
	f.heads[x.Device] = cached{st.Size(), st.ModTime(), x}
}

// Heads gives what is known of each computer, without the records. It must not
// be changed.
func (f *Folder) Heads() map[string]*File {
	f.store.Lock()
	defer f.store.Unlock()
	out := map[string]*File{}
	dir, _ := os.ReadDir(f.Dir)
	for _, e := range dir {
		if d, ok := strings.CutSuffix(e.Name(), ext); ok && Proper(d) {
			if x := f.head(d); x != nil {
				out[d] = x
			}
		}
	}
	return out
}

// Blob is the file of one computer as it is stored.
func (f *Folder) Blob(device string) ([]byte, error) {
	if !Proper(device) {
		return nil, ErrDamaged
	}
	f.store.Lock()
	defer f.store.Unlock()
	return os.ReadFile(filepath.Join(f.Dir, device+ext))
}

// Take keeps a file that came from another computer, if it is newer than the one
// that is here. trust tells whether the computer that wrote it may take part.
// The file may also be one of this computer itself: then the data here is older
// than it was.
func (f *Folder) Take(b []byte, trust func(device string) bool) (taken, trusted bool, err error) {
	if len(b) > MaxBlob {
		return false, false, errors.New("too large")
	}
	x, err := f.open(b)
	if err != nil {
		return false, false, err
	}
	if !trust(x.Device) {
		return false, false, nil
	}
	f.store.Lock()
	defer f.store.Unlock()
	if old := f.head(x.Device); old != nil && old.Seq >= x.Seq {
		return false, true, nil
	}
	path := filepath.Join(f.Dir, x.Device+ext)
	if _, err := os.Lstat(path); err != nil {
		l, _ := filepath.Glob(filepath.Join(f.Dir, "*"+ext))
		if len(l) >= MaxFiles {
			return false, true, fmt.Errorf("more than %d files", MaxFiles)
		}
		if !x.Left {
			n := 0
			for _, p := range l {
				if h := f.head(strings.TrimSuffix(filepath.Base(p), ext)); h == nil || !h.Left {
					n++
				}
			}
			if n >= MaxComputers {
				return false, true, fmt.Errorf("more than %d computers", MaxComputers)
			}
		}
	}
	if err := vault.WriteFile(path, b); err != nil {
		return false, true, err
	}
	if st, err := os.Stat(path); err == nil {
		f.keep(x, st)
	}
	return true, true, nil
}

// Drop removes the file of a computer that may not take part any more.
func (f *Folder) Drop(device string) {
	if Proper(device) && f.IsDirect() {
		f.store.Lock()
		defer f.store.Unlock()
		_ = os.Remove(filepath.Join(f.Dir, device+ext))
	}
}

// SamePlace tells whether two computers are reached in the same way.
func (p *Peer) SamePlace(o *Peer) bool {
	return p != nil && o != nil && bytes.Equal(p.Key, o.Key) && p.Port == o.Port && slices.Equal(p.Addrs, o.Addrs)
}
