package nettools

import "syscall"

// largest is the setting of the system without the header.
func largest() int {
	n, err := syscall.SysctlUint32("net.inet.raw.maxdgram")
	if err != nil || n < 8 {
		n = 8192
	}
	return int(n) - 8
}
