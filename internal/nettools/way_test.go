package nettools

import (
	"context"
	"net/netip"
	"os"
	"sync"
	"testing"
	"time"
)

// TestLabWay runs in the container "way" of test/lab, where the way to goal has
// two routers. Loss is added after the last of them.
func TestLabWay(t *testing.T) {
	kind := os.Getenv("LAB_WAY")
	if kind == "" {
		t.Skip("needs the containers; run make lab")
	}
	t.Log(kind)
	for _, x := range []struct{ goal, steps [2]string }{
		{[2]string{"10.9.3.2", "10.9.9.9"}, [2]string{"10.9.1.2", "10.9.2.2"}},
		{[2]string{"fd09:3::2", "fd09:9::9"}, [2]string{"fd09:1::2", "fd09:2::2"}},
	} {
		t.Run(x.goal[0], func(t *testing.T) {
			t.Parallel()
			ctx, stop := context.WithTimeout(t.Context(), 20*time.Second)
			defer stop()
			var mu sync.Mutex
			sent, lost := map[int]int{}, map[int]int{}
			err := Watch(ctx, netip.MustParseAddr(x.goal[0]), Watching{Every: time.Second, Route: true}, func(e Echo) {
				mu.Lock()
				defer mu.Unlock()
				if e.Last > 0 {
					sent[e.Hop]++
				}
				want, state := x.goal[0], stateAnswer
				if e.Hop < 3 {
					want, state = x.steps[e.Hop-1], stateStep
				}
				switch {
				case e.State == stateLost:
					lost[e.Hop]++
				case e.From != want || e.State != state:
					t.Errorf("%+v", e)
				case kind == "lossy" && e.Hop >= 3 && e.Ms < 4:
					t.Errorf("faster than the line: %+v", e)
				}
			}, nil)
			mu.Lock()
			defer mu.Unlock()
			t.Log("sent", sent, "lost", lost)
			if err != nil || lost[1]+lost[2] > 0 || sent[3] < 10 {
				t.Error(err)
			}
			if (kind == "lossy") != (lost[3] > 0) {
				t.Error("the loss is not where it was made")
			}
		})
		t.Run("nowhere "+x.goal[1], func(t *testing.T) {
			t.Parallel()
			ctx, stop := context.WithTimeout(t.Context(), 8*time.Second)
			defer stop()
			var mu sync.Mutex
			refused := false
			err := Watch(ctx, netip.MustParseAddr(x.goal[1]), Watching{Every: time.Second, Route: true}, func(e Echo) {
				mu.Lock()
				defer mu.Unlock()
				refused = refused || e.State == stateRefused && e.From == x.steps[0]
			}, nil)
			mu.Lock()
			defer mu.Unlock()
			if err != nil || !refused {
				t.Error("the router said that there is no way, and it was not seen", err)
			}
		})
	}
}
