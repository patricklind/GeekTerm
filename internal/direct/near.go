package direct

import (
	"errors"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
)

// shared is what VPNs such as Tailscale use, and some providers.
var shared = netip.MustParsePrefix("100.64.0.0/10")

// near tells whether an address is on a network of one's own: a private one, a
// VPN, or the same network as this computer. Others are not answered, also when
// a router lets them through. It is no proof of anything: the keys are.
func near(a netip.Addr) bool {
	a = a.Unmap().WithZone("")
	if a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() || shared.Contains(a) {
		return true
	}
	for _, p := range prefixes() {
		if least := 16 + 48*(p.Addr().BitLen()/128); p.Bits() >= least && p.Contains(a) {
			return true
		}
	}
	return false
}

func prefixes() []netip.Prefix {
	list, _ := net.InterfaceAddrs()
	return parsed(list)
}

func parsed(list []net.Addr) (out []netip.Prefix) {
	for _, x := range list {
		if p, err := netip.ParsePrefix(x.String()); err == nil {
			out = append(out, netip.PrefixFrom(p.Addr().Unmap(), p.Bits()))
		}
	}
	return out
}

// inside tells whether a network is only for programs on this computer, such as
// containers. Another computer has one with the same addresses.
func inside(name string) bool {
	for _, p := range []string{"docker", "br-", "veth", "virbr", "vmnet", "vboxnet", "VMware", "VirtualBox"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return strings.Contains(name, "(WSL") || strings.Contains(name, "(Default Switch)")
}

// first is the address that this computer uses on the way out. Nothing is sent
// to find out.
func first() netip.Addr {
	c, err := net.Dial("udp4", "192.0.2.1:9")
	if err != nil {
		return netip.Addr{}
	}
	defer c.Close()
	a, _ := netip.ParseAddrPort(c.LocalAddr().String())
	return a.Addr().Unmap()
}

// Addresses are those that other computers may reach this one at.
func Addresses() (out []netip.Addr) {
	list, _ := net.Interfaces()
	for _, i := range list {
		if i.Flags&net.FlagUp == 0 || inside(i.Name) {
			continue
		}
		addrs, _ := i.Addrs()
		for _, p := range parsed(addrs) {
			if a := p.Addr(); !a.IsLoopback() && !a.IsLinkLocalUnicast() && a.IsGlobalUnicast() && near(a) {
				out = append(out, a)
			}
		}
	}
	// The most likely ones first: that of the way out, and those of a VPN.
	way := first()
	rank := func(a netip.Addr) int {
		switch {
		case a == way:
			return 0
		case shared.Contains(a):
			return 1
		case a.Is4():
			return 2
		}
		return 3
	}
	slices.SortStableFunc(out, func(a, b netip.Addr) int { return rank(a) - rank(b) })
	return out[:min(len(out), 16)]
}

// places are the addresses that another computer says it has. It may say
// anything, so only those that it could have are tried.
func places(addrs []string, port int) (out []string) {
	if port < 1024 || port > 65535 {
		return nil
	}
	mine := map[netip.Addr]bool{}
	for _, p := range prefixes() {
		mine[p.Addr()] = true
	}
	for _, s := range addrs {
		a, err := netip.ParseAddr(s)
		if a = a.Unmap(); err != nil || a.Zone() != "" || a.IsLoopback() || a.IsLinkLocalUnicast() || !a.IsGlobalUnicast() || mine[a] || !near(a) || len(out) >= 16 {
			continue
		}
		out = append(out, netip.AddrPortFrom(a, uint16(port)).String())
	}
	return out
}

// Address reads what the user has typed: a name or an address, and a port when
// it is not the usual one.
func Address(s string) (string, error) {
	bad := errors.New("type the name or the address of the other computer, such as 192.168.1.20")
	s = strings.TrimSpace(s)
	if a, err := netip.ParseAddr(strings.Trim(s, "[]")); err == nil {
		return net.JoinHostPort(a.String(), strconv.Itoa(Port)), nil
	}
	host, port, err := net.SplitHostPort(s)
	if err != nil {
		host, port = s, strconv.Itoa(Port)
	}
	if p, err := strconv.Atoi(port); err != nil || p < 1 || p > 65535 || host == "" || len(host) > 253 || strings.ContainsAny(host, " /\\@:?#%\x00\t\r\n") && !strings.Contains(s, "[") {
		return "", bad
	}
	return net.JoinHostPort(host, port), nil
}
