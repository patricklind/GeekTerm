package main

import (
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// The system's own items come in English, also when the rest is in Danish.
func TestSystemItemsInTheChosenLanguage(t *testing.T) {
	d := &desktop{app: application.New(application.Options{Name: "GeekTerm"})}
	for lang, want := range map[string][3]string{
		"da": {"Om GeekTerm", "Vindue", "Anbring alle forrest"},
		"de": {"Über GeekTerm", "Fenster", "Alle nach vorne bringen"},
		"en": {"About GeekTerm", "Window", "Bring All to Front"},
	} {
		d.lang.Store(lang)
		m := application.NewMenu()
		m.AddRole(application.AppMenu)
		m.AddRole(application.WindowMenu)
		d.systemLabels(m)
		for i, role := range []application.Role{application.About, application.WindowMenu, application.Front} {
			if it := m.FindByRole(role); it == nil || it.Label() != want[i] {
				t.Errorf("%s: %v, want %q", lang, it, want[i])
			}
		}
	}
}
