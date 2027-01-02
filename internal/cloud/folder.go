package cloud

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/geekterm/geekterm/internal/vault"
)

const (
	// Name is the folder that is made in the one the user chooses.
	Name = "GeekTerm"
	// KeyFile holds the key, locked with the password.
	KeyFile = "geekterm-sync.json"

	ext     = ".gtsync"
	magic   = "GTSYNC1\n"
	version = 1

	aside     = ext + ".damaged-" // and the time
	asideTime = "20060102-150405.000"
	maxAside  = 5 // of each computer

	askAgain = 10 * time.Minute // for a file that does not come

	maxFile = 64 << 20  // as it is stored
	maxOpen = 512 << 20 // unpacked
	maxKey  = 64 << 10
)

// patience is how long a file may take that the cloud program must fetch first.
var patience = 60 * time.Second

var (
	ErrNone    = errors.New("there is no synchronisation in this folder")
	ErrFetch   = errors.New("the cloud program has not fetched the files yet")
	ErrAnother = errors.New("the synchronisation in this folder was started again from another computer; turn it off here and on again with the password from there")
	ErrNewer   = errors.New("another computer has a newer version of GeekTerm; get the same version here")
	ErrDamaged = errors.New("damaged, or not fetched completely yet")
	errMuch    = errors.New("there is too much to synchronise")
	ErrGone    = errors.New("the folder is not there; is the cloud program running and signed in?")
)

type keyFile struct {
	Format  string        `json:"format"`
	Version int           `json:"version"`
	ID      string        `json:"id"`
	Line    string        `json:"line,omitempty"`
	Back    bool          `json:"back,omitempty"`
	Key     *vault.Locked `json:"key"`
}

func purpose(id string) string { return "sync " + id }

// Folder is one that computers are kept alike through.
type Folder struct {
	Dir string
	ID  string // of this synchronisation
	Key []byte
	// Line is the ID of the first synchronisation that this one goes on from,
	// and "" when it is the first itself. What computers know of it can then
	// still be compared, also when all of them turned it off in between.
	Line string
	// Back tells that the computer that started it goes on from Line with a
	// backup, and knows nothing of what was deleted since.
	Back bool

	mu     sync.Mutex
	read   map[string]cached // by the name of the file
	broken map[string]broken
	names  map[string]bool      // what was in the folder the last time, nil if that is not known
	late   map[string]time.Time // since when a file is there and cannot be read
	gone   map[string]bool      // those of late that were not there the last time
	asked  map[string]time.Time // when the cloud program was asked for it

	sign  ed25519.PrivateKey // only with Direct
	store sync.Mutex
	heads map[string]cached // without the records, by computer
}

// broken is a file that is damaged, or on its way.
type broken struct {
	size int64
	at   time.Time
	seen time.Time // like this for the first time
}

type cached struct {
	size int64
	at   time.Time
	file *File
}

// File is what one computer says.
type File struct {
	Device  string   `json:"device"`
	Name    string   `json:"name"`
	App     string   `json:"app"`
	At      int64    `json:"at"`
	Left    bool     `json:"left,omitempty"` // it no longer takes part
	Records []Record `json:"records"`

	// Only when the computers are kept alike without a cloud program; see Direct.
	Seq     int64    `json:"seq,omitempty"`     // one more each time the file is written
	Peer    *Peer    `json:"peer,omitempty"`    // how the others know and reach it
	Vouched []string `json:"vouched,omitempty"` // computers that it let in
	Removed []string `json:"removed,omitempty"` // and those that may not take part any more
}

// Find gives the folder with the synchronisation: path, or the one in it.
func Find(ctx context.Context, path string) (string, error) {
	if st, err := os.Stat(path); err != nil || !st.IsDir() {
		return "", ErrGone
	}
	for _, d := range []string{path, filepath.Join(path, Name)} {
		if _, err := os.Stat(filepath.Join(d, KeyFile)); err == nil {
			return d, nil
		}
		// Older versions of macOS put this in the place of a file that is only
		// in the cloud.
		if _, err := os.Stat(filepath.Join(d, "."+KeyFile+".icloud")); err == nil {
			return d, ErrFetch
		}
	}
	return "", ErrNone
}

