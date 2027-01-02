// Package direct keeps the computers of one user alike without a cloud program:
// they send each other the files of package cloud, over the local network or a
// VPN such as Tailscale. There is no server.
//
// Being on the same network gives no right to anything. Each computer has a key
// pair of its own, and talks only to computers whose public keys it knows, over
// TLS 1.3 with both ends checked. A new one is let in with a code that is shown
// on one computer and typed on the other.
package direct

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"log/slog"
	"maps"
	"math/big"
	"net"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/geekterm/geekterm/internal/cloud"
)

const (
	// Port is where the computers find each other, when nothing else uses it.
	Port  = 47470
	ports = 5 // tried after each other

	protoSync = "geekterm-sync/1"
	protoPair = "geekterm-pair/1"

	shake   = 10 * time.Second // for TLS
	idle    = 30 * time.Second // without a byte
	longest = 15 * time.Minute // one conversation
	dial    = 5 * time.Second
	atOnce  = 16               // conversations that others have started
	pairs   = 4                // of them with computers that are not known
	prove   = 20 * time.Second // to show that the code is known
	most    = 5 * time.Minute  // between tries to reach one that does not answer
)

// Book is what a computer remembers about the others, beside their files.
type Book struct {
	// Paired are those that it has met itself, or that stand for one that was
	// removed. Whoever they have let in may take part too, and so on.
	Paired []string `json:"paired,omitempty"`
	// Removed may not take part any more, and the name of the computer that said so.
	Removed map[string]string `json:"removed,omitempty"`
	// Mine are those of Removed that were removed on this computer.
	Mine []string `json:"mine,omitempty"`
	// Reach are addresses that the user has typed.
	Reach map[string]string `json:"reach,omitempty"`
	// Out is the name of the computer that removed this one.
	Out string `json:"out,omitempty"`
}

func (b Book) clone() Book {
	return Book{slices.Clone(b.Paired), maps.Clone(b.Removed), slices.Clone(b.Mine), maps.Clone(b.Reach), b.Out}
}

// Seen is how it went with a computer the last time.
type Seen struct {
	At      int64  // when it was last talked to, in milliseconds
	Away    bool   // it does not answer now
	Refused bool   // it does not know this one
	Addr    string // where it was last reached
}

// try is how it went with a computer that did not answer.
type try struct {
	at    time.Time
	fails int
}

// Node is this computer among the others.
type Node struct {
	Device string
	// Save keeps the book. News is told when files from others have come.
	Save func(Book) error
	News func()

	key  ed25519.PrivateKey
	cert tls.Certificate
	ctx  context.Context
	stop context.CancelFunc
	wg   sync.WaitGroup
	slot chan struct{}
	door chan struct{} // the same for those that are not known

	mu     sync.Mutex
	book   Book
	folder *cloud.Folder
	seen   map[string]Seen
	found  map[string]string // by computer: where it answered a question
	asked  time.Time
	tried  map[string]try
	spots  string              // the addresses of this computer the last time
	far    map[netip.Addr]bool // that were not answered, to log each once
	offer  *offer
	ln     net.Listener
	udp    net.PacketConn
}

// New makes one from its seed. It does not open anything.
func New(seed []byte, book Book) (*Node, error) {
	key := ed25519.NewKeyFromSeed(seed)
	pub := key.Public().(ed25519.PublicKey)
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		return nil, err
	}
	// It is only the envelope of the key. Nobody looks at the dates.
	t := &x509.Certificate{SerialNumber: serial, NotBefore: time.Unix(0, 0), NotAfter: time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)}
	der, err := x509.CreateCertificate(rand.Reader, t, t, pub, key)
	if err != nil {
		return nil, err
	}
	n := &Node{Device: cloud.Device(pub), key: key, cert: tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key},
		book: book.clone(), seen: map[string]Seen{}, found: map[string]string{}, slot: make(chan struct{}, atOnce), door: make(chan struct{}, pairs), tried: map[string]try{}, far: map[netip.Addr]bool{},
		Save: func(Book) error { return nil }, News: func() {}}
	n.ctx, n.stop = context.WithCancel(context.Background())
	return n, nil
}

// Folder makes the folder of this computer for a synchronisation.
func (n *Node) Folder(dir, id string, key []byte) *cloud.Folder {
	return cloud.Direct(dir, id, key, n.key)
}

// Use says which synchronisation it takes part in; nil is none.
func (n *Node) Use(f *cloud.Folder) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.folder = f
}

