//go:build darwin || linux

package app

import (
	"runtime"
	"slices"
	"syscall"
)

func onNetwork(dir string) bool {
	var s syscall.Statfs_t
	if syscall.Statfs(existing(dir), &s) != nil {
		return false
	}
	if runtime.GOOS == "darwin" {
		const local = 0x1000 // MNT_LOCAL
		return uint64(s.Flags)&local == 0
	}
	// NFS, SMB, SMB 2 and CIFS.
	return slices.Contains([]uint32{0x6969, 0x517b, 0xfe534d42, 0xff534d42}, uint32(s.Type))
}
