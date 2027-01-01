package nettools

import (
	"context"
	"encoding/hex"
	"errors"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"
)

// finder looks each address up once, and a few at a time.
type finder struct {
	// more tells that not all was answered, and that it may be worth asking again.
	ask  func(context.Context, netip.Addr) (x Found, ok, more bool)
	tell func(Found)

	mu    sync.Mutex
	known map[netip.Addr]*look
	busy  int
	all   sync.WaitGroup
}

const (
	lookTimes = 3
	lookAgain = time.Minute
)

// look is how it went with an address.
type look struct {
	times int
	next  time.Time // zero while it is asked, or when it is done
}

func (f *finder) find(ctx context.Context, a netip.Addr) {
	a = a.WithZone("")
	f.mu.Lock()
	defer f.mu.Unlock()
	l := f.known[a]
	if l != nil && (l.next.IsZero() || time.Now().Before(l.next)) || f.busy >= 4 || l == nil && len(f.known) >= 1000 { // it is asked for again in the next round
		return
	}
	if f.known == nil {
		f.known = map[netip.Addr]*look{}
	}
	if l == nil {
		l = &look{}
		f.known[a] = l
	}
	l.times++
	l.next = time.Time{}
	f.busy++
	f.all.Go(func() {
		ctx, stop := context.WithTimeout(ctx, 5*time.Second)
		defer stop()
		x, ok, more := f.ask(ctx, a)
		f.mu.Lock()
		f.busy--
		if more && l.times < lookTimes {
			l.next = time.Now().Add(lookAgain)
		}
		f.mu.Unlock()
		if ok && ctx.Err() == nil {
			x.Address = a.String()
			f.tell(x)
		}
	})
}

func (f *finder) wait() { f.all.Wait() }

// unsure is a fault on the way, and not the answer that there is nothing.
func unsure(err error) bool {
	var d *net.DNSError
	return err != nil && !(errors.As(err, &d) && d.IsNotFound)
}

func nameOf(ctx context.Context, a netip.Addr) (x Found, ok, more bool) {
	list, err := net.DefaultResolver.LookupAddr(ctx, a.String())
	if err != nil || len(list) == 0 {
		return x, false, unsure(err)
	}
	x.Name = clean(strings.TrimSuffix(list[0], "."))
	return x, x.Name != "" && len(x.Name) <= 253, false
}

// public tells whether an address may be asked about outside this network.
func public(a netip.Addr) bool {
	a = a.Unmap().WithZone("")
	return a.IsValid() && use(netip.PrefixFrom(a, a.BitLen())) == "public"
}

// networks finds whose network an address is in, with the list that Team Cymru
// has in DNS. Only the first part of the address is in the question, as no
// network that the internet knows is smaller: /24, and /48 for IPv6.
type networks struct {
	text func(ctx context.Context, name string) ([]string, error)

	mu    sync.Mutex
	known map[uint32]string
}

func (n *networks) of(ctx context.Context, a netip.Addr) (x Found, ok, more bool) {
	if a = a.Unmap(); !public(a) {
		return
	}
	size := 48
	if a.Is4() {
		size = 24
	}
	part, err := a.Prefix(size)
	if err != nil {
		return
	}
	a = part.Addr()
	list, err := n.text(ctx, originName(a))
	if err != nil {
		return x, false, unsure(err)
	}
	// 13335 | 1.1.1.0/24 | AU | apnic | 2011-08-11. The most exact network
	// counts, and it can have more than one number: the first.
	best := -1
	for _, line := range list {
		f := strings.Split(line, "|")
		if len(f) < 2 {
			continue
		}
		first, _, _ := strings.Cut(strings.TrimSpace(f[0]), " ")
		as, err := strconv.ParseUint(first, 10, 32)
		p, err2 := netip.ParsePrefix(strings.TrimSpace(f[1]))
		if err != nil || err2 != nil || as == 0 || p.Bits() <= best || !p.Contains(a) {
			continue
		}
		best, x.AS = p.Bits(), uint32(as)
	}
	if best < 0 {
		return
	}
	x.Owner = n.called(ctx, x.AS)
	return x, true, x.Owner == ""
}

func (n *networks) called(ctx context.Context, as uint32) string {
	n.mu.Lock()
	name, ok := n.known[as]
	n.mu.Unlock()
	if ok {
		return name
	}
	list, err := n.text(ctx, "AS"+strconv.FormatUint(uint64(as), 10)+".asn.cymru.com.")
	if err != nil || len(list) == 0 {
		return ""
	}
	// 13335 | US | arin | 2010-07-14 | CLOUDFLARENET - Cloudflare, Inc., US
	f := strings.SplitN(list[0], "|", 5)
	if len(f) < 5 {
		return ""
	}
	if name = strings.TrimSpace(clean(f[4])); len(name) > 200 {
		return ""
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.known == nil {
		n.known = map[uint32]string{}
	}
	n.known[as] = name
	return name
}

// originName is the address backwards, as DNS has it.
func originName(a netip.Addr) string {
	a = a.Unmap()
	var parts []string
	zone := ".origin.asn.cymru.com."
	if a.Is4() {
		parts = strings.Split(a.String(), ".")
	} else {
		b := a.As16()
		parts = strings.Split(hex.EncodeToString(b[:]), "")
		zone = ".origin6.asn.cymru.com."
	}
	for i, j := 0, len(parts)-1; i < j; i, j = i+1, j-1 {
		parts[i], parts[j] = parts[j], parts[i]
	}
	return strings.Join(parts, ".") + zone
}
