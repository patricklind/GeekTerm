package nettools

import (
	"errors"
	"math/big"
	"net/netip"
	"sort"
	"strings"
	"unicode"
)

// Allocation is one requested network in a variable-length subnet plan.
type Allocation struct {
	Request int    `json:"request"`
	Count   string `json:"count"`
	Prefix  string `json:"prefix"`
	bits    int
}

// Plan allocates the requested host counts from one pool, largest blocks first.
// IPv4 network and broadcast addresses are reserved except for /31 point-to-
// point links; IPv6 counts every address as usable.
func Plan(network, counts string) ([]Allocation, error) {
	if len(network) > 128 || len(counts) > 12288 {
		return nil, errInput
	}
	p, err := parse(network)
	if err != nil {
		return nil, err
	}
	p = p.Masked()
	width := p.Addr().BitLen()
	fields := strings.FieldsFunc(counts, func(r rune) bool { return r == ',' || r == ';' || unicode.IsSpace(r) })
	invalid := errors.New("enter 1 to 256 positive counts separated by commas")
	if len(fields) == 0 || len(fields) > maxParts {
		return nil, invalid
	}
	full := errors.New("the requested subnets do not fit in this network")
	rows := make([]Allocation, len(fields))
	for i, value := range fields {
		if len(value) > 39 || strings.Trim(value, "0123456789") != "" {
			return nil, invalid
		}
		n, ok := new(big.Int).SetString(value, 10)
		if !ok || n.Sign() <= 0 {
			return nil, invalid
		}
		rows[i] = Allocation{Request: i + 1, Count: n.String()}
		if width == 32 {
			// An IPv4 host needs room for network and broadcast unless the
			// resulting block is a /31 link or /32 host route.
			switch {
			case p.Bits() == 32 && n.Cmp(big.NewInt(1)) == 0:
			case n.Cmp(big.NewInt(2)) > 0:
				n.Add(n, big.NewInt(2))
			default:
				n.SetInt64(2)
			}
		}
		rows[i].bits = n.Sub(n, one).BitLen()
		if rows[i].bits > width-p.Bits() {
			return nil, full
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].bits > rows[j].bits })
	cursor := new(big.Int).SetBytes(p.Addr().AsSlice())
	end := new(big.Int).Add(cursor, new(big.Int).Lsh(one, uint(width-p.Bits())))
	for i := range rows {
		step := new(big.Int).Lsh(one, uint(rows[i].bits))
		next := new(big.Int).Add(cursor, step)
		if next.Cmp(end) > 0 {
			return nil, full
		}
		rows[i].Prefix = netip.PrefixFrom(address(cursor, width), width-rows[i].bits).String()
		cursor = next
	}
	return rows, nil
}
