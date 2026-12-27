package app

import "golang.org/x/sys/windows"

func preferredLanguages() []string {
	l, _ := windows.GetUserPreferredUILanguages(windows.MUI_LANGUAGE_NAME)
	return l
}
