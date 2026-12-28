package main

import (
	"strconv"
	"sync"
)

// attention shows on the icon of GeekTerm that something has happened. It needs
// neither a permission nor a signature, as the notification centre of macOS
// does.
type attention struct {
	d *desktop

	mu sync.Mutex
	n  int
}

func (a *attention) Away() bool {
	for _, w := range a.d.app.Window.GetAll() {
		if w.IsFocused() {
			return false
		}
	}
	return true
}

// Draw makes the icon jump once in the Dock, with a number on it, or the button
// on the taskbar flash until the window is opened.
func (a *attention) Draw(window uint) {
	if w, ok := a.d.app.Window.GetByID(window); ok {
		w.Flash(true)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.n++
	badge(strconv.Itoa(a.n))
}

// seen is called when a window gets the focus. It may be the main thread, which
// the number needs, so it does not wait.
func (a *attention) seen() {
	go func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.n > 0 {
			a.n = 0
			badge("")
		}
	}()
}
