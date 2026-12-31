package nettools

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/netip"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestCalculate(t *testing.T) {
	for in, want := range map[string]Subnet{
		"10.1.2.3/24":             {Network: "10.1.2.0/24", Mask: "255.255.255.0", Wildcard: "0.0.0.255", Broadcast: "10.1.2.255", First: "10.1.2.1", Last: "10.1.2.254", Hosts: "254", Use: "private"},
		"10.1.2.3 255.255.255.0":  {Network: "10.1.2.0/24", Mask: "255.255.255.0", Wildcard: "0.0.0.255", Broadcast: "10.1.2.255", First: "10.1.2.1", Last: "10.1.2.254", Hosts: "254", Use: "private"},
		" 172.20.5.9  0.0.3.255 ": {Network: "172.20.4.0/22", Mask: "255.255.252.0", Wildcard: "0.0.3.255", Broadcast: "172.20.7.255", First: "172.20.4.1", Last: "172.20.7.254", Hosts: "1022", Use: "private"},
		"192.0.2.4/31":            {Network: "192.0.2.4/31", Mask: "255.255.255.254", Wildcard: "0.0.0.1", First: "192.0.2.4", Last: "192.0.2.5", Hosts: "2", Use: "special"},
		"100.64.1.1":              {Network: "100.64.1.1/32", Mask: "255.255.255.255", Wildcard: "0.0.0.0", First: "100.64.1.1", Last: "100.64.1.1", Hosts: "1", Use: "shared"},
		"0.0.0.0/0":               {Network: "0.0.0.0/0", Mask: "0.0.0.0", Wildcard: "255.255.255.255", Broadcast: "255.255.255.255", First: "0.0.0.1", Last: "255.255.255.254", Hosts: "4294967294", Use: "mixed"},
		"0.0.0.0 255.255.255.255": {Network: "0.0.0.0/0", Mask: "0.0.0.0", Wildcard: "255.255.255.255", Broadcast: "255.255.255.255", First: "0.0.0.1", Last: "255.255.255.254", Hosts: "4294967294", Use: "mixed"},
		"8.8.8.8 0.0.0.0":         {Network: "8.8.8.8/32", Mask: "255.255.255.255", Wildcard: "0.0.0.0", First: "8.8.8.8", Last: "8.8.8.8", Hosts: "1", Use: "public"},
		"2001:db8:1::5/64":        {Network: "2001:db8:1::/64", First: "2001:db8:1::", Last: "2001:db8:1:0:ffff:ffff:ffff:ffff", Hosts: "18446744073709551616", Use: "special"},
		"fe80::1/10":              {Network: "fe80::/10", First: "fe80::", Last: "febf:ffff:ffff:ffff:ffff:ffff:ffff:ffff", Hosts: "332306998946228968225951765070086144", Use: "link"},
	} {
		got, err := Calculate(in, 0)
		if err != nil {
			t.Error(in, err)
			continue
		}
		got.Address, got.Parts = "", nil
		if g := *got; g.Network != want.Network || g.Mask != want.Mask || g.Wildcard != want.Wildcard || g.Broadcast != want.Broadcast || g.First != want.First || g.Last != want.Last || g.Hosts != want.Hosts || g.Use != want.Use {
			t.Errorf("%s: %+v", in, g)
		}
	}
	for _, in := range []string{"", "x", "10.0.0.0/33", "10.0.0.0/-1", "10.0.0.0 255.0.255.0", "10.0.0.0 0.255.0.255", "2001:db8:: 255.0.0.0", "fe80::1%en0/64", "10.0.0/8", "::ffff:10.0.0.1/24"} {
		if s, err := Calculate(in, 0); err == nil {
			t.Errorf("%q: %+v", in, s)
		}
	}
}

func TestSplit(t *testing.T) {
	s, err := Calculate("10.0.0.0/22", 24)
	if err != nil || s.Total != "4" || strings.Join(s.Parts, " ") != "10.0.0.0/24 10.0.1.0/24 10.0.2.0/24 10.0.3.0/24" {
		t.Errorf("%+v %v", s, err)
	}
	s, err = Calculate("2001:db8::/32", 128)
	if err != nil || len(s.Parts) != maxParts || s.Total != "79228162514264337593543950336" || s.Parts[255] != "2001:db8::ff/128" {
		t.Errorf("%+v %v", s, err)
	}
	for _, n := range []int{21, 33, -1} {
		if _, err := Calculate("10.0.0.0/22", n); err == nil {
			t.Error(n)
		}
	}
}

