// Package tftp is a small TFTP server (RFC 1350, 2347, 2348 and 2349) for
// giving equipment its firmware and taking its configurations. The protocol
// has no login and no encryption, so it only runs while the user wants it to,
// shows one folder, and answers only the networks it is told to.
package tftp

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/netip"
	"os"
	"path"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	opRead = 1 + iota
	opWrite
	opData
	opAck
	opError
	opOptions
)

const (
	codeOther = iota
	codeMissing
	codeDenied
	codeFull
	codeIllegal
	codeUnknown
	codeExists
	codeOption
)

const (
	maxTransfers = 32
	maxEach      = 8 // from one address
	maxFile      = 4 << 30
	maxBlock     = 8192 // some systems cannot send more than 9 kB at once
	patience     = 30   // times the first wait: equipment erases flash, or is still making what it sends
)

// Event tells of one file.
type Event struct {
	ID    int64  `json:"id"`
	Peer  string `json:"peer"`
	Name  string `json:"name"`
	Up    bool   `json:"up"` // to this computer
	Done  int64  `json:"done"`
	Size  int64  `json:"size"`  // -1 when it is not known
	State string `json:"state"` // running, done, failed, refused
	Error string `json:"error"`
}

type Options struct {
	Addr  string // host:port to listen on
	Dir   string
	Write bool           // files may be received
	Allow []netip.Prefix // who may ask
	Emit  func(Event)

	retry time.Duration // tests
}

// asking is one who has a transfer under way.
type asking struct {
	request []byte
	began   bool // it has heard our answer
	stop    context.CancelCauseFunc
	over    chan struct{}
}

type Server struct {
	o    Options
	conn *net.UDPConn
	root *os.Root
	ctx  context.Context
	stop context.CancelFunc
	wg   sync.WaitGroup

	mu   sync.Mutex
	next int64
	busy map[string]*asking // one transfer for each asking port
	used time.Time          // when something last happened
	mute time.Time          // refusals are not told of before this
	fuss time.Time          // the same for requests that fail at once, with some to spare
}

// Networks reads a list of networks and addresses, separated by commas or
// spaces.
func Networks(s string) ([]netip.Prefix, error) {
	var list []netip.Prefix
	for _, x := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == ';' || r == '\n' }) {
		if a, err := netip.ParseAddr(x); err == nil && a.Zone() == "" {
			list = append(list, netip.PrefixFrom(a.Unmap(), a.Unmap().BitLen()))
		} else if p, err := netip.ParsePrefix(x); err == nil {
			list = append(list, p.Masked())
		} else {
			return nil, fmt.Errorf("%q is not a network", x)
		}
	}
	if len(list) == 0 {
		return nil, errors.New("write which networks may use the server")
	}
	return list, nil
}

// Start opens the server.
func Start(o Options) (*Server, error) {
	if len(o.Allow) == 0 {
		return nil, errors.New("write which networks may use the server")
	}
	root, err := os.OpenRoot(o.Dir)
	if err != nil {
		return nil, err
	}
	var conn *net.UDPConn
	at, err := net.ResolveUDPAddr("udp", o.Addr)
	if err == nil {
		conn, err = net.ListenUDP("udp", at)
	}
	if err != nil {
		root.Close()
		if errors.Is(err, fs.ErrPermission) {
			return nil, errors.New("this computer does not let ordinary programs use the port")
		}
		if strings.Contains(err.Error(), "in use") || strings.Contains(err.Error(), "Only one usage") {
			return nil, errors.New("the port is used by another program")
		}
		return nil, err
	}
	if o.retry == 0 {
		o.retry = 2 * time.Second
	}
	ctx, stop := context.WithCancel(context.Background())
	s := &Server{o: o, conn: conn, root: root, ctx: ctx, stop: stop, busy: map[string]*asking{}, used: time.Now()}
	wantTarget(conn)
	s.wg.Go(s.serve)
	return s, nil
}

func (s *Server) Addr() net.Addr { return s.conn.LocalAddr() }

// Close ends the server and what is under way.
func (s *Server) Close() {
	s.stop()
	s.conn.Close()
	s.wg.Wait()
	s.root.Close()
}

// Idle is how long nothing has happened.
func (s *Server) Idle() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.busy) > 0 {
		return 0
	}
	return time.Since(s.used)
}

func (s *Server) serve() {
	b, more := make([]byte, 2048), make([]byte, 256)
	for {
		n, m, _, peer, err := s.conn.ReadMsgUDP(b, more)
		if err != nil {
			if s.ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return
			}
			// On Windows an answer nobody took comes back as an error here.
			time.Sleep(10 * time.Millisecond)
			continue
		}
		s.asked(bytes.Clone(b[:n]), peer, own(target(more[:m])))
	}
}

