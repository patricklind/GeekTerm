package main

import (
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestTabReachesTheButtonsOnAMac(t *testing.T) {
	if tab := windowOptions("/").Mac.WebviewPreferences.TabFocusesLinks; !tab.IsSet() || !tab.Get() {
		t.Error("Tab passes by the buttons")
	}
}

func TestPlaceOnTheScreen(t *testing.T) {
	b := application.Rect{X: 100, Y: 50, Width: 1000, Height: 628} // a title of 28
	for _, c := range []struct{ x, y, w, h, wantX, wantY float64 }{
		{0, 0, 1000, 600, 100, 78},
		{1200, -10, 1000, 600, 1300, 68},
		{500, 300, 500, 300, 1100, 678}, // zoomed to 200 %
	} {
		if p := place(b, c.x, c.y, c.w, c.h); p.X != int(c.wantX) || p.Y != int(c.wantY) {
			t.Errorf("%+v: %+v", c, p)
		}
	}
}
