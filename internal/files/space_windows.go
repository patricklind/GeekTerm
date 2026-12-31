package files

import (
	"math"

	"golang.org/x/sys/windows"
)

// room is how much can still be written in a folder, or -1 when nobody knows.
func room(dir string) int64 {
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return -1
	}
	var free uint64
	if windows.GetDiskFreeSpaceEx(p, &free, nil, nil) != nil {
		return -1
	}
	return int64(min(free, math.MaxInt64))
}
