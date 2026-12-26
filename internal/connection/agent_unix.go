//go:build !windows

package connection

import (
	"io"
	"net"
)

func dialAgent(path string) (io.ReadWriteCloser, error) { return net.Dial("unix", path) }
