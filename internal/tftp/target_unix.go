//go:build darwin || linux

package tftp

import (
	"net"
	"net/netip"

	"golang.org/x/sys/unix"
)

const haveTarget = true

// wantTarget asks the system to tell which address each packet was sent to.
func wantTarget(c *net.UDPConn) {
	if raw, err := c.SyscallConn(); err == nil {
		// This fails for a socket that is IPv4 only, whose address is known.
		raw.Control(func(fd uintptr) { unix.SetsockoptInt(int(fd), unix.IPPROTO_IPV6, unix.IPV6_RECVPKTINFO, 1) })
	}
}

func target(more []byte) netip.Addr {
	list, err := unix.ParseSocketControlMessage(more)
	if err != nil {
		return netip.Addr{}
	}
	for _, m := range list {
		if m.Header.Level == unix.IPPROTO_IPV6 && m.Header.Type == unix.IPV6_PKTINFO && len(m.Data) >= 16 {
			a, _ := netip.AddrFromSlice(m.Data[:16])
			return a
		}
	}
	return netip.Addr{}
}