func TestPlan(t *testing.T) {
	for _, c := range []struct{ pool, counts, want string }{
		{"192.0.2.7/24", "100, 50, 2, 1", "192.0.2.0/25 192.0.2.128/26 192.0.2.192/31 192.0.2.194/31"},
		{"192.0.2.0/28", "6,2,1", "192.0.2.0/29 192.0.2.8/31 192.0.2.10/31"},
		{"192.0.2.0/24", " 100 50; 2,,", "192.0.2.0/25 192.0.2.128/26 192.0.2.192/31"},
		{"192.0.2.4/30", "2", "192.0.2.4/31"},
		{"255.255.255.255/32", "1", "255.255.255.255/32"},
		{"2001:db8::/63", "18446744073709551616,2", "2001:db8::/64 2001:db8:0:1::/127"},
		{"::/0", "340282366920938463463374607431768211456", "::/0"},
	} {
		rows, err := Plan(c.pool, c.counts)
		if err != nil {
			t.Fatal(c, err)
		}
		var prefixes []string
		for _, row := range rows {
			prefixes = append(prefixes, row.Prefix)
		}
		if got := strings.Join(prefixes, " "); got != c.want {
			t.Errorf("Plan(%q, %q) = %q", c.pool, c.counts, got)
		}
		if c.counts == "6,2,1" && (rows[0].Request != 1 || rows[1].Request != 2 || rows[2].Request != 3) {
			t.Errorf("request order lost: %+v", rows)
		}
	}
	for _, bad := range []string{"", "0", "-1", "+1", "1.5", ",", strings.Repeat("1,", 256) + "1", strings.Repeat("9", 100)} {
		if rows, err := Plan("192.0.2.0/24", bad); err == nil || rows != nil {
			t.Errorf("Plan accepted %q: %+v", bad, rows)
		}
	}
	if rows, err := Plan("192.0.2.0/29", "6,2"); err == nil || rows != nil {
		t.Errorf("Plan allocated more hosts than fit: %+v", rows)
	}
}

func TestParsePorts(t *testing.T) {
	if p, err := ParsePorts("443, 22;8000-8002 22"); err != nil || !slices.Equal(p, []int{22, 443, 8000, 8001, 8002}) {
		t.Error(p, err)
	}
	if p, err := ParsePorts("8000 - 8002 https, SSH\t23"); err != nil || !slices.Equal(p, []int{22, 23, 443, 8000, 8001, 8002}) {
		t.Error(p, err)
	}
	if p, err := ParsePorts("1-1024"); err != nil || len(p) != 1024 {
		t.Error(len(p), err)
	}
	for _, s := range []string{"", "0", "65536", "9-1", "nothing", "ssh-23", "1-", "22 -", "1 2-", "-5", "1-1025", "1-1000,2000-2100", "1-99999999999999999999"} {
		if _, err := ParsePorts(s); err == nil {
			t.Error(s)
		}
	}
}

