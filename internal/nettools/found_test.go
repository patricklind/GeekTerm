package nettools

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// withLabels is what a router says of a packet that had labels on it. The
// packet is filled up to 128 bytes. Old routers do not say how long it is.
func withLabels(v4, old bool, packet []byte, labels ...Label) []byte {
	b := make([]byte, 8+whole)
	copy(b[8:], packet)
	if b[0] = 3; v4 {
		b[0] = 11
	}
	switch {
	case old:
	case v4:
		b[5] = whole / 4
	default:
		b[4] = whole / 8
	}
	x := []byte{0x20, 0, 0, 0, 0, 8, 2, 1, 1, 2, 3, 4} // first something else
	x = binary.BigEndian.AppendUint16(x, uint16(4+4*len(labels)))
	x = append(x, 1, 1)
	for i, l := range labels {
		v := uint32(l.Label)<<12 | uint32(l.Class)<<9 | uint32(l.TTL)
		if i == len(labels)-1 {
			v |= 1 << 8
		}
		x = binary.BigEndian.AppendUint32(x, v)
	}
	binary.BigEndian.PutUint16(x[2:], checksum(x))
	b = append(b, x...)
	if v4 {
		binary.BigEndian.PutUint16(b[2:], checksum(b))
	}
	return b
}

func TestReadLabels(t *testing.T) {
	want := []Label{{24001, 5, 1}, {1048575, 0, 255}}
	v4 := append([]byte{0x45, 0, 0, 84, 0, 0, 0, 0, 1, 1, 0, 0, 10, 0, 0, 1, 10, 0, 0, 2}, request(true, 7, 9, 56)...)
	v6 := append(append([]byte{0x60, 0, 0, 0, 0, 64, 58, 1}, make([]byte, 32)...), request(false, 7, 9, 56)...)
	for _, x := range []struct {
		v4     bool
		packet []byte
	}{{true, v4}, {false, v6}} {
		for _, old := range []bool{false, true} {
			b := withLabels(x.v4, old, x.packet, want...)
			id, seq, state, got, ok := readReply(x.v4, b)
			if !ok || id != 7 || seq != 9 || state != stateStep || !reflect.DeepEqual(got, want) {
				t.Error(x.v4, old, id, seq, state, got, ok)
			}
			// Cut short or changed anywhere, it is not labels, and not a fault.
			for n := range b {
				if _, _, _, got, _ := readReply(x.v4, b[:n]); got != nil {
					t.Errorf("labels from %d of %d bytes: %v", n, len(b), got)
				}
			}
			for n := 8 + whole; n < len(b); n++ {
				bad := slices.Clone(b)
				bad[n] ^= 0x10
				if _, _, _, got, _ := readReply(x.v4, bad); got != nil {
					t.Errorf("byte %d was changed: %v", n, got)
				}
			}
		}
	}
	// An object that says it is longer than what there is, or has no length.
	for _, n := range []byte{0, 3, 200} {
		x := []byte{0x20, 0, 0, 0, 0, n, 1, 1, 1, 2, 3, 4}
		binary.BigEndian.PutUint16(x[2:], checksum(x))
		if got := readLabels(x); got != nil {
			t.Error(n, got)
		}
	}
}

