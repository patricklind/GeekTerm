package app

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/geekterm/geekterm/internal/files"
	"github.com/geekterm/geekterm/internal/modem"
	"github.com/geekterm/geekterm/internal/terminal"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// raw is the protocol without one: the bytes of the file, and nothing else.
const raw = "raw"

// ModemService moves files through a terminal itself. As with FileService,
// local paths only come from dialogs.
type ModemService struct {
	c    *Core
	f    *FileService // remembers the folders
	emit func(ModemEvent)

	mu   sync.Mutex
	runs map[string]context.CancelCauseFunc
	// Where the files of the latest transfers were saved, the oldest first.
	saved []savedMove
}

type savedMove struct{ id, folder string }

const keptMoves = 50

// ModemEvent tells how a transfer is doing.
type ModemEvent struct {
	ID       string   `json:"id"`
	Term     string   `json:"term"`
	Protocol string   `json:"protocol"`
	Up       bool     `json:"up"`
	Name     string   `json:"name"` // of the file on its way
	Done     int64    `json:"done"`
	Size     int64    `json:"size"`  // -1 when it is not known
	State    string   `json:"state"` // running, done (with an error, it is not confirmed), failed, stopped
	Error    string   `json:"error"`
	Saved    []string `json:"saved"` // names of the files that are whole
	Folder   string   `json:"folder"`
}

func NewModemService(c *Core, f *FileService) *ModemService {
	s := &ModemService{c: c, f: f, runs: map[string]context.CancelCauseFunc{}, emit: func(e ModemEvent) {
		if a := application.Get(); a != nil {
			a.Event.Emit("modem", e)
		}
	}}
	c.part("modem", s.busy, nil)
	return s
}

func (s *ModemService) busy() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.runs) > 0
}

var errModemStopped = errors.New("stopped")

func knownProtocol(p string, up bool) error {
	switch p {
	case modem.X, modem.XK, modem.Y, modem.Z, modem.K, modem.K7:
		return nil
	case raw:
		if up {
			return nil
		}
	}
	return errors.New("unknown protocol")
}

// usable tells early what would be in the way, before anything is chosen.
func (s *ModemService) usable(term string) error {
	if err := s.c.on("modem"); err != nil {
		return err
	}
	tap, err := s.c.Engine.Attach(context.Background(), term)
	if err != nil {
		return err
	}
	tap.Close()
	return nil
}

// Send asks for files and sends them. It returns false when cancelled.
func (s *ModemService) Send(ctx context.Context, term, protocol string) (bool, error) {
	if err := errors.Join(knownProtocol(protocol, true), s.usable(term)); err != nil {
		return false, err
	}
	d := dialogFor(ctx, application.Get().Dialog.OpenFile().CanChooseFiles(true).ShowHiddenFiles(true).SetDirectory(s.f.start(&s.f.from, "")))
	var paths []string
	var err error
	if protocol != modem.X && protocol != modem.XK && protocol != raw {
		paths, err = d.PromptForMultipleSelection()
	} else {
		var p string
		if p, err = d.PromptForSingleSelection(); p != "" {
			paths = []string{p}
		}
	}
	if err != nil || len(paths) == 0 {
		return false, err
	}
	s.f.used(&s.f.from, filepath.Dir(paths[0]))
	return true, s.send(term, protocol, paths)
}

func (s *ModemService) send(term, protocol string, paths []string) error {
	var list []modem.File
	var open []*os.File
	shut := func() {
		for _, f := range open {
			f.Close()
		}
	}
	for _, p := range paths {
		f, err := os.Open(p)
		if err != nil {
			shut()
			return err
		}
		open = append(open, f)
		i, err := f.Stat()
		if err != nil || !i.Mode().IsRegular() {
			shut()
			return cmp.Or(err, errors.New("only ordinary files can be sent"))
		}
		list = append(list, modem.File{Name: filepath.Base(p), Size: i.Size(), Time: i.ModTime(), Body: f})
	}
	err := s.start(ModemEvent{Term: term, Protocol: protocol, Up: true}, func(r *terminal.Raw, tell modem.Tell) (string, []string, error) {
		defer shut()
		var names []string
		for _, f := range list {
			names = append(names, f.Name)
		}
		if protocol == raw {
			return "", names, sendRaw(r, list[0], tell)
		}
		return "", names, modem.Send(r, protocol, list, tell)
	})
	if err != nil {
		shut()
	}
	return err
}

func sendRaw(r *terminal.Raw, f modem.File, tell modem.Tell) error {
	b, done := make([]byte, 1024), int64(0)
	for {
		n, err := f.Body.Read(b)
		if n > 0 {
			if err := r.Write(b[:n]); err != nil {
				return err
			}
			done += int64(n)
			tell(f.Name, done, f.Size)
		}
		if err == io.EOF {
			return nil
		} else if err != nil {
			return err
		}
	}
}

// Receive asks for a folder and saves what is sent. name is for XMODEM, which
// sends none. It returns false when cancelled.
func (s *ModemService) Receive(ctx context.Context, term, protocol, name string) (bool, error) {
	if err := errors.Join(knownProtocol(protocol, false), s.usable(term)); err != nil {
		return false, err
	}
	to, err := s.f.folder(ctx)
	if err != nil || to == "" {
		return false, err
	}
	return true, s.receive(term, protocol, name, to)
}

