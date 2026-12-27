package nettools

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/netip"
	"strings"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

var types = map[string]dnsmessage.Type{"A": dnsmessage.TypeA, "AAAA": dnsmessage.TypeAAAA, "CNAME": dnsmessage.TypeCNAME, "MX": dnsmessage.TypeMX, "NS": dnsmessage.TypeNS, "TXT": dnsmessage.TypeTXT, "SRV": dnsmessage.TypeSRV, "PTR": dnsmessage.TypePTR}

// direct asks one server. The resolver of Go would look in the hosts file
// first, and give that as the answer of the server.
func direct(ctx context.Context, server, name, kind string) ([]string, error) {
	if a, err := netip.ParseAddr(name); err == nil {
		name = backwards(a.Unmap())
	}
	n, err := dnsmessage.NewName(strings.TrimSuffix(name, ".") + ".")
	if err != nil {
		return nil, errors.New("the name is not valid")
	}
	q := dnsmessage.Question{Name: n, Type: types[kind], Class: dnsmessage.ClassINET}
	id := uint16(rand.Uint32())
	msg, err := (&dnsmessage.Message{Header: dnsmessage.Header{ID: id, RecursionDesired: true}, Questions: []dnsmessage.Question{q}}).Pack()
	if err != nil {
		return nil, errors.New("the name is not valid")
	}
	var m *dnsmessage.Message
	for range 3 { // a packet may be lost
		if m, err = exchange(ctx, "udp", server, msg, id, q); err == nil || ctx.Err() != nil {
			break
		}
	}
	if err == nil && m.Truncated {
		m, err = exchange(ctx, "tcp", server, msg, id, q)
	}
	if err != nil {
		if late := net.Error(nil); errors.As(err, &late) && late.Timeout() {
			return nil, context.DeadlineExceeded
		}
		return nil, err
	}
	var out []string
	for _, r := range m.Answers {
		switch b := r.Body.(type) {
		case *dnsmessage.AResource:
			out = add(out, kind, "A", netip.AddrFrom4(b.A).String())
		case *dnsmessage.AAAAResource:
			out = add(out, kind, "AAAA", netip.AddrFrom16(b.AAAA).String())
		case *dnsmessage.CNAMEResource:
			out = add(out, kind, "CNAME", b.CNAME.String())
		case *dnsmessage.MXResource:
			out = add(out, kind, "MX", fmt.Sprint(b.Pref, " ", b.MX))
		case *dnsmessage.NSResource:
			out = add(out, kind, "NS", b.NS.String())
		case *dnsmessage.TXTResource:
			out = add(out, kind, "TXT", strings.Join(b.TXT, ""))
		case *dnsmessage.SRVResource:
			out = add(out, kind, "SRV", fmt.Sprint(b.Priority, " ", b.Weight, " ", b.Port, " ", b.Target))
		case *dnsmessage.PTRResource:
			out = add(out, kind, "PTR", b.PTR.String())
		}
	}
	switch m.RCode {
	case dnsmessage.RCodeSuccess, dnsmessage.RCodeNameError:
		return out, nil
	}
	return nil, &net.DNSError{Err: strings.TrimPrefix(m.RCode.String(), "RCode"), Name: name}
}

func add(out []string, asked, is, value string) []string {
	if asked == is {
		out = append(out, value)
	}
	return out
}

func exchange(ctx context.Context, network, server string, msg []byte, id uint16, q dnsmessage.Question) (*dnsmessage.Message, error) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	c, err := new(net.Dialer).DialContext(ctx, network, server)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	end, _ := ctx.Deadline()
	_ = c.SetDeadline(end)
	defer context.AfterFunc(ctx, func() { _ = c.SetDeadline(time.Unix(1, 0)) })()
	if network == "tcp" {
		msg = append(binary.BigEndian.AppendUint16(nil, uint16(len(msg))), msg...)
	}
	if _, err := c.Write(msg); err != nil {
		return nil, err
	}
	b := make([]byte, 65535)
	for {
		n := 0
		if network == "tcp" {
			if _, err = io.ReadFull(c, b[:2]); err == nil {
				n, err = io.ReadFull(c, b[:binary.BigEndian.Uint16(b)])
			}
		} else {
			n, err = c.Read(b)
		}
		if err != nil {
			return nil, err
		}
		var m dnsmessage.Message
		err := m.Unpack(b[:n])
		// Only the answer to this question counts.
		if err == nil && m.Response && m.ID == id && len(m.Questions) == 1 && m.Questions[0].Type == q.Type && strings.EqualFold(m.Questions[0].Name.String(), q.Name.String()) {
			return &m, nil
		}
		if network == "tcp" {
			return nil, errors.New("the DNS server gave an answer that cannot be read")
		}
	}
}

// backwards is the name under which an address is looked up.
func backwards(a netip.Addr) string {
	b, s := a.AsSlice(), ""
	for i := len(b) - 1; i >= 0; i-- {
		if a.Is4() {
			s += fmt.Sprintf("%d.", b[i])
		} else {
			s += fmt.Sprintf("%x.%x.", b[i]&15, b[i]>>4)
		}
	}
	if a.Is4() {
		return s + "in-addr.arpa."
	}
	return s + "ip6.arpa."
}
