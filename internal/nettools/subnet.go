// Package nettools holds the small tools that a network engineer needs beside
// the terminal: ping, traceroute, DNS lookup, port check and subnets.
package nettools

import (
	"encoding/binary"
	"errors"
	"math/big"
	"math/bits"
	"net/netip"
	"strconv"
	"strings"
)

// Subnet says what there is to know about a network.
type Subnet struct {
	Address   string `json:"address"`
	Network   string `json:"network"` // with its length
	Mask      string `json:"mask"`    // the rest of these only for IPv4
	Wildcard  string `json:"wildcard"`
	Broadcast string `json:"broadcast"`
	First     string `json:"first"` // that a host can have
	Last      string `json:"last"`
	Hosts     string `json:"hosts"`
	Use       string `json:"use"` // private, shared, loopback, link, multicast, special, public or mixed
	// The network divided into smaller ones.
	Parts []string `json:"parts"`
	Total string   `json:"total"`
}

const maxParts = 256 // that are listed

var (
	one      = big.NewInt(1)
	errInput = errors.New("write a network, such as 10.1.2.0/24, 10.1.2.0 255.255.255.0 or 2001:db8::/48")
)

// Calculate reads an address with a length, a mask or a wildcard mask. It
// divides the network in parts of the length split, unless that is 0.
func Calculate(text string, split int) (*Subnet, error) {
	p, err := parse(text)
	if err != nil {
		return nil, err
	}
	a, width, n := p.Addr(), p.Addr().BitLen(), p.Masked()
	size := new(big.Int).Lsh(one, uint(width-p.Bits()))
	from := new(big.Int).SetBytes(n.Addr().AsSlice())
	at := func(i *big.Int) string { return address(new(big.Int).Add(from, i), width).String() }
	end := new(big.Int).Sub(size, one)
	s := &Subnet{Address: a.String(), Network: n.String(), First: at(new(big.Int)), Last: at(end), Hosts: size.String(), Use: use(n), Parts: []string{}}
	if a.Is4() {
		m := uint32(0xffffffff) << (32 - p.Bits())
		s.Mask, s.Wildcard = dotted(m), dotted(^m)
		if p.Bits() < 31 { // two routers can share a /31, without a broadcast address
			s.Broadcast = s.Last
			s.First, s.Last = at(one), at(new(big.Int).Sub(end, one))
			s.Hosts = new(big.Int).Sub(size, big.NewInt(2)).String()
		}
	}
	if split == 0 {
		return s, nil
	}
	if split < p.Bits() || split > width {
		return nil, errors.New("the parts must be from /" + strconv.Itoa(p.Bits()) + " to /" + strconv.Itoa(width))
	}
	total, step := new(big.Int).Lsh(one, uint(split-p.Bits())), new(big.Int).Lsh(one, uint(width-split))
	s.Total = total.String()
	for i := int64(0); i < maxParts && total.Cmp(big.NewInt(i)) > 0; i++ {
		s.Parts = append(s.Parts, at(new(big.Int).Mul(step, big.NewInt(i)))+"/"+strconv.Itoa(split))
	}
	return s, nil
}

func parse(text string) (netip.Prefix, error) {
	host, length, found := strings.Cut(strings.TrimSpace(text), "/")
	if !found {
		host, length, found = strings.Cut(host, " ")
	}
	a, err := netip.ParseAddr(strings.TrimSpace(host))
	if err != nil || a.Zone() != "" || a.Is4In6() {
		return netip.Prefix{}, errInput
	}
	n := a.BitLen() // a single address
	if length = strings.TrimSpace(length); found {
		if n, err = strconv.Atoi(length); err != nil {
			m, err := netip.ParseAddr(length)
			if err != nil || !m.Is4() || !a.Is4() {
				return netip.Prefix{}, errInput
			}
			b := m.As4()
			v := binary.BigEndian.Uint32(b[:])
			// A wildcard mask, as in access lists. There 0.0.0.0 is one host and
			// 255.255.255.255 is any, which only the address can tell.
			if v == 0 && !a.IsUnspecified() || v>>31 == 0 && v != 0 || v == 0xffffffff && a.IsUnspecified() {
				v = ^v
			}
			if n = bits.LeadingZeros32(^v); v != uint32(uint64(0xffffffff)<<(32-n)) {
				return netip.Prefix{}, errors.New(length + " is not a mask")
			}
		}
	}
	p := netip.PrefixFrom(a, n)
	if !p.IsValid() {
		return netip.Prefix{}, errInput
	}
	return p, nil
}

func address(v *big.Int, width int) netip.Addr {
	a, _ := netip.AddrFromSlice(v.FillBytes(make([]byte, width/8)))
	return a
}

func dotted(v uint32) string {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], v)
	return netip.AddrFrom4(b).String()
}

// kinds are the networks that are not public, as IANA lists them.
var kinds = map[string][]netip.Prefix{
	"private":   prefixes("10.0.0.0/8 172.16.0.0/12 192.168.0.0/16 fc00::/7"),
	"shared":    prefixes("100.64.0.0/10"),
	"loopback":  prefixes("127.0.0.0/8 ::1/128"),
	"link":      prefixes("169.254.0.0/16 fe80::/10"),
	"multicast": prefixes("224.0.0.0/4 ff00::/8"),
	"special":   prefixes("0.0.0.0/8 192.0.0.0/24 192.0.2.0/24 198.18.0.0/15 198.51.100.0/24 203.0.113.0/24 240.0.0.0/4 100::/64 2001:db8::/32 3fff::/20"),
}

var global6 = netip.MustParsePrefix("2000::/3") // where the public ones are

func prefixes(s string) (out []netip.Prefix) {
	for _, f := range strings.Fields(s) {
		out = append(out, netip.MustParsePrefix(f))
	}
	return out
}

// use judges the whole network, and not only the address that was written.
func use(n netip.Prefix) string {
	mixed := false
	for kind, l := range kinds {
		for _, p := range l {
			if p.Overlaps(n) {
				if p.Bits() <= n.Bits() {
					return kind
				}
				mixed = true
			}
		}
	}
	switch {
	case mixed || n.Addr().Is6() && n.Overlaps(global6) && n.Bits() < global6.Bits():
		return "mixed"
	case n.Addr().Is6() && !n.Overlaps(global6):
		return "special"
	}
	return "public"
}
