//go:build !darwin && !linux

package tftp

import (
	"net"
	"net/netip"
)

const haveTarget = false

// Here the system chooses the address that answers come from.
func wantTarget(*net.UDPConn) {}

func target([]byte) netip.Addr { return netip.Addr{} }