// Listen opens the port. Until then nobody can reach this computer.
func (n *Node) Listen(port int) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.ln != nil {
		return nil
	}
	var l net.ListenConfig
	ln, err := net.Listener(nil), errors.New("")
	for p := port; err != nil && p < port+ports; p++ {
		ln, err = l.Listen(n.ctx, "tcp", ":"+strconv.Itoa(p))
		if port == 0 {
			break
		}
	}
	if err != nil {
		if ln, err = l.Listen(n.ctx, "tcp", ":0"); err != nil {
			return err
		}
	}
	n.ln = ln
	n.wg.Go(func() { n.accept(ln) })
	// Only on the usual port, which is the one that is asked. Without it the
	// others need an address.
	if port == Port {
		if n.udp, err = l.ListenPacket(n.ctx, "udp4", ":"+strconv.Itoa(Port)); err != nil {
			slog.Warn("synchronisation: this computer cannot be found by itself", "error", err)
			n.udp = nil
		} else {
			udp := n.udp
			n.wg.Go(func() { n.answer(udp) })
		}
	}
	return nil
}

// enter tells Close to wait, until n.wg.Done. It is false when it is closed.
func (n *Node) enter() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.ctx.Err() != nil {
		return false
	}
	n.wg.Add(1)
	return true
}

// Close ends everything that is under way, and waits for it.
func (n *Node) Close() {
	n.stop()
	n.mu.Lock()
	if n.ln != nil {
		n.ln.Close()
	}
	if n.udp != nil {
		n.udp.Close()
	}
	n.mu.Unlock()
	n.wg.Wait()
}

// Port is the one that it listens on, 0 for none.
func (n *Node) Port() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.ln == nil {
		return 0
	}
	return n.ln.Addr().(*net.TCPAddr).Port
}

// Me is what the others are told about this computer.
func (n *Node) Me() *cloud.Peer {
	p := &cloud.Peer{Key: n.key.Public().(ed25519.PublicKey), Port: n.Port(), Addrs: []string{}}
	for _, a := range Addresses() {
		p.Addrs = append(p.Addrs, a.String())
	}
	return p
}

// Book gives a copy of what is remembered.
func (n *Node) Book() Book {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.book.clone()
}

// Change changes the book and keeps it.
func (n *Node) Change(f func(*Book)) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	b := n.book.clone()
	f(&b)
	if err := n.Save(b); err != nil {
		return err
	}
	n.book = b
	return nil
}

// Seen tells how it goes with each computer.
func (n *Node) Seen() map[string]Seen {
	n.mu.Lock()
	defer n.mu.Unlock()
	return maps.Clone(n.seen)
}

// trusted finds who may take part: those in the book, whoever they have let in,
// and so on. Nobody is let in by one that was removed.
func trusted(me string, b Book, heads map[string]*cloud.File) map[string]bool {
	out := map[string]bool{}
	next := slices.Clone(b.Paired)
	part := 0 // those that take part; one that has left only names others
	for len(next) > 0 && len(out) < cloud.MaxFiles {
		d := next[0]
		next = next[1:]
		if _, gone := b.Removed[d]; gone || out[d] || d == me || !cloud.Proper(d) {
			continue
		}
		h := heads[d]
		if h != nil && !h.Left {
			if part++; part > cloud.MaxComputers {
				continue
			}
		}
		out[d] = true
		if h != nil {
			next = append(next, h.Vouched...)
		}
	}
	return out
}

// Others are the computers that may take part, with what is known of them. One
// that has left is among them.
func (n *Node) Others() map[string]*cloud.File {
	n.mu.Lock()
	f, b := n.folder, n.book.clone()
	n.mu.Unlock()
	out := map[string]*cloud.File{}
	if f == nil {
		return out
	}
	heads := f.Heads()
	for d := range trusted(n.Device, b, heads) {
		if h := heads[d]; h != nil {
			out[d] = h
		}
	}
	return out
}

// Remove shuts a computer out. The others do it too when they hear of it.
func (n *Node) Remove(device, name string) error {
	others := n.Others()
	if others[device] == nil {
		return errors.New("the computer does not take part")
	}
	return n.Change(func(b *Book) {
		// This one now stands for those that the other had let in.
		for d := range others {
			if d != device && !slices.Contains(b.Paired, d) {
				b.Paired = append(b.Paired, d)
			}
		}
		b.remove(device, name)
		if !slices.Contains(b.Mine, device) {
			b.Mine = append(b.Mine, device)
		}
	})
}

// Gone are the removed ones to tell the others about: those that were removed
// here first, as there is only room for so many.
func (b Book) Gone() []string {
	rest := []string{}
	for d := range b.Removed {
		if !slices.Contains(b.Mine, d) {
			rest = append(rest, d)
		}
	}
	slices.Sort(rest)
	out := append(slices.Clone(b.Mine), rest...)
	out = out[:min(len(out), cloud.MaxNamed)]
	slices.Sort(out)
	return out
}

