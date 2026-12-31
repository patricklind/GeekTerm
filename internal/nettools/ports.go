package nettools

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"

	"golang.org/x/crypto/ssh"
)

// Port is what was found on one TCP port.
type Port struct {
	Port  int    `json:"port"`
	Name  string `json:"name"`
	State string `json:"state"` // open, closed, silent, blocked, unreachable or failed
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

// byName finds the usual port of a service, so that "https" can be written too.
var byName = func() map[string]int {
	out := map[string]int{}
	for p, n := range names {
		n = strings.ToLower(n)
		if old := out[n]; old == 0 || p < old {
			out[n] = p
		}
	}
	return out
}()

var dash = regexp.MustCompile(`\s*-\s*`)

// ParsePorts reads a list with ranges and names of services.
func ParsePorts(text string) ([]int, error) {
	var out []int
	for _, f := range strings.FieldsFunc(dash.ReplaceAllString(text, "-"), func(r rune) bool { return r == ',' || r == ';' || unicode.IsSpace(r) }) {
		if p := byName[strings.ToLower(f)]; p != 0 {
			f = strconv.Itoa(p)
		}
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
	all := make([]netip.AddrPort, len(ports))
	for i, p := range ports {
		if p < 1 || p > 65535 {
			return errors.New(errPorts)
		}
		all[i] = netip.AddrPortFrom(a, uint16(p))
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var wg sync.WaitGroup
	var mu sync.Mutex
	slots := make(chan struct{}, atOnce)
	for i, p := range ports {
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
			n, err := (&net.Dialer{Timeout: portWait}).DialContext(ctx, "tcp", all[i].String())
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

const (
	throughPorts  = 100 // the server may go on trying long after GeekTerm has given up
	throughAtOnce = 8
	throughWait   = 5 * time.Second
	errThrough    = "at most 100 ports at a time through an SSH connection"
)

// Dial reaches an address from the far end of a connection. The name is looked
// up there.
type Dial func(ctx context.Context, network, address string) (net.Conn, error)

// CheckPortsThrough does the same as CheckPorts from an SSH server. alive tells
// whether that server still answers.
func CheckPortsThrough(ctx context.Context, dial Dial, alive func(context.Context) bool, host string, ports []int, each func(Port)) error {
	if len(ports) > throughPorts {
		return errors.New(errThrough)
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var wg sync.WaitGroup
	var mu sync.Mutex
	denied, silent := 0, 0
	slots := make(chan struct{}, throughAtOnce)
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
			one, stop := context.WithTimeout(ctx, throughWait)
			defer stop()
			from := time.Now()
			n, err := dial(one, "tcp", net.JoinHostPort(host, strconv.Itoa(p)))
			x := Port{Port: p, Name: names[p], State: "open", Ms: time.Since(from).Milliseconds()}
			var no *ssh.OpenChannelError
			switch {
			case err == nil:
				n.Close()
			case ctx.Err() != nil:
				return
			case one.Err() != nil:
				x.State = "silent"
			case errors.As(err, &no):
				if x.State = refusal(no); x.State == "" {
					cancel(errors.New("the server cannot find the name " + host))
					return
				}
			default:
				cancel(errors.New("the SSH connection was lost"))
				return
			}
			mu.Lock()
			defer mu.Unlock()
			if x.State == "blocked" {
				denied++
			}
			if one.Err() != nil { // not even the SSH server has said anything
				silent++
			}
			each(x)
		})
	}
	wg.Wait()
	if err := context.Cause(ctx); err != nil {
		if errors.Is(err, context.Canceled) {
			return nil
		}
		return err
	}
	if silent == len(ports) && !alive(ctx) && ctx.Err() == nil {
		return errors.New("the SSH connection does not answer")
	}
	if denied == len(ports) {
		return errors.New("the SSH server does not allow connections through it")
	}
	return nil
}

// refusal reads why a server did not connect. Only the text tells more than
// that it failed, and it is that of the server. "" is a name it cannot find.
func refusal(e *ssh.OpenChannelError) string {
	if e.Reason == ssh.Prohibited {
		return "blocked"
	}
	s := strings.ToLower(e.Message)
	for _, x := range [][2]string{{"refused", "closed"}, {"timed out", "silent"}, {"timeout", "silent"}, {"no route", "unreachable"}, {"unreachable", "unreachable"},
		{"not known", ""}, {"no such host", ""}, {"name resolution", ""}, {"no address associated", ""}} {
		if strings.Contains(s, x[0]) {
			return x[1]
		}
	}
	return "failed"
}

func is(err error, any []syscall.Errno) bool {
	return slices.ContainsFunc(any, func(e syscall.Errno) bool { return errors.Is(err, e) })
}
