//go:build !windows

package files

import "syscall"

// room is how much can still be written in a folder, or -1 when nobody knows.
func room(dir string) int64 {
	var s syscall.Statfs_t
	if syscall.Statfs(dir, &s) != nil {
		return -1
	}
	return int64(min(uint64(s.Bavail), 1<<40)) * int64(s.Bsize)
}