// room makes place for one more that was removed. Those that nobody lets in any
// more need not be remembered.
func (b *Book) room(in map[string]bool, heads map[string]*cloud.File) bool {
	if len(b.Removed) < cloud.MaxNamed {
		return true
	}
	need := map[string]bool{}
	for d := range in {
		if h := heads[d]; h != nil {
			for _, v := range h.Vouched {
				need[v] = true
			}
		}
	}
	maps.DeleteFunc(b.Removed, func(d, _ string) bool { return !need[d] && !slices.Contains(b.Mine, d) })
	return len(b.Removed) < 2*cloud.MaxNamed
}

func (b *Book) remove(device, by string) {
	if b.Removed == nil {
		b.Removed = map[string]string{}
	}
	b.Removed[device] = by
	b.Paired = slices.DeleteFunc(b.Paired, func(d string) bool { return d == device })
	delete(b.Reach, device)
}

// learn takes in what the others say about who was removed.
func (n *Node) learn(f *cloud.Folder) error {
	heads, b := f.Heads(), n.Book()
	old := b.clone()
	out := b.Out
	for again := true; again; {
		again = false
		in := trusted(n.Device, b, heads)
		for _, d := range slices.Sorted(maps.Keys(in)) {
			if heads[d] == nil {
				continue
			}
			for _, r := range heads[d].Removed {
				if r == n.Device {
					out = plain(heads[d].Name)
					if out == "" {
						out = "?"
					}
					continue
				}
				// Only those that could take part matter. It is looked at again
				// when one of them turns up.
				if _, known := b.Removed[r]; known || !in[r] || !b.room(in, heads) {
					continue
				}
				b.remove(r, plain(heads[d].Name))
				// The one that is gone may have been the only one to let others in
				// here. Then whoever said so stands for them. But as long as
				// somebody else is known, that one tells who takes part.
				if len(trusted(n.Device, b, heads)) == 0 {
					b.Paired = append(b.Paired, d)
				}
				again = true
				break // others may be out with it
			}
			if again {
				break
			}
		}
	}
	if maps.Equal(b.Removed, old.Removed) && out == b.Out {
		return nil
	}
	return n.Change(func(x *Book) {
		for _, d := range b.Paired {
			if !slices.Contains(x.Paired, d) {
				x.Paired = append(x.Paired, d)
			}
		}
		maps.DeleteFunc(x.Removed, func(d, _ string) bool {
			_, still := b.Removed[d]
			_, before := old.Removed[d]
			return before && !still
		})
		for d, by := range b.Removed {
			if _, known := x.Removed[d]; !known {
				x.remove(d, by)
			}
		}
		x.Out = out
	})
}

// ---- TLS ----

var (
	errStranger = errors.New("an unknown computer")
)

// keyOf gives the key of the other end. TLS has checked that it has the private
// one.
func keyOf(s tls.ConnectionState) ed25519.PublicKey {
	if s.Version != tls.VersionTLS13 || len(s.PeerCertificates) != 1 {
		return nil
	}
	k, _ := s.PeerCertificates[0].PublicKey.(ed25519.PublicKey)
	return k
}

func (n *Node) serverTLS() *tls.Config {
	return &tls.Config{
		MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{n.cert}, ClientAuth: tls.RequireAnyClientCert,
		NextProtos: []string{protoSync, protoPair}, SessionTicketsDisabled: true,
		VerifyConnection: func(s tls.ConnectionState) error {
			k := keyOf(s)
			if k == nil {
				return errStranger
			}
			switch s.NegotiatedProtocol { // it is empty when the other end did not say
			case protoSync:
				if h := n.Others()[cloud.Device(k)]; h != nil && !h.Left {
					return nil
				}
			case protoPair:
				if n.offering() != nil {
					return nil
				}
			}
			return errStranger
		},
	}
}

// clientTLS is for one computer, or for any one when it is "": then the code
// must prove which one it is.
func (n *Node) clientTLS(proto, device string) *tls.Config {
	return &tls.Config{
		MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{n.cert}, NextProtos: []string{proto},
		// There is no authority that could sign for these computers. The key
		// itself is compared below.
		InsecureSkipVerify: true, // #nosec G402
		VerifyConnection: func(s tls.ConnectionState) error {
			k := keyOf(s)
			if k == nil || s.NegotiatedProtocol != proto || device != "" && cloud.Device(k) != device {
				return errStranger
			}
			return nil
		},
	}
}

// slow gives up when nothing has come or gone for a while.
type slow struct {
	net.Conn
	end time.Time
}

func (c *slow) next() time.Time {
	if t := time.Now().Add(idle); t.Before(c.end) {
		return t
	}
	return c.end
}