// own returns a when it is an address of this computer that answers can come
// from. A request may also be sent to everybody on the network.
func own(a netip.Addr) netip.Addr {
	a = a.Unmap()
	if !a.IsValid() || a.IsMulticast() || a.IsLinkLocalUnicast() && a.Is6() {
		return netip.Addr{}
	}
	list, _ := net.InterfaceAddrs()
	for _, x := range list {
		if n, ok := x.(*net.IPNet); ok {
			if b, ok := netip.AddrFromSlice(n.IP); ok && b.Unmap() == a {
				return a
			}
		}
	}
	return netip.Addr{}
}

func (s *Server) allowed(peer net.Addr) bool {
	u, ok := peer.(*net.UDPAddr)
	if !ok {
		return false
	}
	a := u.AddrPort().Addr().Unmap().WithZone("")
	for _, p := range s.o.Allow {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// asked handles a request. Nobody who may not ask gets an answer.
func (s *Server) asked(b []byte, peer net.Addr, at netip.Addr) {
	if len(b) < 4 {
		return
	}
	op := binary.BigEndian.Uint16(b)
	if op != opRead && op != opWrite {
		return
	}
	parts := strings.Split(string(b[2:]), "\x00")
	name := printable(parts[0])
	ev := Event{Peer: host(peer), Name: name, Up: op == opWrite, Size: -1}
	if !s.allowed(peer) {
		s.refuse(ev, "not in the allowed networks")
		return
	}
	if len(parts) < 3 {
		return
	}
	s.mu.Lock()
	key := peer.String()
	old := s.busy[key]
	if old != nil && !old.began && bytes.Equal(old.request, b) { // it asked again before it got the answer
		s.mu.Unlock()
		return
	}
	// Otherwise it has started over, as a boot loader does from the same port.
	same := 0
	for k := range s.busy {
		if h, _, _ := net.SplitHostPort(k); h == ev.Peer {
			same++
		}
	}
	full := old == nil && (len(s.busy) >= maxTransfers || same >= maxEach)
	ctx, stop := context.WithCancelCause(s.ctx)
	me := &asking{request: b, stop: stop, over: make(chan struct{})}
	if !full {
		if old != nil {
			old.stop(errAgain)
		}
		s.busy[key] = me
		s.next++
		ev.ID = s.next
	}
	s.mu.Unlock()
	if full {
		stop(nil)
		s.conn.WriteTo(failure(codeOther, "too many transfers"), peer)
		return
	}
	options := map[string]string{}
	for i := 2; i+1 < len(parts) && i < 20; i += 2 {
		options[strings.ToLower(parts[i])] = parts[i+1]
	}
	s.wg.Go(func() {
		defer func() {
			stop(nil)
			close(me.over)
			s.mu.Lock()
			if s.busy[key] == me {
				delete(s.busy, key)
			}
			if me.began { // who only asks does not keep the server on
				s.used = time.Now()
			}
			s.mu.Unlock()
		}()
		if old != nil {
			<-old.over // it may hold the same file
		}
		s.transfer(ctx, me, ev, parts[0], strings.ToLower(parts[1]), options, peer, at)
	})
}

// refuse tells the user of somebody who was turned away, but not of everyone
// when there are many.
func (s *Server) refuse(ev Event, why string) {
	s.mu.Lock()
	quiet := time.Now().Before(s.mute)
	if !quiet {
		s.mute = time.Now().Add(time.Second)
		s.next++
		ev.ID = s.next
	}
	s.mu.Unlock()
	if !quiet {
		ev.State, ev.Error = "refused", why
		s.o.Emit(ev)
	}
}

// spare tells whether a request that failed at once may be told of. The first
// ones always are, and then one each second.
func (s *Server) spare() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if s.fuss.Before(now) {
		s.fuss = now
	}
	if s.fuss.Sub(now) > 20*time.Second {
		return false
	}
	s.fuss = s.fuss.Add(time.Second)
	return true
}

type fail struct {
	code uint16
	text string
}

func (f fail) Error() string { return f.text }

func failure(code uint16, text string) []byte {
	b := binary.BigEndian.AppendUint16([]byte{0, opError}, code)
	return append(append(b, text...), 0)
}

var short = regexp.MustCompile(`~\d`)

// local is the name in the folder. Equipment often puts a slash first.
func local(name string) (string, error) {
	n := strings.TrimLeft(strings.ReplaceAll(name, `\`, "/"), "/")
	n = path.Clean(n)
	if n == "." || !fs.ValidPath(n) || strings.ContainsFunc(n, func(r rune) bool { return !unicode.IsPrint(r) || strings.ContainsRune(`:*?"<>|`, r) }) {
		return "", fail{codeDenied, "that name is not allowed"}
	}
	for _, p := range strings.Split(n, "/") {
		// Hidden files were not meant to be given out. The others are names that
		// look like something else, or that Windows reads as another.
		if strings.HasPrefix(p, ".") || strings.HasSuffix(p, ".") || strings.HasSuffix(p, " ") || runtime.GOOS == "windows" && short.MatchString(p) {
			return "", fail{codeDenied, "that name is not allowed"}
		}
	}
	return n, nil
}

// session is one transfer, on a port of its own.
type session struct {
	s     *Server
	ctx   context.Context
	me    *asking
	ev    Event
	conn  net.PacketConn
	peer  net.Addr
	block int
	retry time.Duration
	last  time.Time // when progress was told
	buf   []byte
	after func() // when the user has been told
	told  bool   // that it runs
}

func (s *Server) transfer(ctx context.Context, me *asking, ev Event, name, mode string, options map[string]string, peer net.Addr, at netip.Addr) {
	// From the address that was asked: equipment does not listen to others.
	var conn *net.UDPConn
	err := errAgain
	if at.IsValid() {
		conn, err = net.ListenUDP("udp", net.UDPAddrFromAddrPort(netip.AddrPortFrom(at, 0)))
	}
	if err != nil {
		conn, err = net.ListenUDP("udp", &net.UDPAddr{IP: s.conn.LocalAddr().(*net.UDPAddr).IP})
	}
	if err != nil {
		return
	}
	defer conn.Close()
	defer context.AfterFunc(ctx, func() { conn.SetReadDeadline(time.Unix(1, 0)) })()
	x := &session{s: s, ctx: ctx, me: me, ev: ev, conn: conn, peer: peer, block: 512, retry: s.o.retry}
	x.ev.State = "running"
	if mode != "octet" && mode != "netascii" {
		err = fail{codeIllegal, "that mode is not supported"}
	} else if ev.Up {
		err = x.receive(name, mode, options)
	} else {
		err = x.send(name, mode, options)
	}
	x.ev.State = "done"
	if errors.Is(err, errSize) {
		x.ev.Error = err.Error()
	} else if err != nil {
		x.ev.State, x.ev.Error = "failed", printable(err.Error())
		var f fail
		if !errors.As(err, &f) {
			f = fail{codeOther, "the transfer failed"} // no paths from this computer
			if errors.Is(err, fs.ErrNotExist) {
				f = fail{codeMissing, "file not found"}
			} else if errors.Is(err, fs.ErrPermission) {
				f = fail{codeDenied, "access denied"}
			}
			x.ev.Error = printable(plain(err))
		}
		if !errors.Is(err, errPeer) && !errors.Is(err, errAgain) {
			conn.WriteTo(failure(f.code, f.text), peer)
		}
	}
	if x.told || s.spare() {
		s.o.Emit(x.ev)
	}
	if x.after != nil {
		x.after()
	}
}

// plain leaves out what the path error repeats.
func plain(err error) string {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "file not found"
	case errors.Is(err, fs.ErrPermission):
		return "access denied"
	}
	var p *fs.PathError
	if errors.As(err, &p) {
		return p.Err.Error()
	}
	return err.Error()
}

var (
	errPeer    = errors.New("the equipment stopped")
	errSilent  = errors.New("the equipment does not answer")
	errStopped = errors.New("the server was stopped")
	errAgain   = errors.New("the equipment started over")
	errSize    = errors.New("it only asked for the size")
)

// agree takes the options that are known, and returns the answer to them.
func (x *session) agree(options map[string]string, size int64) []byte {
	b := []byte{0, opOptions}
	add := func(k, v string) { b = append(append(append(append(b, k...), 0), v...), 0) }
	if n, err := strconv.Atoi(options["blksize"]); err == nil && n >= 8 {
		x.block = min(n, maxBlock) // the server may choose a smaller one
		add("blksize", strconv.Itoa(x.block))
	}
	if n, err := strconv.Atoi(options["timeout"]); err == nil && n >= 1 && n <= 255 {
		x.retry = min(time.Duration(n)*time.Second, 10*time.Second)
		if n <= 10 {
			add("timeout", strconv.Itoa(n))
		}
	}
	if v, ok := options["tsize"]; ok {
		if !x.ev.Up && size < 0 {
			// Nobody knows, and 0 would mean that the file is empty.
		} else if size >= 0 {
			add("tsize", strconv.FormatInt(size, 10))
		} else if n, err := strconv.ParseInt(v, 10, 64); err == nil && n >= 0 {
			x.ev.Size = n
			add("tsize", v)
		}
	}
	if len(b) == 2 {
		return nil
	}
	return b
}

// starts tells that it runs. After that the end is always told too.
func (x *session) starts() {
	if x.told = x.s.spare(); x.told {
		x.s.o.Emit(x.ev)
	}
}

func (x *session) tell(done int64) {
	x.ev.Done = done
	if time.Since(x.last) > 200*time.Millisecond {
		x.told = true
		x.last = time.Now()
		x.s.o.Emit(x.ev)
	}
}

// ask sends b until want accepts an answer.
func (x *session) ask(b []byte, want func(op uint16, b []byte) bool) error {
	if x.buf == nil {
		x.buf = make([]byte, 65536)
	}
	var failed error
	life := patience * x.s.o.retry
	if x.s.mu.Lock(); !x.me.began && !x.ev.Up {
		// Until it answers, the address may be a false one.
		life = max(6*x.s.o.retry, 2*x.retry)
	}
	x.s.mu.Unlock()
	for end, wait := time.Now().Add(life), x.retry; time.Now().Before(end); wait = min(2*wait, max(x.retry, 4*x.s.o.retry)) {
		// A network that is away for a moment is like a packet that was lost.
		_, failed = x.conn.WriteTo(b, x.peer)
		// Set before the stop is looked for, or it could be missed.
		x.conn.SetReadDeadline(time.Now().Add(wait))
		for {
			if x.ctx.Err() != nil {
				if err := context.Cause(x.ctx); errors.Is(err, errAgain) {
					return err
				}
				return errStopped
			}
			n, from, err := x.conn.ReadFrom(x.buf)
			if errors.Is(err, os.ErrDeadlineExceeded) {
				break
			} else if errors.Is(err, net.ErrClosed) {
				return err
			} else if err != nil { // on Windows: nobody took the last packet
				time.Sleep(10 * time.Millisecond)
				continue
			}
			if n < 4 {
				continue
			}
			op, rest := binary.BigEndian.Uint16(x.buf), x.buf[2:n]
			if from.String() != x.peer.String() {
				if op != opError && x.s.allowed(from) {
					x.conn.WriteTo(failure(codeUnknown, "unknown transfer"), from)
				}
				continue
			}
			if op == opError {
				if !x.ev.Up && x.ev.Done == 0 && binary.BigEndian.Uint16(rest) == codeOption {
					return errSize // it does this before the real request
				}
				if text := printable(strings.TrimRight(string(rest[2:]), "\x00")); text != "" {
					return fmt.Errorf("%w: %s", errPeer, text)
				}
				return errPeer
			}
			// An answer to something older is ignored. Sending again for each
			// of them would double everything that follows.
			if want(op, rest) {
				x.s.mu.Lock()
				x.me.began = true
				x.s.mu.Unlock()
				return nil
			}
		}
	}
	return cmp.Or(failed, errSilent)
}

func (x *session) send(name, mode string, options map[string]string) error {
	n, err := local(name)
	if err != nil {
		return err
	}
	i, err := x.s.root.Stat(n) // before it is opened, as opening a pipe waits
	if err != nil {
		return err
	}
	if !i.Mode().IsRegular() {
		return fail{codeDenied, "access denied"}
	}
	f, err := x.s.root.Open(n)
	if err != nil {
		return err
	}
	defer f.Close()
	size := i.Size()
	var src io.Reader = f
	if mode == "netascii" {
		src, size = &toWire{r: f}, -1
	}
	x.ev.Size = size
	x.starts()
	acked := func(want uint16) func(uint16, []byte) bool {
		return func(op uint16, b []byte) bool { return op == opAck && binary.BigEndian.Uint16(b) == want }
	}
	if b := x.agree(options, size); b != nil {
		if err := x.ask(b, acked(0)); err != nil {
			return err
		}
	}
	b, done := make([]byte, 4+x.block), int64(0)
	for num := uint16(1); ; num++ { // starts again at 0 after 65535
		n, err := io.ReadFull(src, b[4:])
		if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
			return err
		}
		binary.BigEndian.PutUint16(b, opData)
		binary.BigEndian.PutUint16(b[2:], num)
		if err := x.ask(b[:4+n], acked(num)); err != nil {
			return err
		}
		done += int64(n)
		x.tell(done)
		if n < x.block {
			return nil
		}
	}
}

