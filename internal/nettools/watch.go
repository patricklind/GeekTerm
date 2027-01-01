package nettools

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"strconv"
	"sync"
	"time"
)

// Watching is what Watch is asked to do.
type Watching struct {
	Every time.Duration // between the rounds
	Route bool          // every step on the way, and not only the host
	Names bool          // ask DNS what the steps are called
	AS    bool          // ask DNS at Team Cymru whose networks the public steps are in
	Size  int           // bytes in each packet; 0: 56, as ping has it
	Hops  int           // the most steps; 0: 30
	Times int           // the rounds; 0: until ctx ends
}

// Echo is what came of one packet.
type Echo struct {
	At    int64   `json:"at"`    // Unix milliseconds, when it was sent
	Round int     `json:"round"` // from 0
	Hop   int     `json:"hop"`   // the steps it was allowed; 0 when only the host is asked
	Last  int     `json:"last"`  // the step that is the host, or 0 while that is not known
	From  string  `json:"from"`  // who answered
	Ms    float64 `json:"ms"`
	State string  `json:"state"` // answer, step, refused or lost
	MPLS  []Label `json:"mpls"`  // what the packet had on it when it came to the step
}

// Found is what was looked up about an address: its name, or whose network it
// is in.
type Found struct {
	Address string `json:"address"`
	Name    string `json:"name"`
	AS      uint32 `json:"as"`
	Owner   string `json:"owner"` // what the network with that number is called
}

// The states of an echo. refused is a router or the host itself that says that
// the host cannot be reached.
const (
	stateAnswer  = "answer"
	stateStep    = "step"
	stateRefused = "refused"
	stateLost    = "lost"
)

const (
	usualHops = 30
	maxHops   = 64
	maxData   = 1472 // in a packet, so that it is not divided on a common network
	maxData6  = 1452 // the same with IPv6, which has a longer header
	usualData = 56
	beyond    = 5  // silent steps that are still asked, after the last that answers
	wholeWay  = 10 // the rounds between those where all steps are asked again
	echoWait  = 3 * time.Second
	maxEvery  = time.Minute
	firstPace = 25 * time.Millisecond // between the steps
)

type answer struct {
	from  netip.Addr
	ms    float64
	state string
	mpls  []Label
}

// echoer sends echo requests without the rights of an administrator. ask waits
// until an answer came or echoWait has passed, and can be used by many at once.
// An error means that the packet could not be sent.
type echoer interface {
	ask(ctx context.Context, hops int) (answer, error)
	close()
}

// Watch asks a host, or every step on the way to it, again and again until ctx
// ends. found is given what was looked up about those that answered.
func Watch(ctx context.Context, a netip.Addr, w Watching, echo func(Echo), found func(Found)) error {
	if w.Every < time.Second || w.Every > maxEvery {
		return errors.New("the time between them must be 1 to 60 seconds")
	}
	if w.Size < 0 || w.Size > maxData {
		return errors.New("the size must be 0 to 1472 bytes")
	}
	if a.Is6() && w.Size > maxData6 {
		return errors.New("with IPv6 there can be at most 1452 bytes in each")
	}
	if w.Hops < 0 || w.Hops > maxHops {
		return errors.New("there can be 1 to 64 steps")
	}
	if w.Times < 0 || w.Times > 100000 {
		return errors.New("that is too many times")
	}
	if w.Size == 0 {
		w.Size = usualData
	}
	e, err := newEchoer(a, w.Size)
	if err != nil {
		return err
	}
	defer e.close()
	return watch(ctx, e, w, echo, found)
}

func watch(ctx context.Context, e echoer, w Watching, echo func(Echo), found func(Found)) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	r := route{limit: w.Hops}
	if r.limit == 0 {
		r.limit = usualHops
	}
	tell, over := until(func(x Found) { found(x) })
	defer over()
	names, owners := &finder{ask: nameOf, tell: tell}, &finder{ask: (&networks{text: net.DefaultResolver.LookupTXT}).of, tell: tell}
	var all sync.WaitGroup
	defer all.Wait()
	one := func(round, hop int, of *sync.WaitGroup) {
		defer all.Done()
		defer of.Done()
		at := time.Now()
		got, err := e.ask(ctx, hop)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			got = answer{state: stateLost}
		}
		last, show := r.seen(round, hop, got, err)
		if !show {
			return
		}
		x := Echo{At: at.UnixMilli(), Round: round, Hop: hop, Last: last, Ms: got.ms, State: got.state, MPLS: got.mpls}
		if got.from.IsValid() {
			x.From = got.from.String()
			if w.Names && found != nil {
				names.find(ctx, got.from)
			}
			if w.AS && found != nil && public(got.from) {
				owners.find(ctx, got.from)
			}
		}
		echo(x)
	}
	tick := time.NewTicker(w.Every)
	defer tick.Stop()
	for round := 0; ; round++ {
		of := &sync.WaitGroup{}
		if !w.Route {
			all.Add(1)
			of.Add(1)
			go one(round, 0, of)
		} else {
			pace := firstPace
			if round > 0 { // spread, as routers answer only so many at a time
				pace = min(w.Every/time.Duration(r.most(round)+1), 50*time.Millisecond)
			}
			for hop := 1; hop <= r.most(round); hop++ {
				all.Add(1)
				of.Add(1)
				go one(round, hop, of)
				if !sleep(ctx, pace) {
					break
				}
			}
		}
		if round == 0 {
			// When nothing at all can be sent, it is told why. Later it is only
			// shown as lost, as the network may come back.
			all.Go(func() {
				of.Wait()
				if err := r.cannot(); err != nil {
					cancel(err)
				}
			})
		}
		next := tick.C
		if w.Times > 0 && round+1 >= w.Times {
			all.Wait() // for the last answers, and what is looked up about them
			names.wait()
			owners.wait()
			cancel(nil)
			next = nil
		}
		select {
		case <-next:
		case <-ctx.Done():
			if err := context.Cause(ctx); !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
				return err
			}
			return nil
		}
	}
}

