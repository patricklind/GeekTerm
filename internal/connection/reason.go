package connection

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"runtime"
	"slices"
	"strings"
	"syscall"

	"golang.org/x/crypto/ssh"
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
	var far *ssh.OpenChannelError // from a jump host
	switch {
	case err == nil || errors.Is(err, context.Canceled):
		return err
	case errors.As(err, &dns) && dns.IsNotFound:
		return reason{"the name " + dns.Name + " was not found; check the spelling, the DNS server or the VPN", err}
	case dns != nil:
		return reason{"the name " + dns.Name + " could not be looked up; check the network, the DNS server or the VPN", err}
	case errors.As(err, &far) && far.Reason == ssh.ConnectionFailed:
		return reason{"the jump host could not reach " + addr + "; check the address, the port, and that the service is turned on", err}
	case errors.As(err, &far) && far.Reason == ssh.Prohibited:
		return reason{"the jump host does not allow connections to " + addr + "; ask its administrator", err}
	case is(err, refusedErrs):
		return reason{addr + " refused the connection; check the port, and that the service is turned on", err}
	case is(err, noRouteErrs) && macHides(runtime.GOOS, err):
		return reason{"there is no way to " + addr + "; check the network or the VPN, and that GeekTerm is turned on in System Settings > Privacy & Security > Local Network", err}
	case is(err, noRouteErrs):
		return reason{"there is no way to " + addr + "; check the network or the VPN", err}
	case errors.Is(err, errTimeout) || errors.Is(err, os.ErrDeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, syscall.ETIMEDOUT) || errors.Is(err, syscall.Errno(10060)):
		return reason{addr + " does not answer; check the address, the network or the VPN", err}
	}
	return err
}

// macHides tells whether macOS may be the one that says no: a program that may
// not use the local network is told that there is no way there.
func macHides(system string, err error) bool {
	var op *net.OpError
	if system != "darwin" || !errors.Is(err, syscall.EHOSTUNREACH) || !errors.As(err, &op) {
		return false
	}
	to, ok := op.Addr.(*net.TCPAddr)
	return ok && (to.IP.IsPrivate() || to.IP.IsLinkLocalUnicast())
}

// explained tells whether the reason is in plain words already.
func explained(err error) bool { return errors.As(err, new(reason)) }

const allowLegacy = "choose Advanced > Allow legacy algorithms in the session"

// ofJumpHost says where the old algorithms of a jump host are allowed. In the
// session that is being opened it would not help, and make that one weaker.
func ofJumpHost(err error) error {
	if r, ok := err.(reason); ok && strings.HasSuffix(r.text, allowLegacy) {
		return reason{strings.TrimSuffix(r.text, allowLegacy) + "allow it under Advanced in the session of that jump host", r.err}
	}
	return err
}

// noCommon explains that two ends have no algorithm in common. Allowing the old
// ones is only offered where it helps.
func noCommon(addr string, ne *ssh.AlgorithmNegotiationError, legacy bool, err error) error {
	i := ssh.InsecureAlgorithms()
	old := slices.Concat(i.KeyExchanges, i.Ciphers, i.MACs, i.HostKeys)
	if !legacy && slices.ContainsFunc(ne.RequestedAlgorithms, func(s string) bool { return slices.Contains(old, s) }) {
		return reason{addr + " only has old encryption that is turned off as insecure; if the equipment cannot be updated, " + allowLegacy, err}
	}
	return reason{addr + " and GeekTerm have no encryption in common; the equipment may need an update", err}
}

// closedEarly is for a server that hung up before the login.
func closedEarly(addr string, err error) error {
	return reason{addr + " closed the connection before the login; it may be starting up, have too many connections, or block this computer. Wait a little and try again", err}
}

// refusal explains why the login itself failed. verified: the host key was
// accepted, so that the server got as far as the login.
func (a *auth) refusal(addr string, err error, verified bool) error {
	var op *net.OpError
	text := err.Error()
	gone := errors.Is(err, io.EOF) || errors.As(err, &op)
	switch {
	case !verified && strings.Contains(text, "version string"):
		text = addr + " answers, but not with SSH; check the port"
	case !verified && gone:
		return closedEarly(addr, err)
	case !verified:
		return fmt.Errorf("SSH to %s: %w", addr, err)
	case strings.Contains(text, "ssh: disconnect, reason 2:") && !a.login && a.offered > 0:
		text = addr + " hung up after too many SSH keys; choose the one to use in the session or credential profile"
	case gone:
		text = addr + " closed the connection during the login; check the user name and the password, and try again"
	case a.unsigned && !a.login:
		text = addr + " accepts your SSH key, but the key could not be used; unlock it, or approve it when you are asked"
	case a.t.noLocked && !a.login:
		text = "the SSH key for " + addr + " was not opened; try again and type its passphrase"
	case a.keys && !a.login && !a.signed:
		text = addr + " only accepts SSH keys, and none of yours was accepted; choose the right key in the session, or ask the administrator to add your public key"
	default:
		text = addr + " did not accept the login; check the user name and the password, and try again"
	}
	return reason{text, err}
}
