package update

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

var errFolder = errors.New("GeekTerm may not change the folder that it is in; fetch the new version from the page with the releases")

// Place tells why this copy cannot replace itself, or nil when it can.
func Place() error {
	if Kind() != "" {
		return nil // the installer does it
	}
	exe, err := self()
	if err != nil {
		return err
	}
	return place(runtime.GOOS, exe)
}

func self() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(exe)
}

// Sweep removes new versions that were fetched and never used, such as after a
// crash, when they are older than age.
func Sweep(age time.Duration) {
	sweepFetched(age)
	if Kind() != "" {
		return
	}
	exe, err := self()
	if err != nil || place(runtime.GOOS, exe) != nil {
		return
	}
	if i := strings.Index(exe, ".app/Contents/MacOS/"); i >= 0 {
		exe = exe[:i+4]
	}
	sweep(filepath.Dir(exe), age)
	sweepOld(exe)
}

var aside = regexp.MustCompile(`^\.old\.[0-9]+$`)

// sweepOld removes the program that was replaced. Windows does not let go of it
// until it has ended, so it is left beside the new one, which can remove it.
func sweepOld(exe string) {
	list, _ := os.ReadDir(filepath.Dir(exe))
	for _, e := range list {
		if rest, ok := strings.CutPrefix(e.Name(), filepath.Base(exe)); ok && e.Type().IsRegular() && aside.MatchString(rest) {
			_ = os.Remove(filepath.Join(filepath.Dir(exe), e.Name()))
		}
	}
}

// staged is what Wails calls the folders.
var staged = regexp.MustCompile(`^wails-update-[0-9]+$`)

func sweep(dir string, age time.Duration) {
	list, _ := os.ReadDir(dir)
	for _, e := range list {
		if i, err := e.Info(); err == nil && e.IsDir() && staged.MatchString(e.Name()) && time.Since(i.ModTime()) > age {
			_ = os.RemoveAll(filepath.Join(dir, e.Name()))
		}
	}
}

func place(system, exe string) error {
	target := exe
	switch system {
	case "darwin":
		i := strings.Index(exe, ".app/Contents/MacOS/")
		if i < 0 {
			return errors.New("this copy was not installed, so it cannot update itself")
		}
		if target = exe[:i+4]; strings.Contains(exe, "/AppTranslocation/") {
			return errors.New("move GeekTerm to the Applications folder and open it from there; then it can update itself")
		}
		// It may belong to somebody else, though the folder around it does not.
		for _, p := range []string{"", "Contents", "Contents/MacOS"} {
			if !writable(filepath.Join(target, p)) {
				return errFolder
			}
		}
	case "windows":
	default:
		return errors.New("GeekTerm cannot update itself on this system")
	}
	// The new one is put beside the old, which asks more than being allowed to
	// write in the file.
	f, err := os.CreateTemp(filepath.Dir(target), ".geekterm-*")
	if err != nil {
		return errFolder
	}
	f.Close()
	return os.Remove(f.Name())
}
