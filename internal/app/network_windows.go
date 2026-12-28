package app

import (
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

func onNetwork(dir string) bool {
	v := filepath.VolumeName(dir)
	if strings.HasPrefix(v, `\\`) {
		return true
	}
	p, err := windows.UTF16PtrFromString(v + `\`)
	return err == nil && windows.GetDriveType(p) == windows.DRIVE_REMOTE
}
