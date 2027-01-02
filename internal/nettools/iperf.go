package nettools

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"
)

// This speaks the protocol of iperf3, so that nothing has to be installed here
// and the connections can go through SSH without a port that listens.

// SpeedTest is one test in one direction.
type SpeedTest struct {
	Host    string
	Port    int
	Seconds int
	Streams int
	Back    bool // the server sends
	UDP     bool
	Mbits   int // that UDP tries to send each second
}

// Speed is how it goes, and with Done the result.
type Speed struct {
	Back    bool    `json:"back"`
	Second  float64 `json:"second"` // since the start
	Bits    float64 `json:"bits"`   // each second, since the last; the whole test when done
	Done    bool    `json:"done"`
	Bytes   int64   `json:"bytes"`
	Resent  int64   `json:"resent"` // TCP packets, or -1 when it is not known
	Lost    int64   `json:"lost"`   // UDP packets
	Packets int64   `json:"packets"`
	Jitter  float64 `json:"jitter"` // milliseconds
}

var (
	iperfSilence = 10 * time.Second
	iperfDrain   = 2 * time.Minute // for what was on its way when the time was up
)

const (
	iperfAnswer = 1 << 20 // bytes that the results may have
	tcpBlock    = 128 << 10
	udpBlock    = 1400 // fits in most tunnels
	udpHello    = 0x36373839
)

// The messages of the protocol, a byte each.
const (
	iperfStart    = 1
	iperfRunning  = 2
	iperfEnd      = 4
	iperfAsk      = 9
	iperfStreams  = 10
	iperfStopped  = 11
	iperfExchange = 13
	iperfShow     = 14
	iperfDone     = 16
	iperfBusy     = 0xff
	iperfFailed   = 0xfe
)

var (
	errIperfSilent = errors.New("the iperf3 server stopped answering")
	// ErrNoUDP is for a test through SSH.
	ErrNoUDP      = errors.New("SSH only carries TCP, so UDP cannot be tested through it")
	errIperfAway  = errors.New("the iperf3 server cannot be reached; check the address and the port, and that iperf3 -s runs there")
	errIperfOther = errors.New("something answers, but not as iperf3 does; check the port")
)

func (x SpeedTest) check() error {
	switch {
	case strings.TrimSpace(x.Host) == "":
		return errors.New("write a host name or an address")
	case x.Port < 1 || x.Port > 65535:
		return errors.New("port must be between 1 and 65535")
	case x.Seconds < 1 || x.Seconds > 300 || x.Streams < 1 || x.Streams > 32:
		return errors.New("a speed test takes 1 to 300 seconds, with 1 to 32 connections")
	case x.UDP && (x.Mbits < 1 || x.Mbits > 10000):
		return errors.New("the speed for UDP must be 1 to 10000 Mbit/s")
	}
	return nil
}

// iperfResult is what both sides tell each other at the end.
type iperfResult struct {
	CPU       float64       `json:"cpu_util_total"`
	CPUUser   float64       `json:"cpu_util_user"`
	CPUSystem float64       `json:"cpu_util_system"`
	Resends   int           `json:"sender_has_retransmits"`
	Streams   []iperfStream `json:"streams"`
}

type iperfStream struct {
	ID             int     `json:"id"`
	Bytes          int64   `json:"bytes"`
	Resent         int64   `json:"retransmits"`
	Jitter         float64 `json:"jitter"` // seconds
	Errors         int64   `json:"errors"`
	OmittedErrors  int64   `json:"omitted_errors"`
	Packets        int64   `json:"packets"`
	OmittedPackets int64   `json:"omitted_packets"`
	Start          float64 `json:"start_time"`
	End            float64 `json:"end_time"`
}

// flow is one connection with data.
type flow struct {
	conn  net.Conn
	bytes atomic.Int64

	mu      sync.Mutex // the rest is for UDP
	packets int64
	lost    int64
	jitter  float64 // seconds
	transit float64
}

type iperf struct {
	SpeedTest
	dial  Dial
	tell  func(Speed)
	ctl   net.Conn
	ended atomic.Bool
	met   atomic.Bool // the server has been reached
	began time.Time
	took  time.Duration
	alive func() // the server is not silent

	mu    sync.Mutex
	conns []net.Conn
	shut  bool
	flows []*flow
	work  sync.WaitGroup
}

