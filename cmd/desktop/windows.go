package main

import (
	"errors"
	"slices"

	"github.com/geekterm/geekterm/internal/app"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// desk is what moving terminals between windows needs to know of them.
type desk struct{ d *desktop }

// windowOptions is how every window begins.
func windowOptions(url string) application.WebviewWindowOptions {
	return application.WebviewWindowOptions{
		Title: "GeekTerm", Width: 1280, Height: 800, MinWidth: 720, MinHeight: 440,
		URL: url, BackgroundColour: application.NewRGB(13, 19, 27),
		DefaultContextMenuDisabled: true, UseApplicationMenu: true, EnableFileDrop: true,
		// Without it Tab passes by buttons and tick boxes on a Mac, unless the
		// system is set to something else, so that nothing could be confirmed.
		Mac: application.MacWindow{WebviewPreferences: application.MacWebviewPreferences{TabFocusesLinks: application.Enabled}},
	}
}

// used notes that a window came to the front.
func (d *desktop) used(id uint) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.order = append(slices.DeleteFunc(d.order, func(x uint) bool { return x == id }), id)
}

func (k desk) New(from uint, at *app.Spot) uint {
	w := k.d.newWindow("")
	if at == nil {
		if old, ok := k.d.app.Window.GetByID(from); ok {
			x, y := old.Position()
			at = &app.Spot{X: x + 40, Y: y + 40}
		}
	}
	if at != nil && k.onScreen(*at) {
		w.SetPosition(at.X, at.Y)
	}
	w.Focus()
	return w.ID()
}

// onScreen keeps the title of a window where it can be taken hold of.
func (k desk) onScreen(at app.Spot) bool {
	return slices.ContainsFunc(k.d.app.Screen.GetAll(), func(s *application.Screen) bool {
		return s.WorkArea.Contains(application.Point{X: at.X + 100, Y: at.Y + 10})
	})
}

func (k desk) Give(to uint, parcel string) error {
	w, ok := k.d.app.Window.GetByID(to)
	if !ok {
		return errors.New("the window is not there any more")
	}
	w.EmitEvent("arrive", parcel)
	w.Focus()
	return nil
}

func (k desk) Rename(id uint, name string) {
	if w, ok := k.d.app.Window.GetByID(id); ok {
		if name != "" {
			name += " – "
		}
		w.SetTitle(name + "GeekTerm")
	}
}

func (k desk) Under(from uint, x, y, width, height float64) (uint, app.Spot) {
	w, ok := k.d.app.Window.GetByID(from)
	if !ok || width <= 0 || height <= 0 {
		return 0, app.Spot{}
	}
	at := place(w.Bounds(), x, y, width, height)
	k.d.mu.Lock()
	order := slices.Clone(k.d.order)
	k.d.mu.Unlock()
	slices.Reverse(order)
	for _, id := range order {
		if id == from {
			continue
		}
		if o, ok := k.d.app.Window.GetByID(id); ok && o.IsVisible() && !o.IsMinimised() && o.Bounds().Contains(at) {
			return id, app.Spot{X: at.X, Y: at.Y}
		}
	}
	// So that the pointer has hold of the title of the new window.
	return 0, app.Spot{X: at.X - 140, Y: at.Y - 14}
}

// place turns a point in the page into one on the screen. The page may be
// zoomed, and the title of the window is above it.
func place(b application.Rect, x, y, width, height float64) application.Point {
	zoom := float64(b.Width) / width
	return application.Point{X: b.X + int(x*zoom), Y: b.Y + b.Height - int((height-y)*zoom)}
}
