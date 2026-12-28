package connection

import "golang.org/x/sys/unix"

const getTermios, setTermios = unix.TCGETS, unix.TCSETS

// resume has nothing to do: Linux starts the output when XON/XOFF is turned off.
func resume(int) {}
