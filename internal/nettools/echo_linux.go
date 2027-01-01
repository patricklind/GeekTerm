package nettools

import (
	"encoding/binary"
	"net/netip"

	"golang.org/x/sys/unix"
)

// The system writes a number of its own in the packets, and gives each socket
// only the answers to what it sent.
const ownID = false

// wantErrors asks for what the routers on the way say.
func wantErrors(fd int, v4 bool) error {
	// The second is how long the packet in the message is. Without it, which is
	// how older systems are, it is taken to be as short as it may be.
	if v4 {
		_ = unix.SetsockoptInt(fd, unix.IPPROTO_IP, unix.IP_RECVERR_RFC4884, 1)
		return unix.SetsockoptInt(fd, unix.IPPROTO_IP, unix.IP_RECVERR, 1)
	}
	_ = unix.SetsockoptInt(fd, unix.IPPROTO_IPV6, unix.IPV6_RECVERR_RFC4884, 1)
	return unix.SetsockoptInt(fd, unix.IPPROTO_IPV6, unix.IPV6_RECVERR, 1)
}

// earlier takes an error that an earlier packet left on the socket, and tells
// that it is worth trying again. It would stop the next packet too.
func earlier(fd int) bool {
	_, err := unix.GetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_ERROR)
	return err == nil
}

func (p *pinger) next(b, oob []byte) (id, seq uint16, a answer, more bool) {
	n, on, _, _, err := unix.Recvmsg(p.fd, b, oob, unix.MSG_ERRQUEUE|unix.MSG_DONTWAIT)
	if err != nil {
		return p.plainReply(b)
	}
	list, err := unix.ParseSocketControlMessage(oob[:on])
	if err != nil || n < 8 {
		return 0, 0, a, true
	}
	for _, m := range list {
		if x, ok := readError(m.Data); ok && (m.Header.Type == unix.IP_RECVERR || m.Header.Type == unix.IPV6_RECVERR) {
			// The system has taken the IP header off.
			at, short := int(binary.NativeEndian.Uint16(m.Data[12:])), whole-40
			if p.v4 {
				short = whole - 20
			}
			if at == 0 {
				at = short
			}
			if x.state == stateStep && at >= short && at < n {
				x.mpls = readLabels(b[at:n])
			}
			return 0, binary.BigEndian.Uint16(b[6:]), x, true // the start of what was sent
		}
	}
	return 0, 0, a, true
}

// readError reads a sock_extended_err and the address of who sent it.
func readError(d []byte) (a answer, ok bool) {
	if len(d) < 16+8 {
		return
	}
	origin, kind := d[4], d[5]
	switch {
	case origin == unix.SO_EE_ORIGIN_ICMP && kind == 11, origin == unix.SO_EE_ORIGIN_ICMP6 && kind == 3:
		a.state = stateStep
	case origin == unix.SO_EE_ORIGIN_ICMP && kind == 3, origin == unix.SO_EE_ORIGIN_ICMP6 && kind == 1:
		a.state = stateRefused
	default:
		return
	}
	switch from := d[16:]; binary.NativeEndian.Uint16(from) {
	case unix.AF_INET:
		a.from = netip.AddrFrom4([4]byte(from[4:8]))
	case unix.AF_INET6:
		if len(from) < 24 {
			return
		}
		a.from = netip.AddrFrom16([16]byte(from[8:24])).Unmap()
	}
	return a, true
}