// MeasureSpeed runs a test against an iperf3 server. dial is nil for this
// computer, or the SSH connection, which only carries TCP.
func MeasureSpeed(ctx context.Context, dial Dial, x SpeedTest, tell func(Speed)) error {
	if err := x.check(); err != nil {
		return err
	}
	if x.UDP && dial != nil {
		return ErrNoUDP
	}
	if dial == nil {
		dial = (&net.Dialer{}).DialContext
	}
	x.Host = strings.Trim(strings.TrimSpace(x.Host), "[]")
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	tell, over := until(tell)
	defer over()
	p := &iperf{SpeedTest: x, dial: dial, tell: tell}
	defer context.AfterFunc(ctx, p.close)()
	silence := time.AfterFunc(iperfSilence, func() { cancel(errIperfSilent) })
	defer silence.Stop()
	p.alive = func() { silence.Reset(iperfSilence) }
	// What waits in an SSH channel is not let go by closing it, only when the
	// other side closes it too, so the other side decides how long that takes.
	result, closed := make(chan error, 1), make(chan struct{})
	go func() {
		defer close(closed)
		defer p.work.Wait()
		defer p.close()
		result <- p.run(ctx, func(d time.Duration) { silence.Reset(d + iperfSilence) })
	}()
	var err error
	select {
	case err = <-result:
	case <-ctx.Done():
	}
	why := context.Cause(ctx)
	select {
	case <-closed:
	case <-time.After(letGo):
	}
	if why != nil {
		if errors.Is(why, errIperfSilent) && !p.met.Load() {
			return errIperfAway
		}
		if errors.Is(why, context.Canceled) || errors.Is(why, context.DeadlineExceeded) {
			return nil
		}
		return why
	}
	return err
}

// keep closes the connection with the others, also when it came too late.
func (p *iperf) keep(c net.Conn) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.conns = append(p.conns, c)
	if p.shut {
		c.Close()
	}
}

func (p *iperf) close() {
	p.ended.Store(true)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.shut = true
	for _, c := range p.conns {
		c.Close()
	}
}

func (p *iperf) connect(ctx context.Context, network string) (net.Conn, error) {
	c, err := p.dial(ctx, network, net.JoinHostPort(p.Host, strconv.Itoa(p.Port)))
	var refused *ssh.OpenChannelError
	if errors.As(err, &refused) && refused.Reason == ssh.Prohibited {
		return nil, errors.New("the SSH server does not allow connections through it")
	}
	if err != nil {
		return nil, errIperfAway
	}
	p.keep(c)
	return c, nil
}

