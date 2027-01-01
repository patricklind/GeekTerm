package nettools

import (
	"context"
	"net/netip"
	"os"
	"os/exec"
	"reflect"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// TestLabWayMPLS plays a router with MPLS at the other end of a tunnel, as
// Linux does not tell of the labels itself. The rest of the way through the
// system is real.
func TestLabWayMPLS(t *testing.T) {
	if os.Getenv("LAB_WAY") == "" {
		t.Skip("needs the containers; run make lab")
	}
	fd, err := unix.Open("/dev/net/tun", unix.O_RDWR|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	r, err := unix.NewIfreq("mpls0")
	if err != nil {
		t.Fatal(err)
	}
	r.SetUint16(unix.IFF_TUN | unix.IFF_NO_PI)
	if err := unix.IoctlIfreq(fd, unix.TUNSETIFF, r); err != nil {
		t.Fatal(err)
	}
	if err := unix.SetNonblock(fd, true); err != nil {
		t.Fatal(err)
	}
	tun := os.NewFile(uintptr(fd), "tun")
	defer tun.Close()
	for _, x := range [][]string{{"addr", "add", "10.9.8.1/24", "dev", "mpls0"}, {"addr", "add", "fd09:8::1/64", "dev", "mpls0", "nodad"}, {"link", "set", "mpls0", "up"}} {
		if out, err := exec.Command("ip", x...).CombinedOutput(); err != nil {
			t.Fatal(x, err, string(out))
		}
	}
	want := []Label{{24001, 3, 1}, {16, 0, 7}}
	go func() {
		b := make([]byte, 2000)
		for {
			n, err := tun.Read(b)
			if err != nil {
				return
			}
			p := b[:n]
			switch {
			case n > 28 && p[0]>>4 == 4 && p[9] == 1 && p[20] == 8:
				m := withLabels(true, p[8] == 2, p, want...) // the second is an old router
				h := append([]byte{0x45, 0, byte((20 + len(m)) >> 8), byte(20 + len(m)), 0, 0, 0, 0, 64, 1, 0, 0, 10, 9, 8, 50}, p[12:16]...)
				sum := checksum(h)
				h[10], h[11] = byte(sum>>8), byte(sum)
				_, _ = tun.Write(append(h, m...))
			case n > 48 && p[0]>>4 == 6 && p[6] == 58 && p[40] == 128:
				m := withLabels(false, p[7] == 2, p, want...)
				from := netip.MustParseAddr("fd09:8::50").As16()
				ends := append(from[:], p[8:24]...)
				sum := checksum(append(append(append([]byte{}, ends...), 0, 0, byte(len(m)>>8), byte(len(m)), 0, 0, 0, 58), m...))
				m[2], m[3] = byte(sum>>8), byte(sum)
				h := append([]byte{0x60, 0, 0, 0, byte(len(m) >> 8), byte(len(m)), 58, 64}, ends...)
				_, _ = tun.Write(append(h, m...))
			}
		}
	}()
	for _, to := range []string{"10.9.8.99", "fd09:8::99"} {
		var mu sync.Mutex
		seen := map[int]bool{}
		ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
		err := Watch(ctx, netip.MustParseAddr(to), Watching{Every: time.Second, Route: true, Hops: 2, Times: 2, Size: 1000}, func(e Echo) {
			mu.Lock()
			defer mu.Unlock()
			if e.State != stateStep || !reflect.DeepEqual(e.MPLS, want) {
				t.Errorf("%+v", e)
			}
			seen[e.Hop] = true
		}, nil)
		stop()
		if err != nil || len(seen) != 2 {
			t.Error(to, err, seen)
		}
	}
}
