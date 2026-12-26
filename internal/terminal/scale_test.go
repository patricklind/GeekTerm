package terminal

import (
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestScale measures the core with many SSH sessions at once: "make bench".
// The server and the simulated interface run in the same process, so memory
// and time include them.
func TestScale(t *testing.T) {
	if os.Getenv("GEEKTERM_SCALE") == "" {
		t.Skip("set GEEKTERM_SCALE=1 to measure")
	}
	t.Logf("%s/%s, %d CPUs, %s", runtime.GOOS, runtime.GOARCH, runtime.NumCPU(), runtime.Version())
	t.Log("sessions | all connected | memory each | goroutines each | command to answer, median | 95 % | throughput, all busy")
	for _, n := range []int{10, 25, 50, 100} {
		e, list := setup(t, n)
		mem := func() uint64 {
			runtime.GC()
			runtime.GC()
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			return m.HeapAlloc + m.StackInuse
		}
		memory, routines := mem(), runtime.NumGoroutine()
		all := func(do func(i int, c *client)) func([]*client) time.Duration {
			return func(cs []*client) time.Duration {
				var wg sync.WaitGroup
				start := time.Now()
				for i, c := range cs {
					wg.Go(func() { do(i, c) })
				}
				wg.Wait()
				return time.Since(start)
			}
		}
		cs, ends := make([]*client, n), make([]chan struct{}, n)
		for i := range cs {
			cs[i], ends[i] = e.start(list[i].ID)
		}
		prompt := func(c *client) func(event) bool {
			return func(event) bool { return strings.HasSuffix(c.screen.String(), "sim# ") }
		}
		up := all(func(_ int, c *client) { c.until(t, "prompt", prompt(c)) })(cs)
		each, threads := (mem()-memory)/uint64(n), (runtime.NumGoroutine()-routines)/n

		// One terminal is used at a time while the others are open.
		var echo []time.Duration
		for k := range 500 {
			c := cs[k%n]
			c.screen.Reset()
			start := time.Now()
			c.typed("x\r")
			c.until(t, "answer", prompt(c))
			echo = append(echo, time.Since(start))
		}
		slices.Sort(echo)

		const size = 4_000_000
		for _, c := range cs {
			c.screen.Reset()
		}
		busy := all(func(_ int, c *client) {
			c.typed("flood 4000000\r")
			c.until(t, "flood", func(event) bool {
				b := c.screen.Bytes()
				return strings.HasSuffix(string(b[max(0, len(b)-20):]), "done\r\nsim# ")
			})
			if c.screen.Len() < size {
				t.Errorf("only %d of %d bytes arrived", c.screen.Len(), size)
			}
		})(cs)
		for i, c := range cs {
			c.cancel()
			<-ends[i]
		}
		t.Logf("%d | %v | %d kB | %d | %v | %v | %.0f MB/s", n, up.Round(time.Millisecond), each/1000, threads, echo[len(echo)/2].Round(time.Microsecond), echo[len(echo)*95/100].Round(time.Microsecond), float64(size)*float64(n)/busy.Seconds()/1e6)
	}
}
