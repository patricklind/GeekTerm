//go:build !windows

package connection

import (
	"go.bug.st/serial"
	"golang.org/x/sys/unix"
)

func setFlow(p serial.Port, m *serial.Mode, flow string) error {
	fd, err := portHandle(p)
	if err != nil {
		return err
	}
	s, err := unix.IoctlGetTermios(int(fd), getTermios)
	if err != nil {
		return err
	}
	s.Cflag &^= unix.CRTSCTS
	s.Iflag &^= unix.IXON | unix.IXOFF | unix.IXANY
	switch flow {
	case FlowHardware:
		s.Cflag |= unix.CRTSCTS
	case FlowSoftware:
		s.Iflag |= unix.IXON | unix.IXOFF
		s.Cc[unix.VSTART], s.Cc[unix.VSTOP] = 0x11, 0x13
	}
	if err := unix.IoctlSetTermios(int(fd), setTermios, s); err != nil {
		// macOS does not take back a speed that is not among the usual ones.
		s.Ispeed, s.Ospeed = unix.B9600, unix.B9600
		if err := unix.IoctlSetTermios(int(fd), setTermios, s); err != nil {
			return err
		}
	}
	if flow != FlowSoftware {
		resume(int(fd))
	}
	return p.SetMode(m) // an unusual speed is lost above
}