func (c *slow) Read(b []byte) (int, error) {
	_ = c.SetReadDeadline(c.next())
	return c.Conn.Read(b)
}

func (c *slow) Write(b []byte) (int, error) {
	_ = c.SetWriteDeadline(c.next())
	return c.Conn.Write(b)
}

func (n *Node) accept(ln net.Listener) {
	for {
		c, err := ln.Accept()
		if err != nil {
			if n.ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return
			}
			select { // such as too many open files
			case <-n.ctx.Done():
				return
			case <-time.After(time.Second):
			}
			continue
		}
		if a, err := netip.ParseAddrPort(c.RemoteAddr().String()); err != nil || !near(a.Addr()) {
			n.refuse(a.Addr())
			c.Close()
			continue
		}
		select {
		case n.slot <- struct{}{}:
			n.wg.Go(func() {
				free := sync.OnceFunc(func() { <-n.slot })
				defer free()
				defer c.Close()
				defer context.AfterFunc(n.ctx, func() { c.Close() })()
				n.serve(c, free)
			})
		default:
			c.Close()
		}
	}
}

// refuse notes an address that is not answered, so that it can be found out why
// two computers do not reach each other.
func (n *Node) refuse(a netip.Addr) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if !n.far[a] && len(n.far) < 100 {
		n.far[a] = true
		slog.Info("synchronisation: a computer that is not on a network of this one was not answered", "address", a.String())
	}
}

// serve talks with one that has called. free is for when it is not one of those
// that take part: they have places of their own, and little time.
func (n *Node) serve(raw net.Conn, free func()) {
	pace := &slow{raw, time.Now().Add(longest)}
	c := tls.Server(pace, n.serverTLS())
	ctx, stop := context.WithTimeout(n.ctx, shake)
	defer stop()
	if c.HandshakeContext(ctx) != nil {
		return
	}
	s := c.ConnectionState()
	device := cloud.Device(keyOf(s))
	if s.NegotiatedProtocol == protoPair {
		free()
		select {
		case n.door <- struct{}{}:
			defer func() { <-n.door }()
		default:
			return
		}
		pace.end = time.Now().Add(prove)
		n.show(c, func() { pace.end = time.Now().Add(longest) })
		return
	}
	n.mu.Lock()
	f := n.folder
	n.mu.Unlock()
	if f == nil {
		return
	}
	news, err := n.exchange(c, f, device)
	if err != nil {
		slog.Info("synchronisation: a conversation was not finished", "error", err)
	} else {
		n.met(device, "")
	}
	if news {
		n.News()
	}
}

func (n *Node) met(device, addr string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if addr == "" {
		addr = n.seen[device].Addr
	}
	n.seen[device] = Seen{At: time.Now().UnixMilli(), Addr: addr}
	delete(n.tried, device)
}

// connect finds the first of several addresses where the right computer answers.
func (n *Node) connect(ctx context.Context, addrs []string, proto, device string) (*tls.Conn, string, error) {
	if len(addrs) == 0 {
		return nil, "", errors.New("no address")
	}
	type answer struct {
		c    *tls.Conn
		addr string
		err  error
	}
	ctx, stop := context.WithTimeout(ctx, shake)
	defer stop()
	all := make(chan answer, len(addrs))
	for _, a := range addrs {
		go func() {
			d := net.Dialer{Timeout: dial}
			raw, err := d.DialContext(ctx, "tcp", a)
			if err != nil {
				all <- answer{err: err}
				return
			}
			c := tls.Client(&slow{raw, time.Now().Add(longest)}, n.clientTLS(proto, device))
			if err := c.HandshakeContext(ctx); err != nil {
				raw.Close()
				all <- answer{err: err}
				return
			}
			all <- answer{c, a, nil}
		}()
	}
	var best error
	for i := range addrs {
		x := <-all
		if x.err != nil {
			best = errors.Join(best, x.err)
			continue
		}
		stop()
		go func() {
			for range len(addrs) - i - 1 {
				if y := <-all; y.c != nil {
					y.c.Close()
				}
			}
		}()
		return x.c, x.addr, nil
	}
	return nil, "", best
}

// refused tells whether TLS at the other end said no. That comes with the first
// answer, after the handshake is done here.
func refused(err error) bool {
	return err != nil && strings.Contains(err.Error(), "remote error: tls")
}

// Hostname is the name of this computer, for people.
func Hostname() string {
	h, _ := os.Hostname()
	return plain(strings.TrimSuffix(h, ".local"))
}

// plain takes out what cannot be seen, and what is too long for a name.
func plain(s string) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, s))
	if r := []rune(s); len(r) > 63 {
		s = string(r[:63])
	}
	return s
}
