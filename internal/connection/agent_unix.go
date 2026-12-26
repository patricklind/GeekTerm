//go:build !windows

package connection

import "net"

func dialAgent(path string) (net.Conn, error) { return net.Dial("unix", path) }
