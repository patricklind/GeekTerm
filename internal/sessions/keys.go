package sessions

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// Key makes a key in a terminal do something else.
type Key struct {
	Key string `json:"key"` // such as Ctrl+Shift+KeyA, by the place on the keyboard
	// Menu is something in the menu, "" for a text, KeyScript or KeyUsual.
	Menu string `json:"menu"`
	Text string `json:"text"` // with \r, \n, \t, \e and \\, or the name of a script
}

const (
	KeyScript = "run-script"
	// KeyUsual gives a key back what it does without any mapping.
	KeyUsual = "as-usual"
)

var (
	keyName  = regexp.MustCompile(`^(Ctrl\+)?(Alt\+)?(Shift\+)?(Meta\+)?[A-Za-z0-9]{1,20}$`)
	menuName = regexp.MustCompile(`^[a-z-]{1,30}$`)
)

// CheckKeys checks a list from the user. Which keys are needed for writing is
// left to the interface, which knows the keyboard.
func CheckKeys(list []Key) error {
	if len(list) > 200 {
		return errors.New("too many keys")
	}
	for i, k := range list {
		if !keyName.MatchString(k.Key) || (k.Menu != "" && !menuName.MatchString(k.Menu)) {
			return errors.New("the key is not valid")
		}
		if slices.ContainsFunc(list[:i], func(x Key) bool { return x.Key == k.Key }) {
			return errors.New("the same key is used twice")
		}
		// A text of spaces is fine.
		if k.Text == "" && (k.Menu == "" || k.Menu == KeyScript) {
			return errors.New("a field is empty")
		}
		if len(k.Text) > 4096 || strings.ContainsFunc(k.Text, unicode.IsControl) {
			return errors.New("a field is too long or contains control characters")
		}
	}
	return nil
}
