package connection

import (
	"context"
	"errors"
	"net"
	"os"
	"syscall"
)

// reason says in plain words why a host could not be reached, and what to
// look at. The original stays inside, for those that act on it.
type reason struct {
	text string
	err  error
}

func (r reason) Error() string { return r.text }
func (r reason) Unwrap() error { return r.err }

// The numbers are those of Windows, where the names stand for something else.
var (
	refusedErrs = []syscall.Errno{syscall.ECONNREFUSED, 10061}
	noRouteErrs = []syscall.Errno{syscall.EHOSTUNREACH, syscall.ENETUNREACH, syscall.ENETDOWN, 10065, 10051, 10050}
)

func is(err error, list []syscall.Errno) bool {
	for _, e := range list {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}

func explain(addr string, err error) error {
	var dns *net.DNSError
	switch {
	case err == nil || errors.Is(err, context.Canceled):
		return err
	case errors.As(err, &dns) && dns.IsNotFound:
		return reason{"the name " + dns.Name + " was not found; check the spelling, the DNS server or the VPN", err}
	case is(err, refusedErrs):
		return reason{addr + " refused the connection; check the port, and that the service is turned on", err}
	case is(err, noRouteErrs):
		return reason{"there is no way to " + addr + "; check the network or the VPN", err}
	case errors.Is(err, errTimeout) || errors.Is(err, os.ErrDeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, syscall.ETIMEDOUT) || errors.Is(err, syscall.Errno(10060)):
		return reason{addr + " does not answer; check the address, the network or the VPN", err}
	}
	return err
}
