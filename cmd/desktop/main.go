// Command desktop is the GeekTerm application.
package main

import (
	"context"
	"log"
	"log/slog"
	"net/http"
	"os"
	"runtime"

	"github.com/geekterm/geekterm/frontend"
	"github.com/geekterm/geekterm/internal/app"
	"github.com/wailsapp/wails/v3/pkg/application"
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
	dir, err := app.DataDir()
	if err != nil {
		log.Fatal(err)
	}
	var core *app.Core
	var wails *application.App
	newWindow := func() {
		wails.Window.NewWithOptions(application.WebviewWindowOptions{
			Title: "GeekTerm", Width: 1280, Height: 800, MinWidth: 720, MinHeight: 440,
			URL: "/", BackgroundColour: application.NewRGB(20, 27, 37),
			DefaultContextMenuDisabled: true, UseApplicationMenu: true,
		})
	}
	// Assigned before New so a second launch can never open the database twice:
	// New exits the process when another instance is running.
	opts := application.Options{
		Name:        "GeekTerm",
		Description: "Terminal for network engineers · " + app.Version,
		Logger:      slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn})),
		Assets:      application.AssetOptions{Handler: application.AssetFileServerFS(frontend.Assets), Middleware: headers, DisableLogging: true},
		Mac:         application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: false},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID:               "io.github.geekterm." + instanceSuffix(),
			OnSecondInstanceLaunch: func(application.SecondInstanceData) { newWindow() },
		},
		OnShutdown: func() {
			if core != nil {
				core.Close()
			}
		},
	}
	wails = application.New(opts)
	core, err = app.NewCore(context.Background(), dir)
	if err != nil {
		wails.Dialog.Error().SetTitle("GeekTerm").SetMessage(err.Error()).Show()
		log.Fatal(err)
	}
	wails.RegisterService(application.NewService(app.NewSessionService(core)))
	wails.RegisterService(application.NewService(app.NewCredentialService(core)))
	wails.RegisterService(application.NewService(app.NewSystemService(core)))
	wails.HandleStream("terminal", func(c *application.StreamConn) {
		defer c.Close()
		core.Engine.Serve(c)
	})
	prefs, _ := app.NewSystemService(core).Preferences(context.Background())
	wails.Menu.Set(menu(wails, prefs.Language, newWindow))
	newWindow()
	if err := wails.Run(); err != nil {
		log.Fatal(err)
	}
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

func menu(a *application.App, lang string, newWindow func()) *application.Menu {
	tr := func(da, en string) string {
		if lang == "da" {
			return da
		}
		return en
	}
	send := func(action string) func(*application.Context) {
		return func(*application.Context) {
			if w := a.Window.Current(); w != nil {
				w.EmitEvent("menu", action)
			}
		}
	}
	m := a.NewMenu()
	if runtime.GOOS == "darwin" {
		m.AddRole(application.AppMenu)
	}
	f := m.AddSubmenu(tr("Arkiv", "File"))
	f.Add(tr("Ny session…", "New Session…")).SetAccelerator("CmdOrCtrl+N").OnClick(send("new-session"))
	f.Add(tr("Hurtig forbindelse…", "Quick Connect…")).SetAccelerator("CmdOrCtrl+K").OnClick(send("quick"))
	f.Add(tr("Ny lokal terminal", "New Local Terminal")).SetAccelerator("CmdOrCtrl+T").OnClick(send("local"))
	f.Add(tr("Nyt vindue", "New Window")).SetAccelerator("CmdOrCtrl+Shift+N").OnClick(func(*application.Context) { newWindow() })
	f.AddSeparator()
	f.Add(tr("Loginprofiler…", "Credential Profiles…")).OnClick(send("credentials"))
	f.Add(tr("Værtsnøgler…", "Host Keys…")).OnClick(send("hostkeys"))
	f.Add(tr("Sikkerhedskopier database…", "Back Up Database…")).OnClick(send("backup"))
	f.AddSeparator()
	f.Add(tr("Indstillinger…", "Settings…")).SetAccelerator("CmdOrCtrl+,").OnClick(send("settings"))
	f.AddSeparator()
	f.Add(tr("Luk terminal", "Close Terminal")).SetAccelerator("CmdOrCtrl+W").OnClick(send("close"))
	if runtime.GOOS != "darwin" {
		f.AddRole(application.Quit)
	}
	m.AddRole(application.EditMenu)
	t := m.AddSubmenu("Terminal")
	t.Add(tr("Søg i terminal…", "Find in Terminal…")).SetAccelerator("CmdOrCtrl+F").OnClick(send("find"))
	t.Add(tr("Ryd skærm og historik", "Clear Screen and Scrollback")).SetAccelerator("CmdOrCtrl+Shift+K").OnClick(send("clear"))
	t.Add(tr("Forbind igen", "Reconnect")).SetAccelerator("CmdOrCtrl+R").OnClick(send("reconnect"))
	t.AddSeparator()
	t.Add(tr("Del til højre", "Split Right")).SetAccelerator("CmdOrCtrl+D").OnClick(send("split-right"))
	t.Add(tr("Del nedad", "Split Down")).SetAccelerator("CmdOrCtrl+Shift+D").OnClick(send("split-down"))
	t.Add(tr("Næste rude", "Next Pane")).SetAccelerator("CmdOrCtrl+]").OnClick(send("next-pane"))
	v := m.AddSubmenu(tr("Vis", "View"))
	v.Add(tr("Sessionsliste", "Session List")).SetAccelerator("CmdOrCtrl+B").OnClick(send("sidebar"))
	v.Add(tr("Søg i sessioner", "Search Sessions")).SetAccelerator("CmdOrCtrl+P").OnClick(send("search"))
	v.AddSeparator()
	v.Add(tr("Næste fane", "Next Tab")).SetAccelerator("CmdOrCtrl+Shift+]").OnClick(send("next-tab"))
	v.Add(tr("Forrige fane", "Previous Tab")).SetAccelerator("CmdOrCtrl+Shift+[").OnClick(send("prev-tab"))
	v.AddSeparator()
	v.Add(tr("Større tekst", "Larger Text")).SetAccelerator("CmdOrCtrl+=").OnClick(send("zoom-in"))
	v.Add(tr("Mindre tekst", "Smaller Text")).SetAccelerator("CmdOrCtrl+-").OnClick(send("zoom-out"))
	m.AddRole(application.WindowMenu)
	return m
}
