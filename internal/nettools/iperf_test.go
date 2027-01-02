package nettools

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/testssh"
	"golang.org/x/crypto/ssh"
)

// fakeIperf is the other side for one TCP test, as far as it is needed. say
// can change what it sends at a step.
func fakeIperf(t *testing.T, say map[int][]byte) SpeedTest {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		ctl, err := l.Accept()
		if err != nil {
			return
		}
		defer l.Close()
		defer ctl.Close()
		step := func(n int) bool {
			if b, ok := say[n]; ok {
				_, _ = ctl.Write(b)
				// Closing with something unread can take back what was just
				// said, so the rest is read until the other side is done.
				_ = l.Close()
				_ = ctl.(*net.TCPConn).CloseWrite()
				_ = ctl.SetReadDeadline(time.Now().Add(10 * time.Second))
				_, _ = io.Copy(io.Discard, ctl)
				return false
			}
			_, _ = ctl.Write([]byte{byte(n)})
			return true
		}
		read := func(into any) {
			var n [4]byte
			_, _ = io.ReadFull(ctl, n[:])
			b := make([]byte, binary.BigEndian.Uint32(n[:])%(1<<20))
			_, _ = io.ReadFull(ctl, b)
			_ = json.Unmarshal(b, into)
		}
		cookie := make([]byte, 37)
		_, _ = io.ReadFull(ctl, cookie)
		if !step(iperfAsk) {
			return
		}
		var ask struct {
			Parallel int
			Reverse  bool
		}
		read(&ask)
		if !step(iperfStreams) {
			return
		}
		var mu sync.Mutex
		res := iperfResult{Resends: 1}
		for i := range ask.Parallel {
			c, err := l.Accept()
			if err != nil {
				return
			}
			defer c.Close()
			same := make([]byte, 37)
			if _, _ = io.ReadFull(c, same); string(same) != string(cookie) {
				t.Error("another cookie")
			}
			mu.Lock()
			res.Streams = append(res.Streams, iperfStream{ID: i, Resent: 3})
			mu.Unlock()
			go func() {
				b := make([]byte, 64<<10)
				for {
					f := c.Read
					if ask.Reverse {
						f = c.Write
					}
					n, err := f(b)
					mu.Lock()
					res.Streams[i].Bytes += int64(n)
					mu.Unlock()
					if err != nil {
						return
					}
				}
			}()
			if ask.Reverse {
				_, _ = c.Write([]byte{1})
			}
		}
		if !step(iperfStart) || !step(iperfRunning) {
			return
		}
		one := make([]byte, 1)
		if _, _ = io.ReadFull(ctl, one); one[0] != iperfEnd {
			return
		}
		if !step(iperfExchange) {
			return
		}
		var theirs iperfResult
		read(&theirs)
		mu.Lock()
		b, _ := json.Marshal(res)
		mu.Unlock()
		if x, ok := say[1000]; ok {
			b = x
		}
		_, _ = ctl.Write(append(binary.BigEndian.AppendUint32(nil, uint32(len(b))), b...))
		if step(iperfShow) {
			_, _ = io.ReadFull(ctl, one)
			if one[0] != iperfDone && say == nil {
				t.Error("not told that it is done")
			}
		}
	}()
	return SpeedTest{Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port, Seconds: 1, Streams: 2}
}

func measure(ctx context.Context, x SpeedTest) (last Speed, n int, err error) {
	err = MeasureSpeed(ctx, nil, x, func(s Speed) { last = s; n++ })
	return
}

func TestSpeed(t *testing.T) {
	t.Parallel()
	x := fakeIperf(t, nil)
	s, n, err := measure(t.Context(), x)
	if err != nil || !s.Done || s.Bytes == 0 || s.Bits == 0 || n < 2 || s.Resent != -1 {
		t.Errorf("%+v %d %v", s, n, err)
	}
}