func (x *session) receive(name, mode string, options map[string]string) (err error) {
	if !x.s.o.Write {
		return fail{codeDenied, "the server only gives out files"}
	}
	n, err := local(name)
	if err != nil {
		return err
	}
	// Nothing is replaced. The name is held until the whole file is here.
	hold, err := x.s.root.OpenFile(n, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return fail{codeExists, "the file exists already"}
	} else if err != nil {
		return err
	}
	hold.Close()
	part := n + ".part"
	whole := false
	defer func() {
		if !whole {
			x.s.root.Remove(n)
		}
	}()
	f, err := x.s.root.OpenFile(part, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer func() {
		f.Close()
		if !whole {
			x.s.root.Remove(part)
		}
	}()
	x.starts()
	answer := x.agree(options, -1)
	if answer == nil {
		answer = []byte{0, opAck, 0, 0}
	}
	var dst io.Writer = f
	var text *fromWire
	if mode == "netascii" {
		text = &fromWire{w: f}
		dst = text
	}
	done := int64(0)
	for num := uint16(1); ; num++ {
		var data []byte
		err := x.ask(answer, func(op uint16, b []byte) bool {
			if op != opData || binary.BigEndian.Uint16(b) != num || len(b)-2 > x.block {
				return false
			}
			data = b[2:]
			return true
		})
		if err != nil {
			return err
		}
		if done += int64(len(data)); done > maxFile {
			return fail{codeFull, "the file is too large"}
		}
		if _, err := dst.Write(data); err != nil {
			return fail{codeFull, "the file could not be written"}
		}
		answer = binary.BigEndian.AppendUint16([]byte{0, opAck}, num)
		x.tell(done)
		if len(data) == x.block {
			continue
		}
		if text != nil {
			err = text.end()
		}
		if err = errors.Join(err, f.Close()); err == nil {
			err = x.s.root.Rename(part, n)
		}
		if err != nil {
			return fail{codeFull, "the file could not be written"}
		}
		whole = true
		x.conn.WriteTo(answer, x.peer)
		x.after = func() { x.linger(answer, num) }
		return nil
	}
}

// linger answers again when the last answer was lost.
func (x *session) linger(answer []byte, num uint16) {
	x.conn.SetReadDeadline(time.Now().Add(2 * x.retry))
	for x.ctx.Err() == nil {
		n, from, err := x.conn.ReadFrom(x.buf)
		if err != nil {
			return
		}
		if n >= 4 && from.String() == x.peer.String() && binary.BigEndian.Uint16(x.buf) == opData && binary.BigEndian.Uint16(x.buf[2:]) == num {
			x.conn.WriteTo(answer, x.peer)
		}
	}
}

// toWire makes the line ends of netascii.
type toWire struct {
	r    io.Reader
	left []byte
	err  error
}

func (t *toWire) Read(b []byte) (int, error) {
	for len(t.left) == 0 {
		if t.err != nil {
			return 0, t.err
		}
		raw := make([]byte, 4096)
		n, err := t.r.Read(raw)
		t.err = err
		for _, c := range raw[:n] {
			switch c {
			case '\n':
				t.left = append(t.left, '\r', '\n')
			case '\r':
				t.left = append(t.left, '\r', 0)
			default:
				t.left = append(t.left, c)
			}
		}
	}
	n := copy(b, t.left)
	t.left = t.left[n:]
	return n, nil
}

// fromWire is the other way.
type fromWire struct {
	w  io.Writer
	cr bool
}

func (t *fromWire) Write(b []byte) (int, error) {
	out := make([]byte, 0, len(b)+1)
	for _, c := range b {
		if t.cr {
			t.cr = false
			if c == '\n' {
				out = append(out, '\n')
				continue
			}
			out = append(out, '\r')
			if c == 0 {
				continue
			}
		}
		if c == '\r' {
			t.cr = true
		} else {
			out = append(out, c)
		}
	}
	if _, err := t.w.Write(out); err != nil {
		return 0, err
	}
	return len(b), nil
}

func (t *fromWire) end() error {
	if t.cr {
		_, err := t.w.Write([]byte{'\r'})
		return err
	}
	return nil
}

func host(a net.Addr) string {
	if u, ok := a.(*net.UDPAddr); ok {
		return u.AddrPort().Addr().Unmap().String()
	}
	return a.String()
}

// printable is text from the network that can be shown.
func printable(s string) string {
	s = strings.Map(func(r rune) rune {
		if !strconv.IsPrint(r) {
			return '?'
		}
		return r
	}, strings.ToValidUTF8(s, "?"))
	if r := []rune(s); len(r) > 200 {
		s = string(r[:200])
	}
	return s
}