// Create starts a synchronisation in a folder that has none.
func Create(ctx context.Context, path, password string) (*Folder, error) {
	return GoOn(ctx, path, password, "", false)
}

// GoOn is Create for a computer that has taken part in another one.
func GoOn(ctx context.Context, path, password, line string, back bool) (*Folder, error) {
	switch _, err := Find(ctx, path); {
	case err == nil:
		return nil, errors.New("there is a synchronisation in this folder already")
	case !errors.Is(err, ErrNone):
		return nil, err
	}
	f := &Folder{Dir: path, ID: hex.EncodeToString(vault.NewKey()[:16]), Key: vault.NewKey(), Line: line, Back: back}
	if filepath.Base(path) != Name {
		f.Dir = filepath.Join(path, Name)
	}
	b, err := f.locked(password)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(f.Dir, 0o700); err != nil {
		return nil, err
	}
	return f, vault.WriteFile(filepath.Join(f.Dir, KeyFile), b)
}

func (f *Folder) locked(password string) ([]byte, error) {
	l, err := vault.Lock(password, f.Key, purpose(f.ID))
	if err != nil {
		return nil, err
	}
	return json.MarshalIndent(keyFile{"geekterm-sync", version, f.ID, f.Line, f.Back, l}, "", "  ")
}

// Join opens one that another computer has started.
func Join(ctx context.Context, path, password string) (*Folder, error) {
	dir, err := Find(ctx, path)
	if err != nil {
		return nil, err
	}
	k, err := readKey(ctx, dir)
	if err != nil {
		return nil, err
	}
	key, err := k.Key.Open(password, purpose(k.ID))
	if err != nil {
		return nil, err
	}
	return &Folder{Dir: dir, ID: k.ID, Key: key, Line: k.Line, Back: k.Back}, nil
}

func readKey(ctx context.Context, dir string) (*keyFile, error) {
	b, err := slurp(ctx, filepath.Join(dir, KeyFile), maxKey)
	if errors.Is(err, fs.ErrNotExist) {
		if _, err := os.Stat(filepath.Join(dir, "."+KeyFile+".icloud")); err == nil {
			return nil, ErrFetch
		}
		if _, err := os.Stat(dir); err != nil {
			return nil, ErrGone
		}
		return nil, ErrNone
	}
	if err != nil {
		return nil, err
	}
	var k keyFile
	if json.Unmarshal(b, &k) != nil || k.Format != "geekterm-sync" || k.ID == "" || k.Key == nil {
		return nil, fmt.Errorf("%s is damaged, or not fetched completely yet", KeyFile)
	}
	if k.Version != version {
		return nil, ErrNewer
	}
	return &k, nil
}

// Password gives the same key a new password. Computers that have the key go on.
func (f *Folder) Password(ctx context.Context, password string) error {
	if err := f.Check(ctx); err != nil {
		return err
	}
	b, err := f.locked(password)
	if err != nil {
		return err
	}
	return vault.WriteFile(filepath.Join(f.Dir, KeyFile), b)
}

// Check tells whether the folder still has this synchronisation. A folder that
// is gone is never made again: the cloud program may only be signed out.
func (f *Folder) Check(ctx context.Context) error {
	if f.IsDirect() {
		return os.MkdirAll(f.Dir, 0o700)
	}
	k, err := readKey(ctx, f.Dir)
	if err == nil && k.ID != f.ID {
		err = ErrAnother
	}
	return err
}

// First is the ID of the first synchronisation in the line.
func (f *Folder) First() string { return cmp.Or(f.Line, f.ID) }

