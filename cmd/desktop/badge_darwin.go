package main

import (
	"log/slog"

	"github.com/wailsapp/wails/v3/pkg/services/dock"
)

var icon = dock.New()

// badge writes on the icon in the Dock; "" takes it away. It waits for the main
// thread, and must not be called from there.
func badge(text string) {
	err := error(nil)
	if text == "" {
		err = icon.RemoveBadge()
	} else {
		err = icon.SetBadge(text)
	}
	if err != nil {
		slog.Warn("icon in the Dock", "error", err)
	}
}