func TestCheckPorts(t *testing.T) {
	for _, port := range []int{0, -1, 65536} {
		if err := CheckPorts(t.Context(), netip.MustParseAddr("127.0.0.1"), []int{port}, func(Port) { t.Error("dialed an invalid port") }); err == nil {
			t.Errorf("accepted port %d", port)
		}
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	gone, _ := net.Listen("tcp", "127.0.0.1:0")
	gone.Close()
	open, shut := l.Addr().(*net.TCPAddr).Port, gone.Addr().(*net.TCPAddr).Port
	got := map[int]string{}
	if err := CheckPorts(t.Context(), netip.MustParseAddr("127.0.0.1"), []int{open, shut}, func(p Port) { got[p.Port] = p.State }); err != nil {
		t.Fatal(err)
	}
	// Windows tries again for a while before it says that a port is closed.
	if got[open] != "open" || (got[shut] != "closed" && !(runtime.GOOS == "windows" && got[shut] == "silent")) {
		t.Error(got)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := CheckPorts(ctx, netip.MustParseAddr("127.0.0.1"), []int{open}, func(p Port) { t.Error(p) }); err != nil {
		t.Error(err)
	}
}

// The real program of the system is used.
func TestPing(t *testing.T) {
	a := netip.MustParseAddr("127.0.0.1")
	if _, _, err := pingArgs(a, Probe{}); err != nil {
		t.Skip(err)
	}
	var all []string
	if err := Ping(t.Context(), a, Probe{Count: 2, Size: 100}, func(s string) { all = append(all, s) }); err != nil {
		t.Fatal(err)
	}
	if s := strings.Join(all, "\n"); strings.Count(s, "127.0.0.1") < 3 || strings.ContainsAny(s, "\r\x00") {
		t.Errorf("%q", all)
	}

	// Without a number it goes on until it is stopped, and each line comes at once.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	end, seen := make(chan error, 1), make(chan string, 100)
	go func() { end <- Ping(ctx, a, Probe{}, func(s string) { seen <- s }) }()
	for range 3 {
		select {
		case <-seen:
		case <-time.After(8 * time.Second):
			t.Fatal("no lines")
		}
	}
	cancel()
	select {
	case err := <-end:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(5 * time.Second):
		t.Error("it did not stop")
	}
	if Ping(t.Context(), a, Probe{Size: 70000}, nil) == nil || Ping(t.Context(), netip.MustParseAddr("::1"), Probe{Whole: true}, nil) == nil {
		t.Error("accepted")
	}
}

func TestTrace(t *testing.T) {
	a := netip.MustParseAddr("127.0.0.1")
	if _, _, err := traceArgs(a); err != nil {
		t.Skip(err)
	}
	var all []string
	if err := Trace(t.Context(), a, func(s string) { all = append(all, s) }); err != nil || !strings.Contains(strings.Join(all, "\n"), "127.0.0.1") {
		t.Errorf("%v %q", err, all)
	}
}

func TestLines(t *testing.T) {
	var got []string
	w := &lines{line: func(s string) { got = append(got, s) }}
	w.Write([]byte("one\r\ntw"))
	w.Write([]byte("o\x1b[31m\u202e\t3\n\n"))
	w.Write([]byte(strings.Repeat("x", 3*maxLine)))
	w.end()
	if len(got) < 4 || got[0] != "one" || got[1] != "two[31m 3" || len(got[2]) > maxLine || strings.Count(strings.Join(got[2:], ""), "x") != 3*maxLine {
		t.Errorf("%q", got)
	}
}

func TestResolve(t *testing.T) {
	if a, err := Resolve(t.Context(), " [::1] ", ""); err != nil || a.String() != "::1" {
		t.Error(a, err)
	}
	for _, h := range []string{"", "-c", "no-such-name.invalid", "a b"} {
		if a, err := Resolve(t.Context(), h, ""); err == nil {
			t.Error(h, a)
		}
	}
	if a, err := Resolve(t.Context(), "127.0.0.1", "6"); err == nil {
		t.Error(a)
	}
}

// DNS fallback needs the same port on both transports. Windows reserves whole
// blocks of ports for one of them, and hands out free ports in order, so the
// next ones can all be in such a block. Ports at random are not.
func dnsListeners(t *testing.T) (net.PacketConn, net.Listener) {
	t.Helper()
	var lastErr error
	for range 64 {
		var b [2]byte
		rand.Read(b[:])
		stream, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", 20000+int(binary.BigEndian.Uint16(b[:]))%29000))
		if err != nil {
			lastErr = err
			continue
		}
		packet, err := net.ListenPacket("udp4", stream.Addr().String())
		if err == nil {
			t.Cleanup(func() { packet.Close() })
			t.Cleanup(func() { stream.Close() })
			return packet, stream
		}
		stream.Close()
		lastErr = err
	}
	t.Fatalf("listen on a shared TCP and UDP port: %v", lastErr)
	return nil, nil
}

// answers is a DNS server that knows a few names.
func answers(t *testing.T) string {
	t.Helper()
	c, l := dnsListeners(t)
	name := func(s string) (b []byte) {
		for _, l := range strings.Split(s, ".") {
			b = append(append(b, byte(len(l))), l...)
		}
		return append(b, 0)
	}
	data := map[uint16][]byte{1: {192, 0, 2, 7}, 28: netip.MustParseAddr("2001:db8::7").AsSlice(), 15: append([]byte{0, 10}, name("mail.example")...), 16: append([]byte{5}, "v=one"...), 2: name("ns1.example"), 12: name("sw1.example"), 33: append([]byte{0, 1, 0, 2, 0x13, 0xc4}, name("sip.example")...)}
	answer := func(b []byte, udp bool) []byte {
		q := b[12:]
		end := slices.Index(q, 0) + 5
		kind := binary.BigEndian.Uint16(q[end-4:])
		r := append([]byte{b[0], b[1], 0x81, 0x80, 0, 1, 0, 0, 0, 0, 0, 0}, q[:end]...)
		if d := data[kind]; strings.Contains(string(q), "partly") && kind != 2 {
			r[3] = 0x82 // SERVFAIL
		} else if d == nil || strings.Contains(string(q), "missing") {
			r[3] = 0x83
		} else if udp && strings.Contains(string(q), "long") {
			r[2] |= 2 // truncated
		} else {
			r[7] = 1
			r = append(r, 0xc0, 12, 0, byte(kind), 0, 1, 0, 0, 0, 60, 0, byte(len(d)))
			r = append(r, d...)
		}
		return r
	}
	go func() {
		b := make([]byte, 1500)
		for {
			n, from, err := c.ReadFrom(b)
			if err != nil {
				return
			}
			c.WriteTo(answer(b[:n], true), from)
		}
	}()
	go func() {
		for {
			n, err := l.Accept()
			if err != nil {
				return
			}
			b := make([]byte, 1500)
			if k, err := io.ReadAtLeast(n, b, 2+int(1)); err == nil {
				r := answer(b[2:k], false)
				n.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(r))), r...))
			}
			n.Close()
		}
	}()
	return c.LocalAddr().String()
}