func TestNetworks(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	n := &networks{text: func(_ context.Context, name string) ([]string, error) {
		mu.Lock()
		defer mu.Unlock()
		asked = append(asked, name)
		switch name {
		case "0.1.1.1.origin.asn.cymru.com.":
			return []string{"64500 | 1.0.0.0/8 | AU | apnic | ", "13335 64501 | 1.1.1.0/24 | AU | apnic | 2011-08-11", "64502 | 9.9.9.0/24 | US"}, nil
		case "AS13335.asn.cymru.com.":
			return []string{"13335 | US | arin | 2010-07-14 | CLOUDFLARENET - Cloud\x1b[31mflare, Inc., US"}, nil
		case "0.8.8.8.origin.asn.cymru.com.":
			return []string{"", "x | 8.8.8.0/24", "15169 | no", "0 | 8.8.8.0/24"}, nil
		case strings.Repeat("0.", 24) + "0.0.7.4.6.0.6.2.origin6.asn.cymru.com.": // no more than the first part
			return []string{"13335 | 2606:4700::/44 | US | arin | 2011-11-01"}, nil
		case "0.4.4.8.origin.asn.cymru.com.":
			return nil, &net.DNSError{IsNotFound: true}
		}
		return nil, errors.New("not found")
	}}
	for _, a := range []string{"1.1.1.1", "1.1.1.2", "::ffff:1.1.1.1", "2606:4700::1111", "2606:4700:0:9:8:7:6:5"} {
		if x, ok, more := n.of(t.Context(), netip.MustParseAddr(a)); !ok || more || x.AS != 13335 || x.Owner != "CLOUDFLARENET - Cloud[31mflare, Inc., US" {
			t.Errorf("%s: %+v %v", a, x, ok)
		}
	}
	count := 0
	for _, x := range asked {
		if strings.HasPrefix(x, "AS") {
			count++
		}
	}
	if count != 1 {
		t.Error("the same number was asked for again", asked)
	}
	// What is not public is never sent, and answers that are wrong say nothing.
	asked = nil
	for _, a := range []string{"10.1.2.3", "192.168.1.1", "172.16.0.1", "100.64.0.1", "169.254.1.1", "127.0.0.1", "192.0.2.1", "fe80::1%1", "fd00::1", "::1", "::ffff:10.0.0.1"} {
		if x, ok, _ := n.of(t.Context(), netip.MustParseAddr(a)); ok {
			t.Error(a, x)
		}
	}
	if len(asked) > 0 {
		t.Error("sent", asked)
	}
	for _, a := range []string{"8.8.8.8", "9.9.9.9"} {
		if x, ok, _ := n.of(t.Context(), netip.MustParseAddr(a)); ok {
			t.Error(a, x)
		}
	}
}

func TestWatchEndsAfterSomeTimes(t *testing.T) {
	f := &fakeWay{host: 40}
	var mu sync.Mutex
	rounds, last := map[int]bool{}, 0
	err := watch(t.Context(), f, Watching{Every: 20 * time.Millisecond, Route: true, Hops: 12, Times: 3}, func(e Echo) {
		mu.Lock()
		defer mu.Unlock()
		rounds[e.Round], last = true, max(last, e.Hop)
	}, nil)
	if err != nil || len(rounds) != 3 || last != 12 || f.most != 12 {
		t.Error(err, rounds, last, f.most)
	}
	why := errors.New("no way")
	if err := watch(t.Context(), &fakeWay{err: why}, Watching{Every: time.Millisecond, Times: 1}, func(Echo) {}, nil); !errors.Is(err, why) {
		t.Error(err)
	}
	if Watch(t.Context(), netip.MustParseAddr("::1"), Watching{Every: time.Second, Size: 1453}, nil, nil) == nil {
		t.Error("it would be divided")
	}
	for _, w := range []Watching{{Size: -1}, {Size: 1473}, {Hops: 65}, {Hops: -1}, {Times: -1}} {
		w.Every = time.Second
		if Watch(t.Context(), netip.MustParseAddr("127.0.0.1"), w, nil, nil) == nil {
			t.Error(w)
		}
	}
}

func TestALookupIsTriedAgain(t *testing.T) {
	n := &networks{text: func(_ context.Context, name string) ([]string, error) {
		if strings.HasPrefix(name, "0.4.4.8") {
			return nil, &net.DNSError{IsNotFound: true}
		}
		return nil, errors.New("timeout")
	}}
	if _, ok, more := n.of(t.Context(), netip.MustParseAddr("8.4.4.8")); ok || more {
		t.Error("asked again, when the answer was that there is nothing")
	}
	a, times := netip.MustParseAddr("9.9.9.9"), 0
	f := &finder{tell: func(Found) { t.Error("told") }, ask: func(ctx context.Context, a netip.Addr) (Found, bool, bool) { times++; return n.of(ctx, a) }}
	for range 5 {
		f.find(t.Context(), a)
		f.wait()
		f.find(t.Context(), a) // too soon
		f.wait()
		if l := f.known[a]; !l.next.IsZero() {
			l.next = time.Now().Add(-time.Second)
		}
	}
	if times != lookTimes {
		t.Error(times)
	}
}
