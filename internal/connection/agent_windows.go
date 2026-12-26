package connection

import (
	"errors"
	"net"
)

// The Windows agent listens on a named pipe, which needs its own dialer.
func dialAgent(string) (net.Conn, error) {
	return nil, errors.New("SSH agent is not implemented on Windows yet")
}
