package nettools

import (
	"context"
	"encoding/hex"
	"errors"
	"net/netip"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func bytesOf(t *testing.T, s string) []byte {
	b, err := hex.DecodeString(strings.ReplaceAll(s, " ", ""))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestReadReply(t *testing.T) {
	const (
		router = "45c02c0003ad00004001e0a9c0a80a01c0a80a55 0b00f4ff00000000 45002400d450000001 01188ac0a80a5501010101 0800e5ca12340001"
		v6     = "0300000000000000 6000000000103a01 20010db8000000000000000000000001 20010db8000000000000000000000002 8000000012340007"
	)
	for _, x := range []struct {
		name, b string
		v4      bool
		seq     uint16
		state   string
	}{
		{"a router, as macOS gives it", router, true, 1, stateStep},
		{"a router, without the header", router[41:], true, 1, stateStep},
		{"the host", "0000edc11234000a0000", true, 10, stateAnswer},
		{"unreachable", "0301" + router[45:], true, 1, stateRefused},
		{"IPv6 host", "810000001234000c", false, 12, stateAnswer},
		{"IPv6 router", v6, false, 7, stateStep},
	} {
		id, seq, state, _, ok := readReply(x.v4, bytesOf(t, x.b))
		if !ok || id != 0x1234 || seq != x.seq || state != x.state {
			t.Errorf("%s: %x %d %s %v", x.name, id, seq, state, ok)
		}
	}
	// Cut short anywhere, and with a header that lies about its length.
	for _, x := range []string{router, v6} {
		b := bytesOf(t, x)
		for n := range b {
			for _, v4 := range []bool{true, false} {
				if _, _, _, _, ok := readReply(v4, b[:n]); ok {
					t.Errorf("%d bytes were enough", n)
				}
			}
		}
	}
	flat := strings.ReplaceAll(router, " ", "")
	for _, x := range []string{"4f" + flat[2:], "41" + flat[2:], strings.Replace(flat, "0101188a", "0106188a", 1), strings.Replace(flat, "0800e5ca", "0000e5ca", 1), "0800000012340001"} {
		if _, _, state, _, ok := readReply(true, bytesOf(t, x)); ok {
			t.Error(x, state)
		}
	}
}

func TestRequest(t *testing.T) {
	for _, size := range []int{56, 1, 57, 1472} {
		if b := request(true, 1, 2, size); checksum(b) != 0 || b[0] != 8 || len(b) != 8+size {
			t.Errorf("% x", b)
		}
	}
}

// fakeWay is a way to a host with as many steps as host says.
type fakeWay struct {
	mu     sync.Mutex
	host   int
	silent map[int]bool
	err    error
	most   int
}

func (f *fakeWay) ask(_ context.Context, hops int) (answer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.most = max(f.most, hops)
	switch {
	case f.err != nil:
		return answer{}, f.err
	case f.silent[hops]:
		return answer{state: stateLost}, nil
	case hops == 0 || f.host > 0 && hops >= f.host:
		return answer{netip.AddrFrom4([4]byte{10, 0, 0, 99}), 9, stateAnswer, nil}, nil
	}
	return answer{netip.AddrFrom4([4]byte{10, 0, 0, byte(hops)}), float64(hops), stateStep, nil}, nil
}
func (*fakeWay) close() {}

func TestWatchFindsTheEndOfTheWay(t *testing.T) {
	f := &fakeWay{host: 4, silent: map[int]bool{2: true}}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	var mu sync.Mutex
	rounds := map[int]map[int]string{}
	err := watch(ctx, f, Watching{Every: 200 * time.Millisecond, Route: true}, func(e Echo) {
		mu.Lock()
		defer mu.Unlock()
		if rounds[e.Round] == nil {
			rounds[e.Round] = map[int]string{}
		}
		rounds[e.Round][e.Hop] = e.State
		if e.Hop == 4 && e.Last != 4 && e.State == stateAnswer && e.Round < 2 {
			t.Errorf("%+v", e)
		}
		switch {
		case e.Round == 1 && e.Hop == 4: // the way becomes longer
			f.mu.Lock()
			f.host = 6
			f.mu.Unlock()
		case e.Round == 4:
			stop()
		}
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if r := rounds[0]; len(r) != 4 || r[1] != stateStep || r[2] != stateLost || r[4] != stateAnswer {
		t.Error(r)
	}
	if r := rounds[1]; len(r) != 4 {
		t.Error(r)
	}
	if r := rounds[3]; len(r) != 6 || r[4] != stateStep || r[6] != stateAnswer {
		t.Error(r)
	}
}

func TestWatchStopsAskingWhereNobodyAnswers(t *testing.T) {
	r := route{limit: usualHops}
	for hop := 1; hop <= usualHops; hop++ {
		a := answer{state: stateLost}
		if hop <= 3 {
			a.state = stateStep
		}
		r.seen(0, hop, a, nil)
	}
	if n := r.most(1); n != 3+beyond {
		t.Error(n)
	}
	if n := r.most(wholeWay); n != usualHops {
		t.Error("the whole way is not asked again", n)
	}
	r.seen(1, 7, answer{state: stateAnswer}, nil)
	if n := r.most(wholeWay); n != 7 {
		t.Error("more is asked than the way to the host", n)
	}
	if last, show := r.seen(0, 8, answer{state: stateStep}, nil); last != 7 || show {
		t.Error("an old answer counted", last, show)
	}
}

func TestWatchTellsWhyNothingIsSent(t *testing.T) {
	why := errors.New("no way")
	for _, route := range []bool{true, false} {
		if err := watch(t.Context(), &fakeWay{err: why}, Watching{Every: time.Hour, Route: route}, func(Echo) {}, nil); !errors.Is(err, why) {
			t.Error(err)
		}
	}
	for _, d := range []time.Duration{0, time.Millisecond, time.Hour} {
		if Watch(t.Context(), netip.MustParseAddr("127.0.0.1"), Watching{Every: d}, nil, nil) == nil {
			t.Error(d)
		}
	}
}

// With the real system, to this computer.
func TestWatchHere(t *testing.T) {
	for _, x := range []struct {
		to    string
		route bool
	}{{"127.0.0.1", false}, {"127.0.0.1", true}, {"::1", false}, {"::1", true}} {
		ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
		n := 0
		var mu sync.Mutex
		err := Watch(ctx, netip.MustParseAddr(x.to), Watching{Every: time.Second, Route: x.route}, func(e Echo) {
			mu.Lock()
			defer mu.Unlock()
			if e.State != stateAnswer || e.From != x.to || e.Ms < 0 || e.Ms > 1000 || x.route != (e.Hop == 1) {
				t.Errorf("%+v", e)
			}
			if n++; n == 3 {
				stop()
			}
		}, nil)
		if err != nil && x.to == "::1" && errors.Is(err, errNoWay) {
			t.Log("this computer has no IPv6")
		} else if err != nil || n < 3 {
			t.Error(x, n, err)
		}
		stop()
	}
}

// TestWatchFar is run by hand or in a container with routers:
// WATCH_TO=10.0.3.2 go test -v -run TestWatchFar ./internal/nettools
func TestWatchFar(t *testing.T) {
	to := os.Getenv("WATCH_TO")
	if to == "" {
		t.Skip("WATCH_TO has no address")
	}
	ctx, stop := context.WithTimeout(t.Context(), 6*time.Second)
	defer stop()
	err := Watch(ctx, netip.MustParseAddr(to), Watching{Every: time.Second, Route: true, Names: true, AS: os.Getenv("WATCH_AS") != ""}, func(e Echo) { t.Logf("%+v", e) }, func(x Found) { t.Logf("%+v", x) })
	if err != nil {
		t.Fatal(err)
	}
}
