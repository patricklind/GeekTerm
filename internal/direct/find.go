package direct

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Finding each other on the local network. Nothing is sent by itself as long as
// the others are where they were. A question goes to everybody on the network;
// an answer only to the one that asked, and it is smaller than the question, so
// that it is of no use for flooding others.
//
// There are two questions: "who shows a code?", which anybody may ask, and is
// only answered while one is shown, and "where are the others?", which only
// those that take part understand. What an answer says is not trusted: it is
// only an address to try, and TLS tells who is there.

const (
	askCode   = "GTASK1c\n"
	askMember = "GTASK1m\n"
	reply     = "GTHERE1\n"
	askSize   = 256
	tagSize   = 16
)

// Found is a computer that shows a code.
type Found struct {
	Name    string `json:"name"`
	Address string `json:"address"`
}

func tag(key []byte, parts ...[]byte) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte("geekterm find\n"))
	for _, p := range parts {
		m.Write(p)
	}
	return m.Sum(nil)[:tagSize]
}

type here struct {
	Port int    `json:"p"`
	Name string `json:"n,omitempty"`
	ID   string `json:"i,omitempty"` // of the code, for a computer with several addresses
}

func (n *Node) answer(udp net.PacketConn) {
	buf := make([]byte, 1500)
	var window time.Time
	count := 0
	for {
		size, from, err := udp.ReadFrom(buf)
		if err != nil {
			if n.ctx.Err() != nil {
				return
			}
			time.Sleep(100 * time.Millisecond) // Windows tells here about answers that did not arrive
			continue
		}
		a, err := netip.ParseAddrPort(from.String())
		if err != nil || !near(a.Addr()) || size != askSize {
			continue
		}
		if time.Since(window) > time.Second {
			window, count = time.Now(), 0
		}
		if count++; count > 20 {
			continue
		}
		q := buf[:size]
		nonce := q[len(askCode) : len(askCode)+tagSize]
		n.mu.Lock()
		f := n.folder
		n.mu.Unlock()
		x, o := here{Port: n.Port()}, n.offering()
		var sign []byte
		switch {
		case bytes.HasPrefix(q, []byte(askCode)) && o != nil:
			x.Name, x.ID = Hostname(), o.id
			sign = make([]byte, tagSize)
		case bytes.HasPrefix(q, []byte(askMember)) && f != nil && hmac.Equal(q[len(askMember)+tagSize:][:tagSize], tag(f.Key, nonce)):
			sign = tag(f.Key, nonce, []byte(n.Device), binary.BigEndian.AppendUint16(nil, uint16(x.Port)))
		default:
			continue
		}
		b, _ := json.Marshal(x)
		if out := slices.Concat([]byte(reply), nonce, sign, b); len(out) < askSize {
			_, _ = udp.WriteTo(out, from)
		}
	}
}

// ask sends a question to every network of this computer and gives the answers.
func ask(ctx context.Context, kind string, sign func(nonce []byte) []byte, got func(from netip.Addr, nonce, tag []byte, x here)) {
	var l net.ListenConfig
	udp, err := l.ListenPacket(ctx, "udp4", ":0")
	if err != nil {
		return
	}
	defer udp.Close()
	q := make([]byte, askSize)
	copy(q, kind)
	nonce := q[len(kind) : len(kind)+tagSize]
	rand.Read(nonce)
	copy(q[len(kind)+tagSize:], sign(nonce))
	for _, a := range everybody() {
		_, _ = udp.WriteTo(q, net.UDPAddrFromAddrPort(netip.AddrPortFrom(a, Port)))
	}
	end := time.Now().Add(askWait)
	_ = udp.SetReadDeadline(end)
	defer context.AfterFunc(ctx, func() { udp.Close() })()
	buf := make([]byte, 1500)
	for range 200 {
		size, from, err := udp.ReadFrom(buf)
		if err != nil {
			if time.Now().Before(end) && ctx.Err() == nil {
				continue
			}
			return
		}
		a, err := netip.ParseAddrPort(from.String())
		b, ok := bytes.CutPrefix(buf[:size], []byte(reply))
		if err != nil || !ok || len(b) < 2*tagSize || !bytes.Equal(b[:tagSize], nonce) || !near(a.Addr()) {
			continue
		}
		var x here
		if json.Unmarshal(b[2*tagSize:], &x) == nil && x.Port >= 1024 && x.Port <= 65535 {
			got(a.Addr().Unmap(), nonce, b[tagSize:2*tagSize], x)
		}
	}
}

// everybody are the addresses that reach all computers on a network.
func everybody() []netip.Addr {
	out := []netip.Addr{}
	list, _ := net.Interfaces()
	for _, i := range list {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagBroadcast == 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, x := range addrs {
			p, err := netip.ParsePrefix(x.String())
			if err != nil || !p.Addr().Is4() || p.Bits() > 30 || p.Addr().IsLinkLocalUnicast() {
				continue
			}
			out = append(out, last(p))
		}
	}
	slices.SortFunc(out, netip.Addr.Compare)
	return slices.Compact(out)
}

// last is the address of a network that all computers on it listen to.
func last(p netip.Prefix) netip.Addr {
	b := p.Addr().As4()
	all := binary.BigEndian.Uint32(b[:]) | (1<<(32-p.Bits()) - 1)
	return netip.AddrFrom4([4]byte(binary.BigEndian.AppendUint32(nil, all)))
}

// Find gives the computers on the local network that show a code.
func (n *Node) Find(ctx context.Context) []Found {
	out := []Found{}
	own := n.Port()
	mine := Addresses()
	known := map[string]bool{}
	ask(ctx, askCode, func([]byte) []byte { return nil }, func(from netip.Addr, _, _ []byte, x here) {
		f := Found{plain(x.Name), netip.AddrPortFrom(from, uint16(x.Port)).String()}
		if f.Name == "" || x.ID != "" && known[x.ID] || own != 0 && x.Port == own && slices.Contains(mine, from) || slices.Contains(out, f) || len(out) >= 20 {
			return
		}
		known[x.ID] = true
		out = append(out, f)
	})
	slices.SortFunc(out, func(a, b Found) int { return strings.Compare(a.Name+a.Address, b.Name+b.Address) })
	return out
}

// where asks where some computers are now.
func (n *Node) where(ctx context.Context, key []byte, devices []string) map[string]string {
	out := map[string]string{}
	ask(ctx, askMember, func(nonce []byte) []byte { return tag(key, nonce) }, func(from netip.Addr, nonce, got []byte, x here) {
		for _, d := range devices {
			if hmac.Equal(got, tag(key, nonce, []byte(d), binary.BigEndian.AppendUint16(nil, uint16(x.Port)))) {
				out[d] = net.JoinHostPort(from.String(), strconv.Itoa(x.Port))
			}
		}
	})
	return out
}
