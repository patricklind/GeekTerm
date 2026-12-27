package app

import (
	"strings"
	"sync"
)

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
		switch l = strings.ToLower(strings.TrimSpace(l)); l {
		case "da", "en":
			return l
		}
	}
	return "en"
}

// Spoken is the language to use: da or en.
func (p Preferences) Spoken() string {
	if p.Language == "system" {
		return SystemLanguage()
	}
	return p.Language
}
