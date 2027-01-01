package main

import (
	"log/slog"
	"os"
	"runtime"
	"strings"

	"github.com/geekterm/geekterm/internal/app"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// shortcut picks the key for the platform. Outside macOS a plain Ctrl+letter
// belongs to the program in the terminal: Ctrl+C interrupts, Ctrl+R searches
// the history. A menu shortcut would take the key before the terminal sees
// it, so only Ctrl+Shift and keys that terminals leave alone are used there.
// Punctuation does not work in menus on Windows; the page handles zoom.
func shortcut(mac, other string) string {
	if runtime.GOOS == "darwin" {
		return mac
	}
	return other
}

// send passes a menu choice to the window in use. No window is current while
// another application is in front, so then the newest one gets it. macOS keeps
// running without windows; a choice that makes sense there opens one.
func (d *desktop) send(action string) {
	w := d.app.Window.Current()
	if w == nil {
		for _, x := range d.app.Window.GetAll() {
			if w == nil || x.ID() > w.ID() {
				w = x
			}
		}
	}
	if w != nil {
		w.EmitEvent("menu", action)
		if strings.HasPrefix(action, "open:") {
			w.Focus() // it comes from another program
		}
		return
	}
	if strings.HasPrefix(action, "open:") {
		d.newWindow(action)
		return
	}
	switch action {
	case "new-session", "new-folder", "quick", "local", "credentials", "keys", "hostkeys", "proxies", "inventory", "schedules", "startup", "backup", "restore", "settings", "search", "commands", "highlight", "key-map", "layouts", "scratchpad", "scripts", "configs", "tftp", "network", "measure", "lock-setup", "schemes", "palette", "import", "import-openssh", "import-putty", "templates", "export", "report", "data", "sync", "welcome", "update":
		d.newWindow(action)
	}
}

// showLogs opens the log folder in the file manager.
func (d *desktop) showLogs() { d.showFolder(d.core.Engine.LogDir()) }

func (d *desktop) showFolder(dir string) {
	err := os.MkdirAll(dir, 0o700)
	if err == nil {
		err = d.app.Env.OpenFileManager(dir, false)
	}
	if err != nil {
		slog.Error("open a folder", "error", err)
	}
}

// firstMenu is for the window that is shown before the data is open. It has what
// is needed to paste a password.
func (d *desktop) firstMenu() *application.Menu {
	d.lang.Store(app.SystemLanguage())
	m := d.app.NewMenu()
	if runtime.GOOS == "darwin" {
		m.AddRole(application.AppMenu)
		d.editRoles(m.AddSubmenu(d.tr("Rediger", "Edit")))
		d.systemLabels(m)
	}
	return m
}

// systemLabels puts the system's own items on a Mac in the chosen language. They
// come in English, with the name of the program where it belongs.
func (d *desktop) systemLabels(m *application.Menu) {
	if d.lang.Load() == "en" {
		return
	}
	for role, label := range map[application.Role]string{
		application.About: d.tr("Om GeekTerm", "About GeekTerm"), application.ServicesMenu: d.tr("Tjenester", "Services"),
		application.Hide: d.tr("Skjul GeekTerm", "Hide GeekTerm"), application.HideOthers: d.tr("Skjul andre", "Hide Others"),
		application.UnHide: d.tr("Vis alle", "Show All"), application.Quit: d.tr("Slut GeekTerm", "Quit GeekTerm"),
		application.WindowMenu: d.tr("Vindue", "Window"), application.Minimise: d.tr("Minimer", "Minimize"),
		application.Zoom: d.tr("Zoom", "Zoom"), application.Front: d.tr("Anbring alle forrest", "Bring All to Front"),
	} {
		if it := m.FindByRole(role); it != nil {
			it.SetLabel(label)
		}
	}
}

// editRoles adds the system's own items, so they also work in text fields.
func (d *desktop) editRoles(e *application.Menu) {
	for _, r := range []struct {
		role   application.Role
		en, da string
	}{
		{application.Undo, "Undo", "Fortryd"}, {application.Redo, "Redo", "Gentag"}, {application.Cut, "Cut", "Klip"},
		{application.Copy, "Copy", "Kopiér"}, {application.Paste, "Paste", "Indsæt"}, {application.SelectAll, "Select All", "Vælg alt"},
	} {
		e.AddRole(r.role)
		if it := e.FindByLabel(r.en); it != nil {
			it.SetLabel(d.tr(r.da, r.en))
		}
	}
}

// functions has the lines of the menu that belong to a function the user can turn
// off. They are not in the menu then.
var functions = map[string]string{
	"Files (SFTP and SCP)":                         "files",
	"Send or Receive a File Through the Terminal…": "modem",
	"TFTP Server…":                                 "tftp",
	"Network Tools…":                               "network",
	"Ping Graph, MTR and iperf3":                   "network",
	"Saved Commands…":                              "commands",
	"Scripts":                                      "scripts",
	"Configurations":                               "configs",
	"Scheduled Reading…":                           "schedules",
	"Get Equipment from Servers and Labs…":         "inventory",
	"Scratchpad":                                   "scratchpad",
	"Show Folder with Script Files":                "scripts",
}

func (d *desktop) menu() *application.Menu {
	mac := runtime.GOOS == "darwin"
	m := d.app.NewMenu()
	item := func(to *application.Menu, da, en, key string, do func()) {
		if d.core.Off(functions[en]) {
			return
		}
		it := to.Add(d.tr(da, en)).OnClick(func(*application.Context) {
			if !d.core.Locked() || en == "Quit" {
				do()
			}
		})
		if key != "" {
			it.SetAccelerator(key)
		}
	}
	send := func(action string) func() { return func() { d.send(action) } }

	if mac { // these are in the menu of the program there
		a := m.AddSubmenu("GeekTerm")
		a.AddRole(application.About)
		item(a, "Søg efter ny version…", "Check for Updates…", "", send("update"))
		a.AddSeparator()
		item(a, "Indstillinger…", "Settings…", "Cmd+,", send("settings"))
		a.AddSeparator()
		a.AddRole(application.ServicesMenu)
		a.AddSeparator()
		a.AddRole(application.Hide)
		a.AddRole(application.HideOthers)
		a.AddRole(application.UnHide)
		a.AddSeparator()
		a.AddRole(application.Quit)
	}
	f := m.AddSubmenu(d.tr("Arkiv", "File"))
	item(f, "Ny session…", "New Session…", shortcut("Cmd+N", "Ctrl+Shift+N"), send("new-session"))
	item(f, "Ny mappe…", "New Folder…", "", send("new-folder"))
	item(f, "Hurtig forbindelse…", "Quick Connect…", shortcut("Cmd+K", "Ctrl+Shift+K"), send("quick"))
	item(f, "Ny lokal terminal", "New Local Terminal", shortcut("Cmd+T", "Ctrl+Shift+T"), send("local"))
	item(f, "Ping-graf, MTR og iperf3", "Ping Graph, MTR and iperf3", "", send("measure"))
	item(f, "Nyt vindue", "New Window", shortcut("Cmd+Shift+N", "Ctrl+Shift+Y"), func() { d.newWindow("") })
	f.AddSeparator()
	item(f, "Loginprofiler…", "Credential Profiles…", "", send("credentials"))
	item(f, "Glem indtastede adgangskoder", "Forget Typed Passwords", "", func() {
		d.core.Lock() // here, as the page may be busy; it only tells that it is done
		d.send("forgot")
	})
	item(f, "Lås GeekTerm", "Lock GeekTerm", shortcut("Cmd+Shift+L", "Ctrl+Shift+Q"), func() {
		// Not through the page, which may be busy or show a dialog.
		if d.core.LockApp() != nil {
			d.send("lock-setup")
		}
	})
	item(f, "SSH-nøgler…", "SSH Keys…", "", send("keys"))
	item(f, "Værtsnøgler…", "Host Keys…", "", send("hostkeys"))
	item(f, "Proxyer…", "Proxies…", "", send("proxies"))
	f.AddSeparator()
	item(f, "Skabeloner…", "Templates…", "", send("templates"))
	item(f, "Importér sessioner…", "Import Sessions…", "", send("import"))
	item(f, "Importér fra OpenSSH…", "Import from OpenSSH…", "", send("import-openssh"))
	item(f, "Importér fra PuTTY…", "Import from PuTTY…", "", send("import-putty"))
	item(f, "Hent udstyr fra servere og labs…", "Get Equipment from Servers and Labs…", "", send("inventory"))
	item(f, "Eksportér alle sessioner…", "Export All Sessions…", "", send("export"))
	item(f, "Sikkerhedskopiér database…", "Back Up Database…", "", send("backup"))
	item(f, "Gendan sikkerhedskopi…", "Put Back a Backup…", "", send("restore"))
	item(f, "Data på denne computer…", "Data on This Computer…", "", send("data"))
	item(f, "Synkronisér med andre computere…", "Synchronise with Other Computers…", "", send("sync"))
	f.AddSeparator()
	if !mac {
		item(f, "Indstillinger…", "Settings…", "", send("settings")) // Ctrl+, is in the page
		item(f, "Søg efter ny version…", "Check for Updates…", "", send("update"))
		f.AddSeparator()
	}
	item(f, "Luk terminal", "Close Terminal", shortcut("Cmd+W", "Ctrl+Shift+W"), send("close"))
	if !mac {
		item(f, "Afslut", "Quit", "", d.app.Quit)
	}

	e := m.AddSubmenu(d.tr("Rediger", "Edit"))
	if mac {
		d.editRoles(e)
	} else {
		// Not the built-in items: their paste skips the check for commands
		// that would run at once, and their copy does not see the terminal.
		item(e, "Kopiér", "Copy", "Ctrl+Shift+C", send("copy"))
		item(e, "Indsæt", "Paste", "Ctrl+Shift+V", send("paste"))
	}

	t := m.AddSubmenu("Terminal")
	item(t, "Søg i terminal…", "Find in Terminal…", shortcut("Cmd+F", "Ctrl+Shift+F"), send("find"))
	item(t, "Ryd skærm og historik", "Clear Screen and Scrollback", shortcut("Cmd+Shift+K", "Ctrl+Shift+L"), send("clear"))
	item(t, "Redigér denne session…", "Edit This Session…", "", send("edit-session"))
	item(t, "Forbind igen", "Reconnect", shortcut("Cmd+R", "Ctrl+Shift+R"), send("reconnect"))
	item(t, "Afbryd", "Disconnect", "", send("disconnect"))
	item(t, "Send Break", "Send Break", "", send("break"))
	t.AddSeparator()
	item(t, "Start eller stop log", "Start or Stop Log", shortcut("Cmd+L", "Ctrl+Shift+G"), send("log"))
	item(t, "Sæt log på pause eller fortsæt", "Pause or Resume Log", "", send("log-pause"))
	item(t, "Vis logmappe", "Show Log Folder", "", func() { d.showLogs() })
	t.AddSeparator()
	item(t, "Filer (SFTP og SCP)", "Files (SFTP and SCP)", shortcut("Cmd+E", "Ctrl+Shift+U"), send("files"))
	item(t, "Send eller modtag fil gennem terminalen…", "Send or Receive a File Through the Terminal…", "", send("modem"))
	item(t, "TFTP-server…", "TFTP Server…", "", send("tftp"))
	item(t, "Netværksværktøjer…", "Network Tools…", "", send("network"))
	item(t, "Vis kommandolinje", "Show Command Line", shortcut("Cmd+J", "Ctrl+Shift+J"), send("command-bar"))
	item(t, "Gemte kommandoer…", "Saved Commands…", "", send("commands"))
	item(t, "Scripts", "Scripts", "", send("scripts"))
	item(t, "Konfigurationer", "Configurations", "", send("configs"))
	item(t, "Planlagt hentning…", "Scheduled Reading…", "", send("schedules"))
	item(t, "Vis mappe med filer fra scripts", "Show Folder with Script Files", "", func() { d.showFolder(d.core.Scripts.Dir()) })
	item(t, "Tastaturgenveje…", "Keyboard Shortcuts…", "", send("key-map"))
	item(t, "Fremhævning…", "Highlighting…", "", send("highlight"))
	t.AddSeparator()
	item(t, "Del til højre", "Split Right", shortcut("Cmd+D", "Ctrl+Shift+D"), send("split-right"))
	item(t, "Del nedad", "Split Down", shortcut("Cmd+Shift+D", "Ctrl+Shift+E"), send("split-down"))
	item(t, "Næste rude", "Next Pane", shortcut("Cmd+]", "Ctrl+Shift+O"), send("next-pane"))
	w := t.AddSubmenu(d.tr("Flyt og stil op", "Move and Arrange"))
	item(w, "Vis alene, eller alle", "Show Alone, or All", "", send("pane-alone"))
	item(w, "Egen fane", "Tab of Its Own", "", send("pane-tab"))
	item(w, "Eget vindue", "Window of Its Own", "", send("pane-window"))
	w.AddSeparator()
	item(w, "Flyt til venstre", "Move Left", "", send("pane-left"))
	item(w, "Flyt til højre", "Move Right", "", send("pane-right"))
	item(w, "Flyt op", "Move Up", "", send("pane-up"))
	item(w, "Flyt ned", "Move Down", "", send("pane-down"))
	w.AddSeparator()
	item(w, "Gitter", "Grid", "", send("arrange-grid"))
	item(w, "Ved siden af hinanden", "Side by Side", "", send("arrange-row"))
	item(w, "Over hinanden", "On Top of Each Other", "", send("arrange-col"))
	item(w, "Fortryd flytningen", "Undo the Move", "", send("undo-move"))
	w.AddSeparator()
	item(w, "Panelet til den anden side", "Panel to the Other Side", "", send("panel-side"))

	v := m.AddSubmenu(d.tr("Vis", "View"))
	item(v, "Sessionsliste", "Session List", shortcut("Cmd+B", "Ctrl+Shift+B"), send("sidebar"))
	item(v, "Søg i sessioner", "Search Sessions", shortcut("Cmd+P", "Ctrl+Shift+P"), send("search"))
	item(v, "Kommandopalet…", "Command Palette…", shortcut("Cmd+Shift+P", "Ctrl+Shift+A"), send("palette"))
	item(v, "Åbne terminaler…", "Open Terminals…", shortcut("Cmd+Shift+O", "Ctrl+Shift+I"), send("open-list"))
	item(v, "Opstillinger…", "Layouts…", "", send("layouts"))
	item(v, "Notesblok", "Scratchpad", "", send("scratchpad"))
	v.AddSeparator()
	item(v, "Næste område", "Next Area", shortcut("Cmd+F6", "Ctrl+F6"), send("next-area"))
	item(v, "Næste fane", "Next Tab", shortcut("Cmd+Shift+]", "Ctrl+Page Down"), send("next-tab"))
	item(v, "Forrige fane", "Previous Tab", shortcut("Cmd+Shift+[", "Ctrl+Page Up"), send("prev-tab"))
	v.AddSeparator()
	item(v, "Større tekst", "Larger Text", shortcut("Cmd+=", ""), send("zoom-in"))
	item(v, "Mindre tekst", "Smaller Text", shortcut("Cmd+-", ""), send("zoom-out"))
	if mac {
		m.AddRole(application.WindowMenu)
	}
	h := m.AddSubmenu(d.tr("Hjælp", "Help"))
	item(h, "De første trin…", "First Steps…", "", send("welcome"))
	item(h, "Rapportér en fejl…", "Report a Bug…", "", send("report"))
	if mac {
		d.systemLabels(m)
	}
	return m
}