func TestUse(t *testing.T) {
	for in, want := range map[string]string{"10.0.0.0/7": "mixed", "240.0.0.1/24": "special", "198.18.0.1/15": "special", "172.32.0.0/16": "public", "9.9.9.0/24": "public", "2606:4700::/32": "public", "::/0": "mixed", "4000::/8": "special", "fd00::/8": "private", "::1": "loopback", "224.0.0.5": "multicast", "169.254.0.0/16": "link"} {
		if s, err := Calculate(in, 0); err != nil || s.Use != want {
			t.Error(in, s, err)
		}
	}
}

// The answer is that of the server, and not of the hosts file.
func TestLookupIsDirect(t *testing.T) {
	s := answers(t)
	if r, err := Lookup(t.Context(), nil, "localhost", "A", s); err != nil || len(r) != 1 || r[0].Value != "192.0.2.7" {
		t.Error(r, err)
	}
	if r, err := Lookup(t.Context(), nil, "127.0.0.1", "", s); err != nil || len(r) != 1 || r[0].Value != "sw1.example." {
		t.Error(r, err)
	}
	// Some types fail; what was found is shown, and also what was not.
	r, err := Lookup(t.Context(), nil, "partly.example", "", s)
	failed := 0
	for _, x := range r {
		if x.Error != "" {
			failed++
		}
	}
	if err != nil || len(r) != 6 || failed != 5 || r[0] != (Record{Type: "NS", Value: "ns1.example."}) {
		t.Error(r, err)
	}
	if r, err := Lookup(t.Context(), nil, "long.example", "A", s); err != nil || len(r) != 1 { // over TCP
		t.Error(r, err)
	}
	if n := backwards(netip.MustParseAddr("2001:db8::7")); n != "7.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.8.b.d.0.1.0.0.2.ip6.arpa." {
		t.Error(n)
	}
	if _, err := Lookup(t.Context(), nil, strings.Repeat("x", 64)+".example", "A", s); err == nil {
		t.Error("too long a label")
	}
}

func TestLookup(t *testing.T) {
	s := answers(t)
	for kind, want := range map[string]string{"A": "192.0.2.7", "AAAA": "2001:db8::7", "MX": "10 mail.example.", "TXT": "v=one", "NS": "ns1.example.", "SRV": "1 2 5060 sip.example."} {
		if r, err := Lookup(t.Context(), nil, "sw1.example.", kind, s); err != nil || len(r) != 1 || r[0] != (Record{Type: kind, Value: want}) {
			t.Error(kind, r, err)
		}
	}
	if r, err := Lookup(t.Context(), nil, "192.0.2.7", "A", s); err != nil || len(r) != 1 || r[0] != (Record{Type: "PTR", Value: "sw1.example."}) {
		t.Error(r, err)
	}
	if r, err := Lookup(t.Context(), nil, "sw1.example.", "", s); err != nil || len(r) != 5 {
		t.Error(r, err)
	}
	if _, err := Lookup(t.Context(), nil, "missing.example.", "", s); err == nil || err.Error() != "nothing was found for missing.example." {
		t.Error(err)
	}
	for _, x := range [][2]string{{"", ""}, {"sw1", "PTR"}, {"sw1", "AXFR"}} {
		if _, err := Lookup(t.Context(), nil, x[0], x[1], s); err == nil {
			t.Error(x)
		}
	}
}