func sleep(ctx context.Context, d time.Duration) bool {
	select {
	case <-time.After(d):
		return true
	case <-ctx.Done():
		return false
	}
}

// route keeps how far it is to the host, which can change.
type route struct {
	limit int // the most steps
	mu    sync.Mutex
	host  int // 0 while it has not answered
	when  int // the round that told
	far   int // the last step that has answered
	sent  bool
	err   error
}

// most is how many steps are asked in a round.
func (r *route) most(round int) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.host > 0 {
		return r.host
	}
	if round%wholeWay == 0 { // the host may be behind more silent steps, or have come back
		return r.limit
	}
	return min(r.limit, r.far+beyond)
}

// seen takes an answer into account, and tells whether it is on the way.
func (r *route) seen(round, hop int, a answer, err error) (last int, show bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err != nil {
		r.err = err
	} else {
		r.sent = true
	}
	if hop == 0 {
		return 0, true
	}
	if a.state != stateLost {
		r.far = max(r.far, hop)
	}
	switch end := a.state == stateAnswer || a.state == stateRefused; {
	case round < r.when: // late; what is newer counts
	case end && (r.host == 0 || hop < r.host):
		r.host, r.when = hop, round
	case a.state == stateStep && hop >= r.host && r.host > 0 && round > r.when: // the way is longer now
		r.host, r.when, r.far = 0, round, hop
	}
	return r.host, r.host == 0 || hop <= r.host
}

func (r *route) cannot() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.sent {
		return nil
	}
	return r.err
}

var errNoWay = errors.New("there is no way to this address; check the network or the VPN")

// zone is the number of a network card that an IPv6 address is for.
func zone(name string) uint32 {
	if n, err := strconv.ParseUint(name, 10, 32); err == nil {
		return uint32(n)
	}
	if i, err := net.InterfaceByName(name); err == nil {
		return uint32(i.Index)
	}
	return 0
}

// request makes an echo request. The system writes the checksum for IPv6.
func request(v4 bool, id, seq uint16, size int) []byte {
	b := make([]byte, 8+size)
	b[0] = 128
	if v4 {
		b[0] = 8
	}
	binary.BigEndian.PutUint16(b[4:], id)
	binary.BigEndian.PutUint16(b[6:], seq)
	for i := 8; i < len(b); i++ {
		b[i] = byte(i)
	}
	if v4 {
		binary.BigEndian.PutUint16(b[2:], checksum(b))
	}
	return b
}

func checksum(b []byte) uint16 {
	var sum uint32
	for i := 0; i+1 < len(b); i += 2 {
		sum += uint32(binary.BigEndian.Uint16(b[i:]))
	}
	if len(b)%2 == 1 {
		sum += uint32(b[len(b)-1]) << 8
	}
	for sum > 0xffff {
		sum = sum>>16 + sum&0xffff
	}
	return ^uint16(sum)
}

// readReply finds which request an ICMP message from the network answers. It
// may be about the packets of other programs, or be cut short. labels is what a
// router says that the packet had on it.
func readReply(v4 bool, b []byte) (id, seq uint16, state string, labels []Label, ok bool) {
	if v4 && len(b) > 0 && b[0]>>4 == 4 { // macOS gives the IP header too
		b = afterIPv4(b)
	}
	if len(b) < 8 {
		return
	}
	reply, unreachable, exceeded, asked := byte(129), byte(1), byte(3), byte(128)
	if v4 {
		reply, unreachable, exceeded, asked = 0, 3, 11, 8
	}
	switch b[0] {
	case reply:
		return binary.BigEndian.Uint16(b[4:]), binary.BigEndian.Uint16(b[6:]), stateAnswer, nil, true
	case unreachable:
		state = stateRefused
	case exceeded:
		state = stateStep
	default:
		return
	}
	// It has the start of the packet that it is about, and how long that is: in
	// 4 bytes for IPv4, and 8 for IPv6.
	long := int(b[4]) * 8
	if v4 {
		long = int(b[5]) * 4
	}
	b = b[8:]
	labels = labelsAfter(b, long)
	if v4 {
		if len(b) < 20 || b[0]>>4 != 4 || b[9] != 1 {
			return
		}
		b = afterIPv4(b)
	} else {
		if len(b) < 40 || b[0]>>4 != 6 || b[6] != 58 {
			return
		}
		b = b[40:]
	}
	if len(b) < 8 || b[0] != asked {
		return
	}
	return binary.BigEndian.Uint16(b[4:]), binary.BigEndian.Uint16(b[6:]), state, labels, true
}

func afterIPv4(b []byte) []byte {
	n := int(b[0]&15) * 4
	if n < 20 || n > len(b) {
		return nil
	}
	return b[n:]
}
