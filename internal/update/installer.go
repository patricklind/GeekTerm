package update

import (
	"context"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"time"

	"github.com/wailsapp/wails/v3/pkg/updater"
)

// How GeekTerm was installed on Windows for everybody. Only an administrator may
// change such a copy, so it is not replaced but installed again, by the same
// kind of installer.
const (
	Setup = "setup" // the .exe installer
	MSI   = "msi"
)

const installFlag = "--install-update"

// Job is an installer that is fetched and what it is for.
type Job struct {
	Kind string // Setup or MSI
	File string // in a folder of its own
	Sum  string // SHA-512, in hex
}

// installer is the file of the release for a way of installing.
func (f *Feed) installer(kind string) *File {
	if f == nil || kind == "" {
		return nil
	}
	return f.file("windows-"+kind, runtime.GOARCH)
}

// Has tells whether the newest release has such an installer.
func (s *Source) Has(kind string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.feed.installer(kind) != nil
}

var fetched = regexp.MustCompile(`^geekterm-update-[0-9]+$`)

// Installer fetches the installer that the last check found.
func (s *Source) Installer(ctx context.Context, kind string) (job Job, err error) {
	s.mu.Lock()
	feed := s.feed
	s.mu.Unlock()
	x := feed.installer(kind)
	if x == nil {
		return job, errors.New("there is no new version for this kind of computer")
	}
	dir, err := os.MkdirTemp("", "geekterm-update-")
	if err != nil {
		return job, err
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(dir)
		}
	}()
	out, err := os.OpenFile(filepath.Join(dir, x.Name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return job, err
	}
	defer out.Close()
	want, _ := hex.DecodeString(x.SHA512)
	h := sha512.New()
	r := &updater.Release{Version: feed.Version, Artifact: updater.Artifact{Filename: x.Name, Size: x.Size}, Verification: &updater.Verification{Digest: want}}
	if err = s.Download(ctx, r, io.MultiWriter(out, h), func(int64, int64) {}); err != nil {
		return job, err
	}
	if err = out.Close(); err != nil {
		return job, err
	}
	if !equal(h.Sum(nil), want) {
		return job, errSum
	}
	return Job{kind, out.Name(), x.SHA512}, nil
}

var errSum = errors.New("the file is not the one that GeekTerm has signed; nothing was changed")

func equal(a, b []byte) bool { return len(b) == digestLen && string(a) == string(b) }

// Discard removes an installer that is not used.
func (j Job) Discard() error {
	if dir := filepath.Dir(j.File); j.File != "" && fetched.MatchString(filepath.Base(dir)) {
		return os.RemoveAll(dir)
	}
	return nil
}

func sweepFetched(age time.Duration) {
	list, _ := os.ReadDir(os.TempDir())
	for _, e := range list {
		if i, err := e.Info(); err == nil && e.IsDir() && fetched.MatchString(e.Name()) && time.Since(i.ModTime()) > age {
			_ = os.RemoveAll(filepath.Join(os.TempDir(), e.Name()))
		}
	}
}

// Install does what Hand asked for, in a copy of GeekTerm that is not the
// installed one, and tells whether this process is such a copy.
func Install(args []string) bool {
	if len(args) != 6 || args[0] != installFlag {
		return false
	}
	pid, err := strconv.Atoi(args[1])
	if err != nil || pid <= 0 {
		return true
	}
	install(pid, Job{args[2], args[3], args[4]}, args[5])
	return true
}
