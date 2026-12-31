// Command desktop is the GeekTerm application.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/geekterm/geekterm/frontend"
	"github.com/geekterm/geekterm/internal/app"
	"github.com/geekterm/geekterm/internal/script"
	"github.com/geekterm/geekterm/internal/update"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// The page may only load what is bundled with the application. Inline styles
// are needed by xterm.js; scripts are not.
const csp = "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

func headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", csp)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}

func main() {
	if script.Helper(os.Args[1:]) || update.Install(os.Args[1:]) {
		return
	}
	// Checked here, where the person who typed it can see the answer.
	targets, err := app.ParseArgs(os.Args[1:])
	switch {
	case errors.Is(err, app.ErrUsage):
		say(app.Usage, 0)
	case errors.Is(err, app.ErrVersion):
		say("GeekTerm "+app.Version, 0)
	case errors.Is(err, app.ErrForgetLock):
		// Below, when no other GeekTerm is running.
	case err != nil:
		say(err.Error(), 2)
	}
	forget := errors.Is(err, app.ErrForgetLock)
	home, err := app.DataDir()
	if err != nil {
		fatal(err)
	}
	key, err := app.InstanceKey(home.Dir)
	if err != nil {
		fatal(err)
	}
	d := &desktop{closing: map[uint]bool{}, live: map[uint]int{}}
	opts := application.Options{
		Name:        "GeekTerm",
		Description: "Terminal for network engineers · " + app.Version,
		Logger:      slog.New(slog.NewTextHandler(logOutput(home.Dir), &slog.HandlerOptions{Level: slog.LevelWarn})),
		Assets:      application.AssetOptions{Handler: application.AssetFileServerFS(frontend.Assets), Middleware: headers, DisableLogging: true},
		Mac:         application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: false},
		Windows:     application.WindowsOptions{WebviewUserDataPath: filepath.Join(home.Dir, "WebView2")},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID:               "io.github.geekterm." + instanceSuffix(),
			OnSecondInstanceLaunch: func(s application.SecondInstanceData) { d.second(s.Args) },
			EncryptionKey:          key,
		},
		ErrorHandler: func(err error) {
			// Wails exits after a fatal error, which on Windows usually means
			// that the WebView2 runtime is missing.
			if fe := (*application.FatalError)(nil); errors.As(err, &fe) {
				showError(startHelp(err))
			}
			slog.Error(err.Error())
		},
		ShouldQuit: d.shouldQuit,
		OnShutdown: d.shutdown,
	}
	// New exits the process when another instance is running, so the database
	// is opened after it and never by two processes.
	d.app = application.New(opts)
	// Services cannot be added later, so they get a core that is loaded when it
	// is known where the data is and with what key.
	core := &app.Core{}
	d.core, d.system = core, app.NewSystemService(core)
	d.app.RegisterService(application.NewService(app.NewSessionService(core)))
	d.app.RegisterService(application.NewService(app.NewCredentialService(core)))
	d.app.RegisterService(application.NewService(d.system))
	d.workspace = app.EmptyWorkspace(core)
	d.workspace.Desk = desk{d}
	moves := app.NewFileService(core)
	d.app.RegisterService(application.NewService(moves))
	d.app.RegisterService(application.NewService(app.NewModemService(core, moves)))
	d.tftp = app.NewTftpService(core, moves)
	d.app.RegisterService(application.NewService(d.tftp))
	d.net = app.NewNetService(core)
	d.app.RegisterService(application.NewService(d.net))
	d.update = app.NewUpdateService(core, d.app.Updater, d.renew)
	d.app.RegisterService(application.NewService(d.update))
	d.app.RegisterService(application.NewService(app.NewReportService(core)))
	d.attention = &attention{d: d}
	d.app.RegisterService(application.NewService(app.NewNoticeService(core, d.attention)))
	d.app.RegisterService(application.NewService(app.NewKeyService(core)))
	d.app.RegisterService(application.NewService(app.NewScriptService(core)))
	d.app.RegisterService(application.NewService(app.NewInventoryService(core)))
	d.app.RegisterService(application.NewService(app.NewConfigService(core)))
	d.app.RegisterService(application.NewService(app.NewWorkspaceService(d.workspace)))
	d.app.RegisterService(application.NewService(app.NewSyncService(core)))
	d.app.RegisterService(application.NewService(app.NewDataService(core, home)))
	// The first window is opened below, and is there already when the user has to
	// choose something first.
	setup, err := app.NewSetupService(home, func(dir string) (string, error) {
		ctx := context.Background()
		if err := core.Load(ctx, dir); err != nil {
			return "", err
		}
		if forget {
			if err := core.ForgetLock(ctx); err != nil {
				return "", err
			}
		}
		d.workspace.Load(ctx)
		d.lang.Store("") // the first menu is not the whole one
		d.updateMenu()
		action := ""
		if len(targets) > 0 {
			action = core.Open(ctx, targets)
		}
		for range d.workspace.Windows() - 1 {
			d.newWindow("")
		}
		d.ready.Store(true)
		d.update.Run()
		return action, nil
	})
	if err != nil {
		fatal(err)
	}
	d.app.RegisterService(application.NewService(setup))
	d.app.HandleStream("terminal", d.terminal)
	d.app.Event.On("changed", func(e *application.CustomEvent) {
		if e.Data == "preferences" {
			d.updateMenu()
		}
		core.Changed(fmt.Sprint(e.Data))
	})
	d.app.Event.OnApplicationEvent(events.Mac.ApplicationShouldHandleReopen, func(*application.ApplicationEvent) {
		if len(d.app.Window.GetAll()) == 0 {
			d.newWindow("")
		}
	})
	action, done, err := setup.Begin(context.Background())
	if err != nil {
		fatal(err)
	}
	if !done {
		d.app.Menu.Set(d.firstMenu())
	}
	d.newWindow(action)
	if err := d.app.Run(); err != nil {
		fatal(err)
	}
}

