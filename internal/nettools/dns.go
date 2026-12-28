package nettools

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"
)

// Record is one answer from DNS.
type Record struct {
	Type  string `json:"type"`
	Value string `json:"value"`
	Error string `json:"error"` // instead of a value: this type could not be asked for
}

// Types are those that can be asked for.
var Types = []string{"A", "AAAA", "CNAME", "MX", "NS", "TXT", "SRV", "PTR"}

const maxRecords = 500

// Lookup asks as the programs of this computer do, with its hosts file, search
// domains and servers. When a server is given, that one alone is asked, and for
// the name exactly as it is. An address is looked up backwards. "" asks for the
// usual types. With dial, the server is asked over TCP from the far end of an
// SSH connection.
func Lookup(ctx context.Context, dial Dial, name, kind, server string) ([]Record, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, errors.New("write a host name or an address")
	}
	kinds := []string{kind}
	if _, err := netip.ParseAddr(name); err == nil {
		kinds = []string{"PTR"}
	} else if kind == "PTR" {
		return nil, errors.New("PTR is for an address, such as 10.1.2.3")
	} else if kind == "" {
		kinds = []string{"A", "AAAA", "CNAME", "MX", "NS", "TXT"}
	} else if !slices.Contains(Types, kind) {
		return nil, errors.New("unknown type")
	}
	if server = strings.TrimSpace(server); server != "" {
		if _, _, err := net.SplitHostPort(server); err != nil {
			server = net.JoinHostPort(strings.Trim(server, "[]"), "53")
		}
	}
	if server == "" && dial != nil {
		return nil, errors.New("write the DNS server to ask, as the SSH connection cannot use that of the server")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	found, errs := make([][]string, len(kinds)), make([]error, len(kinds))
	var wg sync.WaitGroup
	for i, k := range kinds {
		wg.Go(func() {
			if server != "" {
				found[i], errs[i] = direct(ctx, dial, server, name, k)
			} else {
				found[i], errs[i] = ask(ctx, net.DefaultResolver, name, k)
			}
		})
	}
	wg.Wait()
	out := []Record{}
	for i, l := range found {
		for _, v := range l {
			if len(out) < maxRecords {
				out = append(out, Record{Type: kinds[i], Value: clean(v)})
			}
		}
	}
	some := len(out) > 0
	for i, err := range errs { // those that say more than that there is nothing
		var dns *net.DNSError
		if err == nil || errors.As(err, &dns) && dns.IsNotFound {
			continue
		}
		if !some {
			return nil, plain(name, err)
		}
		out = append(out, Record{Type: kinds[i], Error: plain(name, err).Error()})
	}
	if some {
		return out, nil
	}
	return nil, errors.New("nothing was found for " + name)
}

func ask(ctx context.Context, r *net.Resolver, name, kind string) (out []string, err error) {
	switch kind {
	case "A", "AAAA":
		network := map[string]string{"A": "ip4", "AAAA": "ip6"}[kind]
		var l []netip.Addr
		l, err = r.LookupNetIP(ctx, network, name)
		for _, a := range l {
			out = append(out, a.Unmap().String())
		}
	case "CNAME":
		var c string
		if c, err = r.LookupCNAME(ctx, name); err == nil && !strings.EqualFold(strings.TrimSuffix(c, "."), strings.TrimSuffix(name, ".")) {
			out = []string{c}
		}
	case "MX":
		var l []*net.MX
		l, err = r.LookupMX(ctx, name)
		for _, m := range l {
			out = append(out, fmt.Sprint(m.Pref, " ", m.Host))
		}
	case "NS":
		var l []*net.NS
		l, err = r.LookupNS(ctx, name)
		for _, n := range l {
			out = append(out, n.Host)
		}
	case "TXT":
		out, err = r.LookupTXT(ctx, name)
	case "SRV":
		var l []*net.SRV
		_, l, err = r.LookupSRV(ctx, "", "", name)
		for _, s := range l {
			out = append(out, fmt.Sprint(s.Priority, " ", s.Weight, " ", s.Port, " ", s.Target))
		}
	case "PTR":
		out, err = r.LookupAddr(ctx, name)
	}
	return out, err
}