func TestSpeedWithAServerThatDoesSomethingElse(t *testing.T) {
	t.Parallel()
	for _, x := range []struct {
		name string
		say  map[int][]byte
		want string
	}{
		{"busy", map[int][]byte{iperfAsk: {iperfBusy}}, "busy"},
		{"a web server", map[int][]byte{iperfAsk: []byte("HTTP/1.1 400 Bad Request\r\n")}, "not as iperf3 does"},
		{"nothing", map[int][]byte{iperfAsk: {}}, "not as iperf3 does"},
		{"an error", map[int][]byte{iperfStreams: {iperfFailed, 0, 0, 0, 7, 0, 0, 0, 0}}, "its error 7"},
		{"stopped", map[int][]byte{iperfRunning: {iperfStopped}}, "was stopped"},
		{"gone", map[int][]byte{iperfRunning: {iperfRunning}}, "closed the connection"},
		{"the streams twice", map[int][]byte{iperfStart: {iperfStreams}}, "not as iperf3 does"},
		{"results too early", map[int][]byte{iperfRunning: {iperfRunning, iperfExchange}}, "not as iperf3 does"},
		{"results too long", map[int][]byte{iperfExchange: {iperfExchange, 0xff, 0xff, 0xff, 0xff}}, "not as iperf3 does"},
		{"results of nothing", map[int][]byte{1000: []byte(`{"streams":[]}`)}, "not as iperf3 does"},
		{"results that are no JSON", map[int][]byte{1000: []byte(`{`)}, "not as iperf3 does"},
	} {
		t.Run(x.name, func(t *testing.T) {
			t.Parallel()
			if s, _, err := measure(t.Context(), fakeIperf(t, x.say)); err == nil || !strings.Contains(err.Error(), x.want) || s.Done {
				t.Errorf("%+v %v", s, err)
			}
		})
	}
	s, _, err := measure(t.Context(), fakeIperf(t, map[int][]byte{1000: []byte(`{"streams":[{"bytes":-5,"errors":9,"packets":-2,"jitter":-1},{"bytes":10,"end_time":1e300}]}`)}))
	if err != nil || s.Bytes != 10 || s.Lost != 0 || s.Jitter != 0 || s.Second > 3 {
		t.Errorf("%+v %v", s, err)
	}
}

func TestSpeedIsStopped(t *testing.T) {
	t.Parallel()
	x := fakeIperf(t, nil)
	x.Seconds = 60
	ctx, stop := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer stop()
	from := time.Now()
	if s, _, err := measure(ctx, x); err != nil || s.Done || time.Since(from) > 5*time.Second {
		t.Errorf("%+v %v", s, err)
	}
}

func TestSpeedIsRefused(t *testing.T) {
	good := SpeedTest{Host: "h", Port: 1, Seconds: 1, Streams: 1}
	for _, f := range []func(*SpeedTest){func(x *SpeedTest) { x.Host = " " }, func(x *SpeedTest) { x.Port = 0 }, func(x *SpeedTest) { x.Port = 70000 }, func(x *SpeedTest) { x.Seconds = 0 }, func(x *SpeedTest) { x.Seconds = 301 },
		func(x *SpeedTest) { x.Streams = 33 }, func(x *SpeedTest) { x.UDP = true }, func(x *SpeedTest) { x.UDP, x.Mbits = true, 10001 }} {
		x := good
		f(&x)
		if x.check() == nil {
			t.Errorf("%+v", x)
		}
	}
	dial := func(context.Context, string, string) (net.Conn, error) { t.Error("connected"); return nil, io.EOF }
	if err := MeasureSpeed(t.Context(), dial, SpeedTest{Host: "h", Port: 1, Seconds: 1, Streams: 1, UDP: true, Mbits: 1}, nil); err == nil || !strings.Contains(err.Error(), "only carries TCP") {
		t.Error(err)
	}
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	l.Close()
	if _, _, err := measure(t.Context(), SpeedTest{Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port, Seconds: 1, Streams: 1}); err == nil || !strings.Contains(err.Error(), "cannot be reached") {
		t.Error(err)
	}
}

func TestUDPCounting(t *testing.T) {
	f, at := &flow{}, time.Unix(1000, 0)
	packet := func(n uint32, sent time.Time) []byte {
		b := binary.BigEndian.AppendUint32(nil, uint32(sent.Unix()))
		b = binary.BigEndian.AppendUint32(b, uint32(sent.Nanosecond()/1000))
		return binary.BigEndian.AppendUint32(b, n)
	}
	for _, n := range []uint32{1, 2, 5, 4, 6} { // 3 is lost and 4 is late
		sent := at.Add(time.Duration(n) * time.Millisecond)
		f.got(packet(n, sent), sent.Add(time.Hour)) // the clocks differ
	}
	f.got([]byte{1, 2}, at)
	if f.packets != 6 || f.lost != 1 || f.jitter > 1e-6 {
		t.Errorf("%d %d %v", f.packets, f.lost, f.jitter)
	}
	f.got(packet(7, at), at.Add(time.Hour+16*time.Millisecond))
	if f.jitter < 0.0009 || f.jitter > 0.0011 {
		t.Error(f.jitter)
	}
}

