package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"github.com/geekterm/geekterm/internal/files"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// FileService moves files over open SSH connections. Local paths come only
// from dialogs and drops, never from the interface.
type FileService struct {
	c        *Core
	mu       sync.Mutex
	from, to string // the folders used last
}

func NewFileService(c *Core) *FileService { return &FileService{c: c} }

// start is where a dialog opens: the last folder, else one in the home folder.
func (s *FileService) start(last *string, sub string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	home, _ := os.UserHomeDir()
	for _, d := range []string{*last, filepath.Join(home, sub), home} {
		if i, err := os.Stat(d); err == nil && i.IsDir() {
			return d
		}
	}
	return ""
}

func (s *FileService) used(last *string, dir string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	*last = dir
}

func (s *FileService) List(ctx context.Context, term, dir, order, find string) (*files.Listing, error) {
	if err := s.c.on("files"); err != nil {
		return nil, err
	}
	return s.c.Files.ListBy(ctx, term, dir, files.Look{Order: order, Find: find})
}

func (s *FileService) Mkdir(ctx context.Context, term, dir, name string) error {
	if err := s.c.on("files"); err != nil {
		return err
	}
	return s.c.Files.Mkdir(ctx, term, dir, name)
}

func (s *FileService) Rename(ctx context.Context, term, dir, from, to string) error {
	if err := s.c.on("files"); err != nil {
		return err
	}
	return s.c.Files.Rename(ctx, term, dir, from, to)
}

func (s *FileService) Chmod(ctx context.Context, term, dir, name string, mode uint32) error {
	if err := s.c.on("files"); err != nil {
		return err
	}
	return s.c.Files.Chmod(ctx, term, dir, name, mode)
}

func (s *FileService) Delete(ctx context.Context, term, dir string, names []string) error {
	if err := s.c.on("files"); err != nil {
		return err
	}
	return s.c.Files.Delete(ctx, term, dir, names)
}

// folder asks where to save.
func (s *FileService) folder(ctx context.Context) (string, error) {
	to, err := dialogFor(ctx, application.Get().Dialog.OpenFile().CanChooseDirectories(true).CanChooseFiles(false).CanCreateDirectories(true).SetDirectory(s.start(&s.to, "Downloads"))).PromptForSingleSelection()
	if err == nil && to != "" {
		s.used(&s.to, to)
	}
	return to, err
}

// Download asks for a folder and starts. It returns false when cancelled.
func (s *FileService) Download(ctx context.Context, term, dir string, names []string) (bool, error) {
	if err := s.c.on("files"); err != nil {
		return false, err
	}
	to, err := s.folder(ctx)
	if err != nil || to == "" {
		return false, err
	}
	if err := s.c.on("files"); err != nil { // the dialog can be open for long
		return false, err
	}
	return true, s.c.Files.Download(term, dir, names, to)
}

// Choose asks for files or a folder to send. It returns "" when cancelled.
func (s *FileService) Choose(ctx context.Context, folder bool) (string, error) {
	if err := s.c.on("files"); err != nil {
		return "", err
	}
	d := dialogFor(ctx, application.Get().Dialog.OpenFile().CanChooseFiles(!folder).CanChooseDirectories(folder).ShowHiddenFiles(true).SetDirectory(s.start(&s.from, "")))
	var paths []string
	var err error
	if folder {
		var p string
		if p, err = d.PromptForSingleSelection(); p != "" {
			paths = []string{p}
		}
	} else {
		paths, err = d.PromptForMultipleSelection()
	}
	if err != nil || len(paths) == 0 {
		return "", err
	}
	s.used(&s.from, filepath.Dir(paths[0]))
	return s.c.Files.Pick(paths), nil
}

func (s *FileService) Compare(ctx context.Context, term, dir, pick string) (*files.Pick, error) {
	if err := s.c.on("files"); err != nil {
		return nil, err
	}
	return s.c.Files.Compare(ctx, term, dir, pick)
}

func (s *FileService) Upload(term, dir, pick string, replace bool) error {
	if err := s.c.on("files"); err != nil {
		return err
	}
	return s.c.Files.Upload(term, dir, pick, replace)
}

// UploadNew leaves out what is in the folder already.
func (s *FileService) UploadNew(ctx context.Context, term, dir, pick string) error {
	if err := s.c.on("files"); err != nil {
		return err
	}
	return s.c.Files.UploadNew(ctx, term, dir, pick)
}

// Show opens the folder on this computer where a download was saved. The
// interface only knows the transfer, and cannot have any other folder opened.
func (s *FileService) Show(id string) error {
	dir, err := s.c.Files.Folder(id)
	if err != nil {
		return err
	}
	return showSaved(dir)
}

func showSaved(dir string) error {
	if i, err := os.Stat(dir); err != nil || !i.IsDir() {
		return errors.New("the folder is not there any more")
	}
	return application.Get().Env.OpenFileManager(dir, false)
}

// GetSCP asks for a folder and fetches files by their names. It returns false
// when cancelled.
func (s *FileService) GetSCP(ctx context.Context, term string, from []string) (bool, error) {
	if err := s.c.on("files"); err != nil {
		return false, err
	}
	to, err := s.folder(ctx)
	if err != nil || to == "" {
		return false, err
	}
	if err := s.c.on("files"); err != nil { // the dialog can be open for long
		return false, err
	}
	return true, s.c.Files.GetSCP(term, from, to)
}

// PutSCP asks for files and sends them. It returns false when cancelled.
func (s *FileService) PutSCP(ctx context.Context, term, to string) (bool, error) {
	if err := s.c.on("files"); err != nil {
		return false, err
	}
	from, err := dialogFor(ctx, application.Get().Dialog.OpenFile().CanChooseFiles(true).ShowHiddenFiles(true).SetDirectory(s.start(&s.from, ""))).PromptForMultipleSelection()
	if err != nil || len(from) == 0 {
		return false, err
	}
	s.used(&s.from, filepath.Dir(from[0]))
	if err := s.c.on("files"); err != nil { // the dialog can be open for long
		return false, err
	}
	return true, s.c.Files.PutSCP(term, to, s.c.Files.Pick(from))
}

func (s *FileService) Transfers(term string) []files.Transfer { return s.c.Files.Transfers(term) }
func (s *FileService) Cancel(id string)                       { s.c.Files.Cancel(id) }
func (s *FileService) Clear(term string)                      { s.c.Files.Clear(term) }

// Resume goes on with a download that was stopped.
func (s *FileService) Resume(term, id string) error {
	if err := s.c.on("files"); err != nil {
		return err
	}
	return s.c.Files.Resume(term, id)
}

// dialogFor attaches a dialog to the window that asked for it.
func dialogFor(ctx context.Context, d *application.OpenFileDialogStruct) *application.OpenFileDialogStruct {
	if w, ok := ctx.Value(application.WindowKey).(application.Window); ok {
		return d.AttachToWindow(w)
	}
	return d
}
