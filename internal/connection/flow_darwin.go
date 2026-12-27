package connection

import "golang.org/x/sys/unix"

const getTermios, setTermios = unix.TIOCGETA, unix.TIOCSETA

// resume starts an output that XOFF has stopped. Turning XON/XOFF off does not.
func resume(fd int) { _ = unix.IoctlSetInt(fd, unix.TIOCSTART, 0) }