func TestFarIperf(t *testing.T) {
	t.Parallel()
	for _, x := range []struct{ says, want string }{{"Server listening on 5201 (test #1)\r\n", ""}, {"", "not installed"}, {"iperf3: error - unable to bind\r\n", "unable to bind"}} {
		gone := make(chan bool, 1)
		srv := testssh.Start(t, testssh.Options{Password: "pw", Exec: func(cmd string, c ssh.Channel) uint32 {
			if !strings.HasPrefix(cmd, "iperf3 -s -B 127.0.0.1 -p ") || x.says == "" {
				return 127
			}
			_, _ = io.WriteString(c, x.says)
			if x.want != "" {
				return 1
			}
			_, _ = io.Copy(io.Discard, c)
			gone <- true
			return 0
		}})
		cl, err := ssh.Dial("tcp", srv.Addr, &ssh.ClientConfig{User: "a", Auth: []ssh.AuthMethod{ssh.Password("pw")}, HostKeyCallback: ssh.FixedHostKey(srv.Key.PublicKey())})
		if err != nil {
			t.Fatal(err)
		}
		defer cl.Close()
		port, stop, err := FarIperf(t.Context(), cl, func(string) {})
		if x.want != "" {
			if err == nil || !strings.Contains(err.Error(), x.want) {
				t.Error(err)
			}
			continue
		}
		if err != nil || port < 49152 || port > 65535 {
			t.Fatal(port, err)
		}
		stop()
		select {
		case <-gone:
		case <-time.After(5 * time.Second):
			t.Error("it still runs on the server")
		}
	}
}

// TestSpeedReal needs a real server: iperf3 -s, and
// IPERF_TO=127.0.0.1:5201 go test -v -run SpeedReal ./internal/nettools
func TestSpeedReal(t *testing.T) {
	to := os.Getenv("IPERF_TO")
	if to == "" {
		t.Skip("IPERF_TO has no address")
	}
	host, port, _ := net.SplitHostPort(to)
	n, _ := strconv.Atoi(port)
	for _, x := range []SpeedTest{{Streams: 1}, {Streams: 1, Back: true}, {Streams: 4}, {Streams: 4, Back: true}, {Streams: 1, UDP: true, Mbits: 20}, {Streams: 1, UDP: true, Mbits: 20, Back: true}, {Streams: 3, UDP: true, Mbits: 30}} {
		x.Host, x.Port, x.Seconds = host, n, 2
		s, _, err := measure(t.Context(), x)
		t.Logf("%+v\n%+v", x, s)
		if err != nil || !s.Done || s.Bytes == 0 {
			t.Error(err)
		}
		if x.UDP && (s.Packets == 0 || s.Bits < float64(x.Mbits)*0.8e6 || s.Bits > float64(x.Mbits)*1.2e6) {
			t.Error("not the speed that was asked for")
		}
	}
}

// stuckConn is a channel through SSH whose other side neither reads nor closes.
type stuckConn struct {
	net.Conn
	data bool
}

func (c stuckConn) Write(b []byte) (int, error) {
	if c.data && len(b) > 100 {
		select {}
	}
	return c.Conn.Write(b)
}
func (c stuckConn) Close() error { return nil }

func TestSpeedEndsWithAServerThatNeverLetsGo(t *testing.T) {
	x := fakeIperf(t, nil)
	n := 0
	dial := func(ctx context.Context, network, address string) (net.Conn, error) {
		c, err := (&net.Dialer{}).DialContext(ctx, network, address)
		if err != nil {
			return nil, err
		}
		t.Cleanup(func() { c.Close() })
		n++
		return stuckConn{c, n > 1}, nil
	}
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	x.Seconds = 20
	began := time.Now()
	if err := MeasureSpeed(ctx, dial, x, func(Speed) {}); err != nil {
		t.Error(err)
	}
	if d := time.Since(began); d > letGo+2*time.Second {
		t.Error("it took", d)
	}
}

