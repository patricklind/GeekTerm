package app

import (
	"slices"
	"strings"
	"sync"
)

// Languages are those of the interface, as they are saved. Their texts are in
// frontend/src/i18n.ts and frontend/src/lang, and for the menus in cmd/desktop/lang.
var Languages = []string{"en", "da", "sv", "nb", "fi", "is", "fo", "de", "fr", "es", "it", "nl", "pl", "pt"}

// SystemLanguage is the one of the interface's languages that comes first in
// what the user has chosen for the computer. It is read once, so that the
// windows and the menu agree.
var SystemLanguage = sync.OnceValue(func() string { return spoken(preferredLanguages()) })

// spoken understands both da-DK and da_DK.UTF-8.
func spoken(prefer []string) string {
	for _, l := range prefer {
		if i := strings.IndexAny(l, "-_.@"); i >= 0 {
			l = l[:i]
		}
		if l = strings.ToLower(strings.TrimSpace(l)); l == "no" || l == "nn" { // whoever reads one kind of Norwegian reads the other
			l = "nb"
		}
		if slices.Contains(Languages, l) {
			return l
		}
	}
	return "en"
}

// Spoken is the language to use, one of Languages.
func (p Preferences) Spoken() string {
	if p.Language == "system" {
		return SystemLanguage()
	}
	return p.Language
}
