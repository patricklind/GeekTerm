//go:build !windows

package connection

import (
	"syscall"

	"golang.org/x/sys/unix"
)

// keepUrgent leaves urgent bytes in their place. A Telnet server sends IAC DM
// when it throws output away, with DM as an urgent byte. The system takes such a
// byte out, and IAC would then change the meaning of the one after it.
func keepUrgent(_, _ string, c syscall.RawConn) error {
	// It works without this for all but that, so a refusal is no reason to stop.
	return c.Control(func(fd uintptr) { _ = unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_OOBINLINE, 1) })
}
