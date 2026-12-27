//go:build !windows

package update

import "syscall"

func writable(path string) bool { return syscall.Access(path, 2) == nil } // W_OK