// desktop is the state shared by the windows of the application.
type desktop struct {
	app       *application.App
	core      *app.Core
	system    *app.SystemService
	workspace *app.Workspace
	tftp      *app.TftpService
	net       *app.NetService
	update    *app.UpdateService
	attention *attention
	ready     atomic.Bool // set once windows can be opened

	lang atomic.Value // string; empty until the first menu
	off  atomic.Value // string; the functions that the menu was made without

	mu       sync.Mutex
	live     map[uint]int  // terminals with a connection, per window
	closing  map[uint]bool // windows the user has agreed to close
	order    []uint        // windows, the one that was used last at the end
	quitting bool
}

// second handles a start while the program is running already.
func (d *desktop) second(args []string) {
	if !d.ready.Load() {
		return
	}
	var targets []app.Target
	if len(args) > 1 {
		var err error
		if targets, err = app.ParseArgs(args[1:]); err != nil {
			slog.Error("command line", "error", err)
			if errors.Is(err, app.ErrForgetLock) {
				d.app.Dialog.Error().SetTitle("GeekTerm").SetMessage(d.tr("Afslut GeekTerm, før adgangskoden til låsen fjernes.", "Quit GeekTerm before the password for the lock is removed.")).Show()
			}
			return
		}
	}
	if len(targets) == 0 {
		d.newWindow("")
		return
	}
	d.send(d.core.Open(context.Background(), targets))
}

// say writes an answer to the command line and ends the program. A windowed
// program on Windows has no output, so there it is a message.
func say(text string, code int) {
	if runtime.GOOS == "windows" {
		showError(text)
	} else if code == 0 {
		fmt.Println(text)
	} else {
		fmt.Fprintln(os.Stderr, text)
	}
	os.Exit(code)
}

// newWindow opens a window. The page carries out the menu action, if any, when
// it has loaded.
func (d *desktop) newWindow(action string) *application.WebviewWindow {
	url := "/"
	if action != "" {
		url += "#" + neturl.PathEscape(action)
	}
	w := d.app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title: "GeekTerm", Width: 1280, Height: 800, MinWidth: 720, MinHeight: 440,
		URL: url, BackgroundColour: application.NewRGB(20, 27, 37),
		DefaultContextMenuDisabled: true, UseApplicationMenu: true, EnableFileDrop: true,
	})
	d.used(w.ID())
	w.OnWindowEvent(events.Common.WindowFocus, func(*application.WindowEvent) {
		d.used(w.ID())
		d.attention.seen()
	})
	w.OnWindowEvent(events.Common.WindowFilesDropped, func(e *application.WindowEvent) {
		// The file panel names its terminal; elsewhere nothing happens.
		if to, paths := e.Context().DropTargetDetails(), e.Context().DroppedFiles(); to != nil && len(paths) > 0 {
			if term := to.Attributes["data-files"]; term != "" {
				w.EmitEvent("dropped", map[string]string{"term": term, "pick": d.core.Files.Pick(paths)})
			}
		}
	})
	w.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if d.mayClose(w.ID()) {
			d.net.WindowClosed(w.ID())
			d.mu.Lock()
			quitting := d.quitting
			d.mu.Unlock()
			if !quitting && d.ready.Load() {
				d.workspace.Closed(context.Background(), w.ID(), len(d.app.Window.GetAll()) < 2)
			}
			return
		}
		e.Cancel()
		d.confirm(d.tr("Luk vinduet?", "Close the window?"), d.tr("Luk", "Close"), func() {
			d.mu.Lock()
			d.closing[w.ID()] = true
			d.mu.Unlock()
			w.Close()
		})
	})
	return w
}

// terminal serves one terminal. The stream exists only while it is connecting
// or connected, so counting streams counts what closing would interrupt.
func (d *desktop) terminal(c *application.StreamConn) {
	defer c.Close()
	id := uint(0)
	if w := c.Window(); w != nil {
		id = w.ID()
	}
	if !d.count(id, 1) {
		return // the program is closing, and may not be held back
	}
	defer d.count(id, -1)
	d.core.Engine.Host(c)
}