func TestCount(t *testing.T) {
	for n, want := range map[int64]int64{-5: 0, 7: 7, math.MaxInt64: 1 << 48} {
		if got := count(n); got != want {
			t.Error(n, got)
		}
	}
	if count(math.MaxInt64)*32 < 0 {
		t.Error("32 connections are too many")
	}
}

// half loses every second write, as a full queue on this computer does.
type half struct {
	net.Conn
	n       int
	numbers []uint32
}

func (h *half) Write(b []byte) (int, error) {
	if h.n++; h.n%2 == 0 {
		return 0, errors.New("no buffer space available")
	}
	h.numbers = append(h.numbers, binary.BigEndian.Uint32(b[8:]))
	return len(b), nil
}

func TestUDPThatNeverLeftIsNotLost(t *testing.T) {
	p := &iperf{SpeedTest: SpeedTest{Streams: 1, Mbits: 10}}
	h := &half{}
	f := &flow{conn: h}
	time.AfterFunc(300*time.Millisecond, func() { p.ended.Store(true) })
	p.sendUDP(f)
	if len(h.numbers) < 20 || int(f.packets) != len(h.numbers) {
		t.Errorf("%d were sent, and %d counted", len(h.numbers), f.packets)
	}
	for i, n := range h.numbers {
		if int(n) != i+1 {
			t.Fatalf("number %d has %d", i+1, n)
		}
	}
}

// The server knows of no packets after the last that it got.
func TestUDPThatIsLostAtTheEnd(t *testing.T) {
	for got, want := range map[int64]int64{1000: 0, 995: 0, 500: 500, 0: 1000} {
		here, there := net.Pipe()
		t.Cleanup(func() { here.Close(); there.Close() })
		go func() {
			var size [4]byte
			_, _ = io.ReadFull(there, size[:])
			_, _ = io.CopyN(io.Discard, there, int64(binary.BigEndian.Uint32(size[:])))
			b, _ := json.Marshal(iperfResult{Streams: []iperfStream{{ID: 1, Packets: got}}})
			_, _ = there.Write(append(binary.BigEndian.AppendUint32(nil, uint32(len(b))), b...))
		}()
		var out Speed
		p := &iperf{SpeedTest: SpeedTest{Streams: 1, Mbits: 10, UDP: true}, ctl: here, took: time.Second, flows: []*flow{{packets: 1000}}, tell: func(s Speed) { out = s }}
		p.ended.Store(true)
		if err := p.finish(); err != nil || out.Lost != want {
			t.Errorf("%d arrived: %d are lost, %v", got, out.Lost, err)
		}
	}
}

func TestSpeedToAPortThatIsSilent(t *testing.T) {
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) { <-ctx.Done(); return nil, ctx.Err() }
	err := MeasureSpeed(t.Context(), dial, SpeedTest{Host: "h", Port: 1, Seconds: 1, Streams: 1}, func(Speed) {})
	if !errors.Is(err, errIperfAway) {
		t.Error(err)
	}
}

// lateConn is a control connection on a slow line: what the server says at the
// end comes after all the data that is on its way.
type lateConn struct {
	net.Conn
	late time.Duration
}

func (c *lateConn) Write(b []byte) (int, error) {
	if len(b) == 1 && b[0] == iperfEnd {
		time.Sleep(c.late)
	}
	return c.Conn.Write(b)
}

func TestSpeedOnALineWithMuchOnItsWay(t *testing.T) {
	defer func(a, b time.Duration) { iperfSilence, iperfDrain = a, b }(iperfSilence, iperfDrain)
	iperfSilence = 500 * time.Millisecond
	try := func(back bool, drain time.Duration) (Speed, error) {
		iperfDrain = drain
		x := fakeIperf(t, nil)
		x.Back = back
		first := true
		var last Speed
		err := MeasureSpeed(t.Context(), func(ctx context.Context, network, address string) (net.Conn, error) {
			c, err := (&net.Dialer{}).DialContext(ctx, network, address)
			if first && err == nil {
				first = false
				return &lateConn{c, 1500 * time.Millisecond}, nil
			}
			return c, err
		}, x, func(s Speed) { last = s })
		return last, err
	}
	if s, err := try(true, time.Minute); err != nil || !s.Done || s.Bytes == 0 {
		t.Error("data still came, but:", s, err)
	}
	if _, err := try(true, 100*time.Millisecond); !errors.Is(err, errIperfSilent) {
		t.Error("a server that never stops sending:", err)
	}
}