func (s *ModemService) receive(term, protocol, name, to string) error {
	in, err := files.NewIncoming(to)
	if err != nil {
		return err
	}
	if strings.TrimSpace(name) == "" {
		name = "xmodem.bin"
	}
	err = s.start(ModemEvent{Term: term, Protocol: protocol}, func(r *terminal.Raw, tell modem.Tell) (string, []string, error) {
		defer in.Close()
		err := modem.Receive(r, protocol, name, in.Create, tell)
		return to, in.Saved, err
	})
	if err != nil {
		in.Close()
	}
	return err
}

// start gives work the connection of a terminal, and reports how it goes.
func (s *ModemService) start(ev ModemEvent, work func(*terminal.Raw, modem.Tell) (folder string, names []string, err error)) error {
	ctx, cancel := context.WithCancelCause(context.Background())
	tap, err := s.c.Engine.Attach(ctx, ev.Term)
	if err != nil {
		cancel(nil)
		return err
	}
	ev.ID, ev.State, ev.Size, ev.Saved = rand.Text(), "running", -1, []string{}
	s.mu.Lock()
	err = s.c.on("modem") // the file may have been chosen before it was turned off
	if err == nil {
		s.runs[ev.ID] = cancel
	}
	s.mu.Unlock()
	if err != nil {
		tap.Close()
		cancel(nil)
		return err
	}
	if a := s.c.Engine.Audit; a != nil {
		how := "received"
		if ev.Up {
			how = "sent"
		}
		a("modem."+how, ev.Protocol+" "+tap.Name+" "+tap.Host)
	}
	s.emit(ev)
	// At once: until then a key would stop it.
	line := tap.Raw(ev.Protocol == raw)
	go func() {
		var told time.Time
		last := ""
		folder, names, err := work(line, func(name string, done, size int64) {
			ev.Name, ev.Done, ev.Size = terminal.Printable(name), done, size
			// The other end decides how often this is called.
			if s := time.Since(told); s < 50*time.Millisecond || name == last && s < 200*time.Millisecond {
				return
			}
			told, last = time.Now(), name
			s.emit(ev)
		})
		if cause := context.Cause(tap.Context()); err != nil && cause != nil {
			err = cause
		}
		note := ""
		if errors.Is(err, modem.ErrUnsaid) {
			err, note = nil, err.Error()
		}
		line.Close(err == nil || modem.Told(err, ev.Protocol, ev.Up))
		tap.Close()
		cancel(nil)
		s.mu.Lock()
		delete(s.runs, ev.ID)
		s.mu.Unlock()
		ev.State, ev.Error = "done", note
		if err == nil || !ev.Up {
			for _, n := range names {
				ev.Saved = append(ev.Saved, filepath.Base(n))
			}
			ev.Folder = folder
			s.keep(ev)
		}
		if errors.Is(err, errModemStopped) || errors.Is(err, terminal.ErrTaken) {
			ev.State, ev.Error = "stopped", ""
		} else if err != nil {
			ev.State, ev.Error = "failed", terminal.Printable(err.Error())
		}
		s.emit(ev)
	}()
	return nil
}

func (s *ModemService) keep(ev ModemEvent) {
	if ev.Folder == "" || len(ev.Saved) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saved = append(s.saved, savedMove{ev.ID, ev.Folder})
	s.saved = s.saved[max(0, len(s.saved)-keptMoves):]
}

func (s *ModemService) folder(id string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.saved {
		if x.id == id {
			return x.folder, nil
		}
	}
	return "", files.ErrNoFolder
}

// Show opens the folder that a transfer saved files in; see FileService.Show.
func (s *ModemService) Show(id string) error {
	dir, err := s.folder(id)
	if err != nil {
		return err
	}
	return showSaved(dir)
}

func (s *ModemService) Stop(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cancel := s.runs[id]; cancel != nil {
		cancel(errModemStopped)
	}
}

// Refuse tells a program that waits for a transfer that there will be none.
func (s *ModemService) Refuse(term string) error {
	tap, err := s.c.Engine.Attach(context.Background(), term)
	if err != nil {
		return err
	}
	go func() {
		tap.Raw(false).Close(false)
		tap.Close()
	}()
	return nil
}

// TextFile is one to be typed into a terminal.
type TextFile struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

// maxText fits what a terminal takes at once.
const maxText = 4 << 20

// Text asks for a text file. The interface shows it and pastes it, at the
// speed of the session. The name is empty when cancelled.
func (s *ModemService) Text(ctx context.Context) (*TextFile, error) {
	if err := s.c.on("modem"); err != nil {
		return nil, err
	}
	p, err := dialogFor(ctx, application.Get().Dialog.OpenFile().CanChooseFiles(true).ShowHiddenFiles(true).SetDirectory(s.f.start(&s.f.from, ""))).PromptForSingleSelection()
	if err != nil || p == "" {
		return &TextFile{}, err
	}
	s.f.used(&s.f.from, filepath.Dir(p))
	return readText(p)
}

func readText(p string) (*TextFile, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxText+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxText {
		return nil, errors.New("the file is too large to be sent as text")
	}
	text := strings.TrimPrefix(string(b), "\uFEFF")
	if !utf8.ValidString(text) || strings.ContainsFunc(text, func(r rune) bool { return unicode.IsControl(r) && !strings.ContainsRune("\r\n\t\f", r) }) {
		return nil, errors.New("this is not a text file; send it with a protocol instead")
	}
	return &TextFile{Name: filepath.Base(p), Text: strings.ReplaceAll(text, "\f", "")}, nil
}
