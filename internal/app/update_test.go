package app

import (
	"context"
	"crypto/ed25519"
	"crypto/sha512"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/update"
	"github.com/wailsapp/wails/v3/pkg/updater"
	"github.com/zalando/go-keyring"
)

type noHost struct{}

func (noHost) Emit(string, ...any) bool                              { return true }
func (noHost) OnEvent(string, func(any)) func()                      { return func() {} }
func (noHost) OpenWindow(updater.WindowOptions) updater.WindowHandle { return nil }
func (noHost) Quit()                                                 {}

// All but the exchange of the program itself, which Wails does when this one
// has ended.
func TestUpdateService(t *testing.T) {
	keyring.MockInit()
	ctx := context.Background()
	c, err := NewCore(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	oldKey, oldBase := update.Key, update.Base
	defer func() { update.Key, update.Base = oldKey, oldBase }()
	update.Key = ""
	off := NewUpdateService(c, updater.New(noHost{}), nil)
	if off.State().State != "off" || off.Check() == nil {
		t.Error("a copy without a key", off.State())
	}

	pub, key, _ := ed25519.GenerateKey(nil)
	update.Key = base64.StdEncoding.EncodeToString(pub)
	program := []byte("the new program")
	d := sha512.Sum512(program)
	feed, err := update.Seal(update.Feed{Version: "99.0.0", Notes: "News", Files: []update.File{{OS: runtime.GOOS, Name: "GeekTerm.bin", Size: int64(len(program)), SHA512: fmt.Sprintf("%x", d)}}}, key)
	if err != nil {
		t.Fatal(err)
	}
	asked, served := 0, []byte("the bad program")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if filepath.Base(r.URL.Path) == update.Name {
			asked++
			w.Write(feed)
			return
		}
		w.Write(served)
	}))
	defer srv.Close()
	update.Base = srv.URL

	var restarted error = errors.New("not asked")
	var s *UpdateService
	s = NewUpdateService(c, updater.New(noHost{}), func(do func() error, failed func(error)) {
		restarted = nil
		s.enter("restarting", "ready")
		if err := do(); err != nil { // the other window got there first
			t.Error(err)
		}
		failed(errors.New("refused"))
	})
	s.place = func() error { return nil }

	// By itself only when it is wanted, and once a day.
	p := *c.prefs.Load()
	if p.Updates != "ask" {
		t.Error("it is not for GeekTerm to choose", p.Updates)
	}
	s.daily(time.Now())
	p.Updates = "off"
	c.prefs.Store(&p)
	s.daily(time.Now())
	if asked != 0 {
		t.Error("it asked though it was turned off")
	}
	q := p
	q.Updates = "tell"
	c.prefs.Store(&q)
	c.DB.SetSetting(ctx, "update-checked", time.Now().Add(-time.Hour).UTC().Format(time.RFC3339))
	s.daily(time.Now())
	if asked != 0 {
		t.Error("it asked twice in a day")
	}
	s.daily(time.Now().Add(updateEvery))
	if x := s.State(); asked != 1 || x.State != "available" || x.Version != "99.0.0" || x.Notes != "News" || x.Page != srv.URL+"/tag/v99.0.0" || x.Cannot != "" {
		t.Errorf("%d %+v", asked, x)
	}
	if s.daily(time.Now().Add(9 * updateEvery)); asked != 2 || s.State().State != "available" {
		t.Error("it may have been replaced by a newer one", asked)
	}
	if s.Restart() == nil {
		t.Error("nothing is ready")
	}

	// A file that is not the signed one is not kept.
	if err := s.Fetch(); err == nil || s.State().State != "available" || s.State().Error == "" {
		t.Error("another program was taken", s.State())
	}
	exe, _ := os.Executable()
	staged := func() []string { l, _ := filepath.Glob(filepath.Join(filepath.Dir(exe), "wails-update-*")); return l }
	if l := staged(); len(l) != 0 {
		t.Error(l)
	}
	served = program
	if err := s.Fetch(); err != nil || s.State().State != "ready" || s.State().Error != "" {
		t.Error(err, s.State())
	}
	if len(staged()) != 1 {
		t.Error("it is not beside the program")
	}
	if err := s.Restart(); err != nil || restarted != nil || s.State().State != "ready" || s.State().Error != "refused" {
		t.Error(err, restarted, s.State())
	}
	s.Close()
	if l := staged(); len(l) != 0 {
		t.Error("it was left behind", l)
	}

	// The exchange did not succeed: the next start says so.
	c.DB.SetSetting(ctx, "update-wanted", "99.0.0")
	s = NewUpdateService(c, updater.New(noHost{}), nil)
	s.load()
	if s.State().Error != notReplaced || s.check(true) != nil || s.State().State != "available" || s.State().Error != notReplaced {
		t.Error(s.State())
	}
	s = NewUpdateService(c, updater.New(noHost{}), nil)
	s.load()
	if s.State().Error != "" {
		t.Error("said twice", s.State())
	}

	// Installed for everybody: the same kind of installer is fetched and handed on.
	s = NewUpdateService(c, updater.New(noHost{}), func(do func() error, failed func(error)) {
		if err := do(); err != nil {
			failed(err)
		}
	})
	s.kind, s.place = update.Setup, func() error { return nil }
	if s.Check() != nil || s.State().Cannot == "" {
		t.Error("the release has no installer", s.State())
	}
	feed, err = update.Seal(update.Feed{Version: "99.0.0", Files: []update.File{{OS: "windows-setup", Name: "setup.exe", Size: int64(len(program)), SHA512: fmt.Sprintf("%x", d)}}}, key)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Check(); err != nil || s.State().Cannot != "" || !s.State().Admin {
		t.Error(err, s.State())
	}
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("TMP", os.Getenv("TMPDIR"))
	waiting := func() []string { l, _ := filepath.Glob(filepath.Join(os.TempDir(), "geekterm-update-*")); return l }
	served = []byte("the bad program")
	if s.Fetch() == nil || s.State().State != "available" || len(waiting()) != 0 {
		t.Error("another installer was taken", s.State(), waiting())
	}
	served = program
	if err := s.Fetch(); err != nil || s.State().State != "ready" || len(waiting()) != 1 {
		t.Error(err, s.State(), waiting())
	}
	var handed update.Job
	quit := false
	s.quit = func() { quit = true }
	s.hand = func(j update.Job) error { return errors.New("no") }
	if s.Restart(); s.State().State != "ready" || s.State().Error != "no" || quit {
		t.Error(s.State(), quit)
	}
	s.hand = func(j update.Job) error { handed = j; return nil }
	if s.Restart(); !quit || handed.Kind != update.Setup || s.State().State != "restarting" {
		t.Error(handed, quit, s.State())
	}
	if s.Close(); len(waiting()) != 1 {
		t.Error("the helper needs the file")
	}
	if s.enter("ready", "restarting"); true {
		s.Close()
	}
	if len(waiting()) != 0 {
		t.Error("it was left behind")
	}
	c.DB.SetSetting(ctx, "update-wanted", "")

	// Where it cannot replace itself, it says so and fetches nothing.
	s = NewUpdateService(c, updater.New(noHost{}), nil)
	s.place = func() error { return errors.New("no access") }
	if err := s.Check(); err != nil || s.State().Cannot != "no access" || s.Fetch() == nil {
		t.Error(err, s.State())
	}
	srv.Close()
	s.last = time.Time{}
	c.DB.SetSetting(ctx, "update-checked", "")
	if s.daily(time.Now()); time.Since(s.last) < updateEvery-2*time.Hour || s.State().Error != "" {
		t.Error("offline: it tries again in an hour, and says nothing", s.last, s.State())
	}
	if s.Check() == nil || s.State().Error == "" || s.State().State != "available" {
		t.Error("the server is gone", s.State())
	}
}
