package nettools

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Port is what was found on one TCP port.
type Port struct {
	Port  int    `json:"port"`
	Name  string `json:"name"`
	State string `json:"state"` // open, closed, silent, blocked or unreachable
	Ms    int64  `json:"ms"`
}

const (
	maxPorts  = 1024 // of one host
	atOnce    = 32
	portWait  = 3 * time.Second
	errPorts  = "write ports such as 22, 443 or 8000-8010"
	errPlenty = "at most 1024 ports at a time"
)

// What may be the answer for one port only. The numbers are those of Windows.
var (
	blocked     = []syscall.Errno{syscall.EACCES, syscall.EPERM, 10013}
	unreachable = []syscall.Errno{syscall.EHOSTUNREACH, syscall.ENETUNREACH, syscall.EHOSTDOWN, 10065, 10051, 10064}
)

var names = map[int]string{20: "FTP data", 21: "FTP", 22: "SSH", 23: "Telnet", 25: "SMTP", 49: "TACACS+", 53: "DNS", 80: "HTTP", 88: "Kerberos", 110: "POP3", 111: "RPC", 135: "MS RPC", 139: "NetBIOS", 143: "IMAP", 179: "BGP", 389: "LDAP", 443: "HTTPS", 445: "SMB", 465: "SMTPS", 514: "Syslog", 587: "SMTP", 636: "LDAPS", 646: "LDP", 830: "NETCONF", 853: "DNS over TLS", 989: "FTPS data", 990: "FTPS", 993: "IMAPS", 995: "POP3S", 1433: "SQL Server", 1521: "Oracle", 1723: "PPTP", 2000: "SCCP", 2049: "NFS", 3306: "MySQL", 3389: "RDP", 5060: "SIP", 5061: "SIPS", 5432: "PostgreSQL", 5900: "VNC", 5985: "WinRM", 5986: "WinRM TLS", 6379: "Redis", 6514: "Syslog TLS", 8080: "HTTP", 8291: "WinBox", 8443: "HTTPS", 8728: "RouterOS API", 9100: "Printer", 9339: "gNMI", 57400: "gNMI"}

// ParsePorts reads a list with ranges.
func ParsePorts(text string) ([]int, error) {
	var out []int
	for _, f := range strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == ' ' || r == ';' }) {
		a, b, span := strings.Cut(f, "-")
		from, err := strconv.Atoi(a)
		to := from
		if span && err == nil {
			to, err = strconv.Atoi(b)
		}
		if err != nil || from < 1 || to > 65535 || to < from {
			return nil, errors.New(errPorts)
		}
		if to-from >= maxPorts || len(out)+to-from >= maxPorts {
			return nil, errors.New(errPlenty)
		}
		for ; from <= to; from++ {
			out = append(out, from)
		}
	}
	if len(out) == 0 {
		return nil, errors.New(errPorts)
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// CheckPorts connects to each port and hangs up at once. each is called from
// one goroutine at a time.
func CheckPorts(ctx context.Context, a netip.Addr, ports []int, each func(Port)) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var wg sync.WaitGroup
	var mu sync.Mutex
	slots := make(chan struct{}, atOnce)
	for _, p := range ports {
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
		}
		if ctx.Err() != nil {
			break
		}
		wg.Go(func() {
			defer func() { <-slots }()
			from := time.Now()
			n, err := (&net.Dialer{Timeout: portWait}).DialContext(ctx, "tcp", netip.AddrPortFrom(a, uint16(p)).String())
			x := Port{Port: p, Name: names[p], State: "open", Ms: time.Since(from).Milliseconds()}
			var late net.Error
			switch {
			case err == nil:
				n.Close()
			case ctx.Err() != nil:
				return
			case errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.Errno(10061)):
				x.State = "closed"
			case errors.As(err, &late) && late.Timeout():
				x.State = "silent"
			case is(err, blocked):
				x.State = "blocked"
			case is(err, unreachable):
				x.State = "unreachable"
			default: // a fault here, which is the same for all
				cancel(err)
				return
			}
			mu.Lock()
			defer mu.Unlock()
			each(x)
		})
	}
	wg.Wait()
	if err := context.Cause(ctx); err != nil && !errors.Is(err, context.Canceled) {
		return err
	}
	return nil
}

func is(err error, any []syscall.Errno) bool {
	return slices.ContainsFunc(any, func(e syscall.Errno) bool { return errors.Is(err, e) })
}