func (d *desktop) count(window uint, by int) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.quitting && by > 0 {
		return false
	}
	if d.live[window] += by; d.live[window] == 0 {
		delete(d.live, window)
	}
	return true
}

func (d *desktop) mayClose(window uint) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.quitting || d.closing[window] || d.live[window] == 0
}

func (d *desktop) shouldQuit() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	busy := false
	for id := range d.live {
		busy = busy || !d.closing[id]
	}
	if d.quitting || !busy {
		return true
	}
	// Asked from a goroutine: this runs on the main thread, which the dialog
	// needs, and must return at once.
	go d.confirm(d.tr("Afslut GeekTerm?", "Quit GeekTerm?"), d.tr("Afslut", "Quit"), func() {
		d.mu.Lock()
		d.quitting = true
		d.mu.Unlock()
		d.app.Quit()
	})
	return false
}

func (d *desktop) confirm(title, action string, do func()) {
	q := d.app.Dialog.Question().SetTitle(title).
		SetMessage(d.tr("Der er aktive forbindelser. De bliver afbrudt.", "There are live connections. They will be disconnected."))
	// Windows shows its own Yes and No, and reports the choice by these names.
	yes, no := action, d.tr("Annuller", "Cancel")
	if runtime.GOOS == "windows" {
		yes, no = "Yes", "No"
	}
	q.AddButton(yes).OnClick(func() { go do() })
	q.SetDefaultButton(q.AddButton(no).SetAsCancel())
	q.Show()
}

// renew quits, so that the new version can take the place of this one. The
// helper that waits for it would open the old one again if quitting could still
// be refused, so the question comes first.
func (d *desktop) renew(do func() error, failed func(error)) {
	now := func() {
		d.setQuitting(true)
		if err := do(); err != nil {
			d.setQuitting(false)
			failed(err)
		}
	}
	d.mu.Lock()
	busy := len(d.live) > 0
	d.quitting = d.quitting || !busy // nothing may connect from here
	d.mu.Unlock()
	if !busy {
		go now()
		return
	}
	go d.confirm(d.tr("Genstart i den nye version?", "Restart in the new version?"), d.tr("Genstart", "Restart"), now)
}

func (d *desktop) setQuitting(on bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.quitting = on
}

func (d *desktop) shutdown() {
	if d.update != nil {
		d.update.Close()
	}
	if d.tftp != nil {
		d.tftp.Stop()
	}
	if d.net != nil {
		d.net.Close()
	}
	if d.core != nil {
		d.core.Close()
	}
}

func (d *desktop) tr(da, en string) string {
	if d.lang.Load() == "en" {
		return en
	}
	return da
}

// updateMenu builds the menu in the chosen language and with the functions that
// are on, if either has changed.
func (d *desktop) updateMenu() {
	p, err := d.system.Preferences(context.Background())
	if err != nil {
		slog.Error("read preferences", "error", err)
	}
	l, off := p.Spoken(), strings.Join(p.Off, " ")
	if was, _ := d.off.Swap(off).(string); d.lang.Swap(l) == l && was == off {
		return
	}
	m := d.menu()
	d.app.Menu.Set(m)
	for _, w := range d.app.Window.GetAll() {
		if w, ok := w.(*application.WebviewWindow); ok {
			w.SetMenu(m)
		}
	}
}

// startHelp explains a failure to start in words the user can act on.
func startHelp(err error) string {
	if runtime.GOOS == "windows" && strings.Contains(strings.ToLower(err.Error()), "webview2") {
		return "GeekTerm needs the Microsoft Edge WebView2 Runtime, which is missing or damaged.\n\nInstall it from https://go.microsoft.com/fwlink/p/?LinkId=2124703 and start GeekTerm again.\n\n" + err.Error()
	}
	return err.Error()
}

func fatal(err error) {
	showError(startHelp(err))
	log.Fatal(err)
}

// logOutput is standard error, or a file on Windows, where a windowed program
// has no standard error. The file starts over when it passes 1 MB.
func logOutput(dir string) io.Writer {
	if runtime.GOOS != "windows" {
		return os.Stderr
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return io.Discard
	}
	name, mode := filepath.Join(dir, "geekterm.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY
	if st, err := os.Stat(name); err == nil && st.Size() > 1<<20 {
		mode |= os.O_TRUNC
	}
	f, err := os.OpenFile(name, mode, 0o600)
	if err != nil {
		return io.Discard
	}
	return f
}

// instanceSuffix lets a separate data directory run side by side (testing).
func instanceSuffix() string {
	if d := os.Getenv("GEEKTERM_DATA_DIR"); d != "" {
		out := []rune{}
		for _, r := range d {
			if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
				out = append(out, r)
			}
		}
		if len(out) > 40 {
			out = out[len(out)-40:]
		}
		return "dev" + string(out)
	}
	return "desktop"
}
