package files

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/geekterm/geekterm/internal/modem"
)

// Incoming saves files that are received through a terminal in one folder. It
// never replaces a file, and one that is not whole is removed.
type Incoming struct {
	root  *os.Root
	dir   string
	Saved []string // full paths
}

func NewIncoming(dir string) (*Incoming, error) {
	r, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	return &Incoming{root: r, dir: dir}, nil
}

func (x *Incoming) Close() error { return x.root.Close() }

func (x *Incoming) Create(o modem.Offer) (modem.Sink, error) {
	if len(x.Saved) >= maxFiles {
		return nil, errors.New("there are too many files for one transfer")
	}
	// The sender may give a path from its own system.
	name := localName(o.Name[strings.LastIndexAny(o.Name, `/\`)+1:])
	if r := []rune(name); len(r) > 120 {
		name = string(r[:120])
	}
	if strings.HasPrefix(name, ".") {
		name = "_" + name // a shell or a program may read a hidden file by itself
	}
	name, err := free(x.root, name)
	if err != nil {
		return nil, err
	}
	// The name is held by an empty file until the whole one takes its place.
	if err := touch(x.root, name); err != nil {
		return nil, err
	}
	part, err := free(x.root, name+".part")
	if err == nil {
		var f *os.File
		if f, err = x.root.OpenFile(part, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644); err == nil {
			return &incoming{x: x, f: f, part: part, name: name, time: o.Time}, nil
		}
	}
	_ = x.root.Remove(name)
	return nil, err
}

type incoming struct {
	x          *Incoming
	f          *os.File
	part, name string
	time       time.Time
}

func (i *incoming) Write(b []byte) (int, error) { return i.f.Write(b) }

func (i *incoming) Close(done bool) error {
	err := i.f.Close()
	if done && err == nil {
		if !i.time.IsZero() {
			_ = i.x.root.Chtimes(i.part, i.time, i.time)
		}
		if err = i.x.root.Rename(i.part, i.name); err == nil {
			i.x.Saved = append(i.x.Saved, filepath.Join(i.x.dir, i.name))
			return nil
		}
	}
	_ = i.x.root.Remove(i.part)
	_ = i.x.root.Remove(i.name)
	return err
}