func (p *iperf) run(ctx context.Context, wait func(time.Duration)) (err error) {
	cookie := newCookie()
	first, err := p.greet(ctx, cookie)
	if err != nil {
		return err
	}
	// Each message comes once, and in this order.
	next := []byte{iperfAsk, iperfStreams, iperfStart, iperfRunning, iperfExchange, iperfShow}
	for b := first; ; {
		if len(next) == 2 { // it runs
			wait(time.Duration(p.Seconds) * time.Second)
		} else {
			wait(0)
		}
		if len(next) < 6 {
			if _, err := io.ReadFull(p.ctl, b[:]); err != nil {
				return errors.New("the iperf3 server closed the connection")
			}
		}
		switch b[0] {
		case iperfBusy:
			return errors.New("the iperf3 server is busy with another test; try again in a moment")
		case iperfStopped:
			return errors.New("the iperf3 server was stopped")
		case iperfFailed:
			var code [8]byte
			_, _ = io.ReadFull(p.ctl, code[:])
			return fmt.Errorf("the iperf3 server could not do the test (its error %d)", binary.BigEndian.Uint32(code[:]))
		}
		if len(next) == 0 || b[0] != next[0] {
			return errIperfOther
		}
		next = next[1:]
		switch b[0] {
		case iperfAsk:
			err = p.send(p.wishes())
		case iperfStreams:
			err = p.open(ctx, cookie, wait)
		case iperfRunning:
			p.start(ctx)
		case iperfExchange:
			err = p.finish()
		case iperfShow:
			_, _ = p.ctl.Write([]byte{iperfDone})
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// greet begins a test and gives the first message. A server takes no
// connections for a moment after each test, or says that it is busy with it, so
// it is tried a few times.
func (p *iperf) greet(ctx context.Context, cookie []byte) (b [1]byte, err error) {
	busy := false
	for try := 0; ; try++ {
		if p.ctl, err = p.connect(ctx, "tcp"); err == nil {
			p.met.Store(true)
			if _, err = p.ctl.Write(cookie); err == nil {
				if _, err = io.ReadFull(p.ctl, b[:]); err == nil {
					if b[0] != iperfBusy {
						return b, nil
					}
					busy = true
				}
			}
		}
		if try == 3 || !sleep(ctx, 400*time.Millisecond) {
			switch {
			case busy:
				return [1]byte{iperfBusy}, nil
			case p.met.Load():
				return b, errIperfOther
			}
			return b, err
		}
	}
}

// newCookie is what the server knows the connections of a test by: 36 letters
// and a zero.
func newCookie() []byte {
	const letters = "abcdefghijklmnopqrstuvwxyz234567"
	b := make([]byte, 37)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = letters[b[i]%32]
	}
	b[36] = 0
	return b
}

func (p *iperf) wishes() map[string]any {
	w := map[string]any{"omit": 0, "time": p.Seconds, "num": 0, "blockcount": 0, "parallel": p.Streams, "pacing_timer": 1000, "client_version": "3.16"}
	if p.Back {
		w["reverse"] = true
	}
	if p.UDP {
		w["udp"], w["len"], w["bandwidth"] = true, udpBlock, p.rate()
	} else {
		w["tcp"], w["len"], w["bandwidth"] = true, tcpBlock, 0
	}
	return w
}

// rate is the bits each second of one of the streams.
func (p *iperf) rate() int64 { return int64(p.Mbits) * 1e6 / int64(p.Streams) }

func (p *iperf) send(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = p.ctl.Write(append(binary.BigEndian.AppendUint32(nil, uint32(len(b))), b...))
	return err
}

func (p *iperf) open(ctx context.Context, cookie []byte, wait func(time.Duration)) error {
	for range p.Streams {
		wait(0)
		network := "tcp"
		if p.UDP {
			network = "udp"
		}
		c, err := p.connect(ctx, network)
		if err != nil {
			return err
		}
		if p.UDP {
			err = hello(c)
		} else {
			_, err = c.Write(cookie)
		}
		if err != nil {
			return err
		}
		p.flows = append(p.flows, &flow{conn: c})
	}
	return nil
}

// hello lets the server see where the UDP packets come from.
func hello(c net.Conn) error {
	none := errors.New("UDP does not get through to the iperf3 server; a firewall may stop it")
	if _, err := c.Write(binary.LittleEndian.AppendUint32(nil, udpHello)); err != nil {
		return none
	}
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	var b [udpBlock]byte
	if _, err := c.Read(b[:]); err != nil {
		return none
	}
	return c.SetReadDeadline(time.Time{})
}

func (p *iperf) start(ctx context.Context) {
	p.began = time.Now()
	for _, f := range p.flows {
		p.work.Go(func() {
			switch {
			case p.Back && p.UDP:
				p.receiveUDP(f)
			case p.Back:
				p.receive(f)
			case p.UDP:
				p.sendUDP(f)
			default:
				p.sendTCP(f)
			}
		})
	}
	p.work.Go(func() {
		tick, end := time.NewTicker(time.Second/2), time.NewTimer(time.Duration(p.Seconds)*time.Second)
		defer tick.Stop()
		defer end.Stop()
		var had int64
		last := p.began
		show := func() {
			now, sum := time.Now(), p.sum()
			if d := now.Sub(last); d > 100*time.Millisecond && sum >= had {
				p.tell(Speed{Back: p.Back, Second: now.Sub(p.began).Seconds(), Bits: float64(sum-had) * 8 / d.Seconds(), Resent: -1})
				had, last = sum, now
			}
		}
		for {
			select {
			case <-tick.C:
				show()
			case <-end.C:
				show()
				p.took = time.Since(p.began)
				p.ended.Store(true)
				_, _ = p.ctl.Write([]byte{iperfEnd}) // the other side answers with what it has seen
				return
			case <-ctx.Done():
				return
			}
		}
	})
}

func (p *iperf) sum() (n int64) {
	for _, f := range p.flows {
		n += f.bytes.Load()
	}
	return
}

func (p *iperf) sendTCP(f *flow) {
	b := make([]byte, tcpBlock)
	_, _ = rand.Read(b) // so that nothing on the way can make it smaller
	for !p.ended.Load() {
		n, err := f.conn.Write(b)
		f.bytes.Add(int64(n))
		if err != nil {
			return
		}
	}
}

// receive goes on after the end, so that the server is not stuck with data. On
// a slow line its answer comes behind all that it has sent.
func (p *iperf) receive(f *flow) {
	b := make([]byte, tcpBlock)
	for {
		n, err := f.conn.Read(b)
		if !p.ended.Load() {
			f.bytes.Add(int64(n))
		} else if n > 0 && time.Since(p.began) < time.Duration(p.Seconds)*time.Second+iperfDrain {
			p.alive()
		}
		if err != nil {
			return
		}
	}
}

func (p *iperf) sendUDP(f *flow) {
	b := make([]byte, udpBlock)
	_, _ = rand.Read(b)
	began := time.Now()
	each := float64(udpBlock*8) / float64(p.rate()) // seconds
	const catchUp = 0.05                            // seconds; what is later than that is never sent
	var sent, skipped float64
	for !p.ended.Load() {
		due := time.Since(began).Seconds()/each - sent - skipped
		if due < 1 {
			time.Sleep(time.Duration(min(max((1-due)*each, 0.0002), 0.1) * float64(time.Second)))
			continue
		}
		if late := math.Floor(due - catchUp/each); late > 0 {
			skipped += late
			due -= late
		}
		for ; due >= 1 && !p.ended.Load(); due-- {
			sent++
			now := time.Now()
			binary.BigEndian.PutUint32(b, uint32(now.Unix()))
			binary.BigEndian.PutUint32(b[4:], uint32(now.Nanosecond()/1000))
			binary.BigEndian.PutUint32(b[8:], uint32(int64(sent)))
			n, err := f.conn.Write(b)
			if errors.Is(err, net.ErrClosed) {
				return
			}
			f.bytes.Add(int64(n))
			if err != nil { // it never left, such as when Wi-Fi cannot keep up, so its number is used again
				sent--
				skipped++
			}
		}
		f.mu.Lock()
		f.packets = int64(sent)
		f.mu.Unlock()
	}
}

func (p *iperf) receiveUDP(f *flow) {
	b := make([]byte, 64<<10)
	for {
		n, err := f.conn.Read(b)
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil { // such as a port that was closed for a moment
			time.Sleep(time.Millisecond)
			if p.ended.Load() {
				return
			}
			continue
		}
		if !p.ended.Load() {
			f.got(b[:n], time.Now())
		}
	}
}

// got counts a packet as iperf3 does: a gap is lost, until one comes late.
func (f *flow) got(b []byte, now time.Time) {
	if len(b) < 12 {
		return
	}
	f.bytes.Add(int64(len(b)))
	number := int64(binary.BigEndian.Uint32(b[8:]))
	sent := float64(binary.BigEndian.Uint32(b)) + float64(binary.BigEndian.Uint32(b[4:]))/1e6
	f.mu.Lock()
	defer f.mu.Unlock()
	if number > f.packets {
		f.lost += number - f.packets - 1
		f.packets = number
	} else if f.lost > 0 {
		f.lost--
	}
	transit := float64(now.UnixMicro())/1e6 - sent
	if f.transit != 0 {
		f.jitter += (math.Abs(transit-f.transit) - f.jitter) / 16
	}
	f.transit = transit
}

// finish exchanges the results. What counts is what arrived.
func (p *iperf) finish() error {
	if !p.ended.Load() {
		return errIperfOther
	}
	mine := iperfResult{Resends: -1}
	out := Speed{Back: p.Back, Done: true, Second: p.took.Seconds(), Resent: -1}
	for i, f := range p.flows {
		f.mu.Lock()
		id := i + 1
		if i > 0 {
			id++ // iperf3 has no number 2
		}
		s := iperfStream{ID: id, Bytes: f.bytes.Load(), Packets: f.packets, Errors: f.lost, Jitter: f.jitter, End: out.Second}
		f.mu.Unlock()
		mine.Streams = append(mine.Streams, s)
	}
	if err := p.send(mine); err != nil {
		return err
	}
	var size [4]byte
	if _, err := io.ReadFull(p.ctl, size[:]); err != nil {
		return errIperfSilent
	}
	n := binary.BigEndian.Uint32(size[:])
	if n > iperfAnswer {
		return errIperfOther
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(p.ctl, b); err != nil {
		return errIperfSilent
	}
	var theirs iperfResult
	if json.Unmarshal(b, &theirs) != nil || len(theirs.Streams) != len(mine.Streams) {
		return errIperfOther
	}
	arrived := mine.Streams
	if !p.Back {
		arrived = theirs.Streams
		if t := arrived[0].End - arrived[0].Start; t >= out.Second/2 && t <= out.Second*2 {
			out.Second = t
		}
	} else if theirs.Resends == 1 && !p.UDP {
		out.Resent = 0
		for _, s := range theirs.Streams {
			out.Resent += count(s.Resent)
		}
	}
	for i, s := range arrived {
		out.Bytes += count(s.Bytes)
		out.Packets += count(s.Packets)
		out.Lost += min(count(s.Errors), count(s.Packets))
		// The server knows of nothing after the last that arrived.
		if missing := mine.Streams[i].Packets - count(s.Packets); !p.Back && missing > int64(0.1*float64(p.rate())/(8*udpBlock))+1 {
			out.Packets += missing
			out.Lost += missing
		}
		out.Jitter += min(max(0, s.Jitter), 3600) * 1000 / float64(len(arrived))
	}
	if out.Second > 0 {
		out.Bits = float64(out.Bytes) * 8 / out.Second
	}
	p.tell(out)
	return nil
}

// count is a number that the other side wrote, small enough to be added up.
func count(n int64) int64 { return min(max(0, n), 1<<48) }

// FarIperf starts iperf3 on an SSH server, where only the server itself can
// reach it, and returns when it is ready. It ends with stop, and also when the
// connection is lost, as its terminal is then gone.
func FarIperf(ctx context.Context, cl *ssh.Client, line func(string)) (port int, stop func(), err error) {
	var b [2]byte
	_, _ = rand.Read(b[:])
	port = 49152 + int(binary.BigEndian.Uint16(b[:]))%16384
	cmd := fmt.Sprintf("iperf3 -s -B 127.0.0.1 -p %d", port)
	line("$ " + cmd)
	inner, cancel := context.WithCancel(ctx)
	ready, ended := make(chan struct{}), make(chan struct{})
	var once sync.Once
	// These are read when ended is closed.
	var said string // the last line, which tells why it did not start
	var code int
	var failed error
	go func() {
		defer close(ended)
		code, failed = farRun(inner, cl, cmd, func(s string) {
			said = s
			if strings.Contains(s, "listening") {
				once.Do(func() { close(ready) })
			}
		})
	}()
	stop = func() { cancel(); <-ended }
	late := time.NewTimer(iperfSilence)
	defer late.Stop()
	none := errors.New("iperf3 did not start on the server")
	select {
	case <-ready:
		return port, stop, nil
	case <-late.C:
		stop()
		return 0, nil, none
	case <-ended:
		cancel()
	}
	switch {
	case ctx.Err() != nil:
		return 0, nil, ctx.Err()
	case failed != nil:
		return 0, nil, failed
	case code == 127 || code == 9009:
		return 0, nil, errors.New("iperf3 is not installed on the server; install it there, or write the address of another iperf3 server")
	case said == "":
		return 0, nil, none
	}
	return 0, nil, fmt.Errorf("%w: %s", none, said)
}
