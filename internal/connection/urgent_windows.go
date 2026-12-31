package connection

import (
	"syscall"

	"golang.org/x/sys/windows"
)

const soOOBInline = 0x0100 // SO_OOBINLINE in winsock2.h

// keepUrgent is explained in urgent_unix.go.
func keepUrgent(_, _ string, c syscall.RawConn) error {
	return c.Control(func(fd uintptr) { _ = windows.SetsockoptInt(windows.Handle(fd), windows.SOL_SOCKET, soOOBInline, 1) })
}
