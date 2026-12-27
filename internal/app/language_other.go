//go:build !darwin && !windows

package app

import (
	"os"
	"strings"
)

// LC_ALL is above all, and LANGUAGE is a list that only counts when the
// locale is not C.
func preferredLanguages() []string {
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := os.Getenv(k); v != "" {
			if v == "C" || v == "POSIX" || strings.HasPrefix(v, "C.") {
				return nil
			}
			return append(strings.Split(os.Getenv("LANGUAGE"), ":"), v)
		}
	}
	return nil
}