func (f *Folder) seal(x *File) ([]byte, error) {
	var zipped bytes.Buffer
	z := gzip.NewWriter(&zipped)
	raw, err := json.Marshal(x)
	if err != nil {
		return nil, err
	}
	if f.IsDirect() && len(raw) > maxDirect {
		return nil, errMuch
	}
	if _, err := z.Write(raw); err != nil {
		return nil, err
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	head := []byte(magic + f.ID + "\n")
	sealed, err := vault.Seal(f.Key, zipped.Bytes(), head)
	if err != nil {
		return nil, err
	}
	if f.IsDirect() {
		sealed = append(f.signature(head, sealed), sealed...)
	}
	return append(head, sealed...), nil
}

func (f *Folder) open(b []byte) (*File, error) {
	head := []byte(magic + f.ID + "\n")
	if bytes.HasPrefix(head, b) { // no more than the beginning, or nothing
		return nil, ErrDamaged
	}
	if !bytes.HasPrefix(b, []byte(magic)) {
		if bytes.HasPrefix(b, []byte("GTSYNC")) {
			return nil, ErrNewer
		}
		return nil, ErrDamaged
	}
	if !bytes.HasPrefix(b, head) {
		return nil, ErrAnother
	}
	b, most := b[len(head):], int64(maxOpen)
	var signature []byte
	if f.IsDirect() {
		if len(b) < ed25519.SignatureSize {
			return nil, ErrDamaged
		}
		signature, b, most = b[:ed25519.SignatureSize], b[ed25519.SignatureSize:], maxDirect
	}
	zipped, err := vault.Unseal(f.Key, b, head)
	if err != nil {
		return nil, ErrDamaged
	}
	z, err := gzip.NewReader(bytes.NewReader(zipped))
	if err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(io.LimitReader(z, most+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > most {
		return nil, errors.New("too large")
	}
	x := &File{}
	if err := json.Unmarshal(raw, x); err != nil {
		return nil, err
	}
	if x.Device == "" {
		return nil, errors.New("damaged")
	}
	if f.IsDirect() && !signed(x, head, signature, b) {
		return nil, ErrDamaged
	}
	return x, nil
}

// Write replaces the file of this computer.
func (f *Folder) Write(ctx context.Context, x *File) error {
	if err := f.Check(ctx); err != nil {
		return err
	}
	if f.IsDirect() {
		f.store.Lock()
		defer f.store.Unlock()
		if old := f.head(x.Device); old != nil {
			x.Seq = old.Seq
		}
		// The time makes it newer than what the others have, also when the data
		// here was put back from a copy.
		x.Seq = max(x.Seq+1, time.Now().UnixMilli())
		if len(x.Removed) > MaxNamed || len(x.Vouched) > MaxNamed { // the others would not take it
			return errMuch
		}
	}
	b, err := f.seal(x)
	if err != nil {
		return err
	}
	if len(b) > maxFile || f.IsDirect() && len(b) > MaxBlob {
		return errMuch
	}
	return vault.WriteFile(filepath.Join(f.Dir, x.Device+ext), b)
}

// Read gives what all computers say, also the copies that a cloud program makes
// when it cannot decide. One file that cannot be read does not stop the others:
// the error tells about it. news says whether something is not as the last time.
func (f *Folder) Read(ctx context.Context) (list []*File, news bool, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.names = nil
	if err := f.Check(ctx); err != nil {
		return nil, false, err
	}
	dir, err := os.ReadDir(f.Dir)
	if err != nil {
		return nil, false, err
	}
	f.names = map[string]bool{}
	now, damaged := map[string]cached{}, map[string]broken{}
	var bad []error
	for _, e := range dir {
		n := e.Name()
		f.names[n] = true
		if strings.HasSuffix(n, ext+".icloud") {
			bad = append(bad, ErrFetch)
			f.ask(strings.TrimSuffix(strings.TrimPrefix(n, "."), ".icloud"))
			continue
		}
		if !strings.HasSuffix(n, ext) || strings.HasPrefix(n, ".") {
			continue
		}
		st, err := os.Stat(filepath.Join(f.Dir, n))
		if err != nil || !st.Mode().IsRegular() {
			continue // just removed
		}
		c, ok := f.read[n]
		if !ok || c.size != st.Size() || !c.at.Equal(st.ModTime()) {
			b, err := slurp(ctx, filepath.Join(f.Dir, n), maxFile)
			x := (*File)(nil)
			if err == nil {
				x, err = f.open(b)
			}
			if errors.Is(err, ErrDamaged) {
				was, ok := f.broken[n]
				if !ok || was.size != st.Size() || !was.at.Equal(st.ModTime()) {
					was = broken{st.Size(), st.ModTime(), time.Now()}
				}
				damaged[n] = was
			}
			if err != nil {
				bad = append(bad, fmt.Errorf("%s: %w", n, err))
				continue // and tried again the next time
			}
			c, news = cached{st.Size(), st.ModTime(), x}, true
		}
		now[n] = c
		list = append(list, c.file)
	}
	f.read, f.broken = now, damaged
	late := map[string]time.Time{}
	for n := range f.names {
		if strings.HasSuffix(n, ext+".icloud") {
			n = strings.TrimSuffix(strings.TrimPrefix(n, "."), ".icloud")
		}
		if _, ok := now[n]; ok || !strings.HasSuffix(n, ext) {
			continue
		}
		if late[n] = f.late[n]; late[n].IsZero() {
			late[n] = time.Now()
		}
	}
	// The cloud program puts the file in the place of the other in two steps. What
	// is gone now may be here the next time.
	gone := map[string]bool{}
	for n, at := range f.late {
		if _, ok := now[n]; !ok && late[n].IsZero() && !f.gone[n] {
			late[n], gone[n] = at, true
		}
	}
	f.late, f.gone = late, gone
	return list, news, errors.Join(bad...)
}

// Looked tells whether the last Read could look into the folder.
func (f *Folder) Looked() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.names != nil
}

// Unread tells whether a computer has a file there that Read could not read, for
// any reason, or that is still only in the cloud, and for how long. One that
// disappears counts until Read has looked once more.
func (f *Folder) Unread(device string) (since time.Duration, is bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	at, is := f.late[device+ext]
	return time.Since(at), is
}

// Damaged tells whether the file of a computer was damaged when Read looked, and
// for how long it has been so without a change.
func (f *Folder) Damaged(device string) (since time.Duration, is bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	b, is := f.broken[device+ext]
	return time.Since(b.seen), is
}

// Absent tells whether Read could look, and a computer had no file there.
func (f *Folder) Absent(device string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.names != nil && !f.names[device+ext] && !f.names["."+device+ext+".icloud"]
}

// SetAside gives the file of a computer that cannot be read another name, so that
// a new one can be written. Nothing reads it any more, but it can still be looked
// into. When it is only in the cloud, what stands for it gets the name.
func (f *Folder) SetAside(device string) (name string, err error) {
	from := filepath.Join(f.Dir, device+ext)
	name = device + aside + time.Now().UTC().Format(asideTime)
	to := filepath.Join(f.Dir, name)
	if _, err := os.Lstat(to); err == nil {
		return "", fs.ErrExist
	}
	err = os.Rename(from, to)
	if errors.Is(err, fs.ErrNotExist) {
		name = "." + name + ".icloud"
		err = os.Rename(filepath.Join(f.Dir, "."+device+ext+".icloud"), filepath.Join(f.Dir, name))
	}
	if err != nil {
		return "", err
	}
	f.mu.Lock()
	delete(f.late, device+ext)
	f.mu.Unlock()
	// Only the last ones of this computer stay.
	dir, _ := os.ReadDir(f.Dir)
	var old []string
	for _, e := range dir { // by name, and so by time
		at, mine := strings.CutPrefix(e.Name(), device+aside)
		if _, err := time.Parse(asideTime, at); mine && err == nil && e.Type().IsRegular() {
			old = append(old, e.Name())
		}
	}
	for _, n := range old[:max(0, len(old)-maxAside)] {
		_ = os.Remove(filepath.Join(f.Dir, n))
	}
	return name, nil
}

// Remove deletes the files of this synchronisation, and nothing else.
func (f *Folder) Remove(ctx context.Context) error {
	if err := f.Check(ctx); err != nil {
		return err
	}
	dir, err := os.ReadDir(f.Dir)
	if err != nil {
		return err
	}
	for _, e := range dir {
		if e.Type().IsRegular() && (strings.HasSuffix(e.Name(), ext) || strings.Contains(e.Name(), aside)) {
			err = errors.Join(err, os.Remove(filepath.Join(f.Dir, e.Name())))
		}
	}
	// Last, so that it can be done again if something went wrong.
	if err == nil {
		err = os.Remove(filepath.Join(f.Dir, KeyFile))
	}
	if err == nil {
		_ = os.Remove(f.Dir) // only when it is empty
	}
	return err
}

// SetAside moves a synchronisation that nobody can open any more to a folder of
// its own next to it, so that a new one can begin. Nothing is deleted, and with
// the files moved back it is there again. It gives the name of that folder.
func SetAside(ctx context.Context, path string) (string, error) {
	dir, err := Find(ctx, path)
	if err != nil {
		return "", err
	}
	to := filepath.Join(dir, "earlier-"+time.Now().UTC().Format(asideTime))
	if err := os.Mkdir(to, 0o700); err != nil {
		return "", err
	}
	data := func() error {
		list, err := os.ReadDir(dir)
		for _, e := range list {
			if n := e.Name(); e.Type().IsRegular() && (strings.HasSuffix(n, ext) || strings.Contains(n, aside) || strings.HasSuffix(n, ext+".icloud")) {
				err = errors.Join(err, os.Rename(filepath.Join(dir, n), filepath.Join(to, n)))
			}
		}
		return err
	}
	// The key is moved after the rest, so that this can be done again if something
	// went wrong. A computer that still took part may have written until then.
	if err := data(); err != nil {
		return "", err
	}
	if err := os.Rename(filepath.Join(dir, KeyFile), filepath.Join(to, KeyFile)); err != nil {
		return "", err
	}
	return to, data()
}

// Forget removes the file of one computer, if it is still what Read has read.
func (f *Folder) Forget(device string) error {
	if device == "" || filepath.Base(device) != device {
		return errors.New("damaged")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	p := filepath.Join(f.Dir, device+ext)
	st, err := os.Stat(p)
	if err != nil {
		return err
	}
	if c, ok := f.read[device+ext]; !ok || c.size != st.Size() || !c.at.Equal(st.ModTime()) {
		return errors.New("not read yet")
	}
	return os.Remove(p)
}

// ask wants a file from iCloud Drive that is only in the cloud. Up to macOS 13
// another file stands for it, and reading does not fetch it. Later versions show
// the file itself, and reading is enough.
func (f *Folder) ask(name string) {
	if runtime.GOOS != "darwin" || time.Since(f.asked[name]) < askAgain || In(f.Dir) != "iCloud Drive" {
		return
	}
	if f.asked == nil {
		f.asked = map[string]time.Time{}
	}
	f.asked[name] = time.Now()
	go func() {
		ctx, stop := context.WithTimeout(context.Background(), patience)
		defer stop()
		if err := exec.CommandContext(ctx, "/usr/bin/brctl", "download", filepath.Join(f.Dir, name)).Run(); err != nil {
			slog.Warn("synchronisation: iCloud Drive could not be asked for a file", "error", err)
		}
	}()
}

// slurp reads a file, which may have to come from the cloud first.
func slurp(ctx context.Context, path string, most int64) ([]byte, error) {
	type answer struct {
		b   []byte
		err error
	}
	done := make(chan answer, 1)
	go func() {
		file, err := os.Open(path)
		if err != nil {
			done <- answer{nil, err}
			return
		}
		defer file.Close()
		b, err := io.ReadAll(io.LimitReader(file, most+1))
		if err == nil && int64(len(b)) > most {
			err = errors.New("too large")
		}
		done <- answer{b, err}
	}()
	select {
	case a := <-done:
		return a.b, a.err
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(patience):
		return nil, ErrFetch
	}
}
