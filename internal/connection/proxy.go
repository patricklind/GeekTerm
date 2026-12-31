package connection

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/crypto/ssh"
)

var proxyPorts = map[string]string{"socks5": "1080", "socks4": "1080", "http": "8080", "https": "443"}

// ParseProxy checks a proxy address: scheme://host[:port].
func ParseProxy(s string) (*url.URL, error) {
	u, err := url.Parse(s)
	if err != nil || proxyPorts[u.Scheme] == "" || u.Hostname() == "" || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("invalid proxy (use socks5://host:port, socks4://host:port, http://host:port or https://host:port)")
	}
	if u.User != nil {
		return nil, errors.New("a proxy address cannot contain a login; choose a credential profile instead")
	}
	port := u.Port()
	if port == "" {
		port = proxyPorts[u.Scheme]
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return nil, errors.New("port must be between 1 and 65535")
	}
	u.Host = net.JoinHostPort(u.Hostname(), port)
	return u, nil
}

// open makes the connection that a protocol runs on: through the previous
// server, a proxy or a command, or directly.
func (d *Dialer) open(ctx context.Context, via *ssh.Client, t *Target) (net.Conn, error) {
	addr := t.addr()
	d.UI.Notice("Connecting to " + addr)
	var nc net.Conn
	var err error
	switch {
	case via == nil && t.ProxyCommand != "":
		nc, err = d.command(t)
	case via == nil && t.Proxy != "":
		nc, err = d.proxy(ctx, t)
	default:
		dctx, cancel := context.WithTimeout(ctx, t.timeout())
		defer cancel()
		if via == nil {
			nc, err = (&net.Dialer{Control: keepUrgent}).DialContext(dctx, "tcp", addr)
		} else {
			nc, err = via.DialContext(dctx, "tcp", addr)
		}
		if err != nil && dctx.Err() != nil {
			err = errTimeout
		}
		if err != nil {
			err = early{explain(addr, err)}
		}
	}
	if ctx.Err() != nil {
		if nc != nil {
			nc.Close()
		}
		return nil, ctx.Err()
	}
	if explained(err) { // names the address itself
		return nil, err
	}
	if err != nil {
		return nil, fmt.Errorf("connect to %s: %w", addr, err)
	}
	return nc, nil
}

// proxyLogin remembers a login between two connections made right after each other.
type proxyLogin struct {
	known      bool
	user, pass string
}

var (
	errProxyLogin   = errors.New("the proxy asks for a login")
	errProxyRefused = errors.New("the proxy rejected the login")
)

// unaccepted is what went wrong after a login was sent and before the proxy had
// accepted it. Not every proxy says that a login is wrong; some just hang up.
type unaccepted struct{ error }

func (e unaccepted) Unwrap() error { return e.error }

// loginDoubtful tells whether err may mean that the login is wrong, and not only
// that the network is gone. Only errProxyRefused says that it is.
func loginDoubtful(err error) bool {
	return errors.As(err, new(unaccepted)) && !is(err, noRouteErrs) &&
		!errors.Is(err, syscall.ETIMEDOUT) && !errors.Is(err, syscall.Errno(10060))
}

// proxy asks a proxy for a connection to t. The proxy looks up the name, so
// the local name server never sees it.
func (d *Dialer) proxy(ctx context.Context, t *Target) (net.Conn, error) {
	u, err := ParseProxy(t.Proxy)
	if err != nil {
		return nil, err
	}
	d.UI.Notice("Using proxy " + u.Host)
	parent := ctx
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	// As in handshake, the time the user spends on a prompt does not count.
	w := &watchdog{limit: t.timeout()}
	w.timer = time.AfterFunc(w.limit, func() { w.fired.Store(true); cancel() })
	defer w.timer.Stop()

	port, _ := strconv.Atoi(u.Port())
	pt := &Target{Host: u.Hostname(), Port: port, Profile: t.ProxyProfile}
	// What is remembered is for this proxy only, also not for another kind at
	// the same address, which may not encrypt it.
	a := &auth{d: d, ctx: ctx, t: pt, w: w, place: u.Scheme + "://" + u.Host, told: true}
	// Without a name in a profile it is asked for too, and remembered with it.
	askUser := u.Scheme != "socks4" && (t.ProxyProfile == nil || t.ProxyProfile.Username+t.ProxyProfile.UsernameRef+t.ProxyProfile.PasswordRef == "")
	who := "user\x00" + a.place
	loggedIn := false
	// The remembered login that did not work, and the last password.
	var doubted struct{ key, user, pass string }
	used := ""
	asked := 0 // see Memory.Generation
	login := func() (string, string, error) {
		loggedIn = true
		if l := t.proxyLogin; l != nil && l.known {
			return l.user, l.pass, nil
		}
		asked = d.Memory.Generation()
		var err error
		if name, ok := d.Memory.Get(who); ok && askUser && a.user == "" && !a.unsure {
			a.user = name
		} else if a.user == "" { // or else only the password was wrong
			if a.user, err = d.username(ctx, pt, w); err != nil {
				return "", "", err
			}
			asked = d.Memory.Generation()
		}
		pass := ""
		if u.Scheme != "socks4" { // it has no password
			if pass, err = a.password(); err != nil {
				return "", "", err
			}
			used = pass
		}
		if u.Scheme != "https" {
			d.UI.Notice("The login to the proxy is not encrypted")
		}
		if t.proxyLogin != nil {
			*t.proxyLogin = proxyLogin{known: true, user: a.user, pass: pass}
		}
		return a.user, pass, nil
	}
	user, pass, auth := "", "", false
	for {
		nc, err := d.throughProxy(ctx, u, t, login, user, pass, auth)
		if err == nil {
			if x := doubted; x.pass != "" && (used != x.pass || a.user != x.user) { // so that one was wrong
				d.Memory.Drop(x.key, x.pass)
				d.Memory.Drop(who, x.user)
			}
			if a.typed != "" && askUser {
				d.Memory.Put(who, a.user, asked)
			}
			a.keep()
			return nc, nil
		}
		// A password that was remembered may have been changed since. When the
		// time is up or the user cancels, that says nothing about it.
		old := a.tried != "" && ctx.Err() == nil && loginDoubtful(err)
		if old {
			if errors.Is(err, errProxyRefused) {
				a.refused()
				d.Memory.Drop(who, a.user)
			} else {
				// It may be right, and the server not allowed. It is kept
				// until another one has worked. The user name is as doubtful.
				d.UI.Notice("proxy " + u.Host + ": " + err.Error())
				doubted.key, doubted.user, doubted.pass = a.memoryKey(), a.user, a.tried
				a.tried, a.unsure = "", true
				if askUser {
					a.user = ""
				}
			}
			if t.proxyLogin != nil {
				*t.proxyLogin = proxyLogin{}
			}
		}
		if old && !auth { // SOCKS asks for the login on the way
			continue
		}
		if old || errors.Is(err, errProxyLogin) && !auth {
			auth = true
			// A proxy usually hangs up after refusing, so start again.
			if user, pass, err = login(); err == nil {
				continue
			}
		}
		if parent.Err() == nil && w.fired.Load() {
			if err = errTimeout; !loggedIn {
				err = early{err}
			}
		}
		if explained(err) {
			return nil, err
		}
		return nil, fmt.Errorf("proxy %s: %w", u.Host, err)
	}
}

func (d *Dialer) throughProxy(ctx context.Context, u *url.URL, t *Target, login func() (string, string, error), user, pass string, auth bool) (_ net.Conn, err error) {
	nc, err := (&net.Dialer{}).DialContext(ctx, "tcp", u.Host)
	if err != nil {
		return nil, early{explain("the proxy at "+u.Host, err)}
	}
	raw := nc
	stop := context.AfterFunc(ctx, func() { raw.Close() })
	defer func() {
		if !stop() && err == nil {
			err = ctx.Err()
		}
		if err != nil {
			raw.Close()
		}
	}()
	switch u.Scheme {
	case "socks5":
		err = viaSOCKS5(nc, t.Host, t.Port, login)
	case "socks4":
		id := ""
		if t.ProxyProfile != nil {
			if id, _, err = login(); err != nil {
				return nil, err
			}
		}
		err = viaSOCKS4(nc, t.Host, t.Port, id)
	default:
		if u.Scheme == "https" {
			tc := tls.Client(nc, &tls.Config{ServerName: u.Hostname(), MinVersion: tls.VersionTLS12})
			if err = tc.HandshakeContext(ctx); err != nil {
				return nil, err
			}
			nc = tc
		}
		header := ""
		if auth {
			header = "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pass))
		}
		err = viaHTTP(nc, t.addr(), header)
	}
	if err != nil {
		return nil, err
	}
	return nc, nil
}

var socksErrors = map[byte]string{
	1: "general failure", 2: "the connection is not allowed", 3: "the network is unreachable", 4: "the host is unreachable",
	5: "the connection was refused", 6: "the server did not answer in time", 7: "the proxy cannot make connections", 8: "the address type is not supported",
}

// viaSOCKS5 follows RFC 1928 and 1929.
func viaSOCKS5(c io.ReadWriter, host string, port int, login func() (string, string, error)) error {
	if _, err := c.Write([]byte{5, 2, 0, 2}); err != nil { // no login, or user name and password
		return err
	}
	var b [2]byte
	if _, err := io.ReadFull(c, b[:]); err != nil {
		return err
	}
	if b[0] != 5 {
		return errors.New("this is not a SOCKS5 proxy")
	}
	switch b[1] {
	case 0:
	case 2:
		user, pass, err := login()
		if err != nil {
			return err
		}
		if user == "" || pass == "" || len(user) > 255 || len(pass) > 255 {
			return errors.New("the user name or password is empty or too long for the proxy")
		}
		m := append([]byte{1, byte(len(user))}, user...)
		m = append(append(m, byte(len(pass))), pass...)
		_, err = c.Write(m)
		clear(m)
		if err != nil {
			return unaccepted{err}
		}
		if _, err := io.ReadFull(c, b[:]); err != nil {
			return unaccepted{err}
		}
		if b[1] != 0 {
			return unaccepted{errProxyRefused}
		}
	default:
		return errors.New("the proxy wants a kind of login that is not supported")
	}
	m := []byte{5, 1, 0}
	if ip := net.ParseIP(host); ip == nil {
		if len(host) > 255 {
			return errors.New("host is too long")
		}
		m = append(append(m, 3, byte(len(host))), host...)
	} else if v4 := ip.To4(); v4 != nil {
		m = append(append(m, 1), v4...)
	} else {
		m = append(append(m, 4), ip...)
	}
	if _, err := c.Write(append(m, byte(port>>8), byte(port))); err != nil {
		return err
	}
	var r [5]byte // up to and including the first byte of the address
	if _, err := io.ReadFull(c, r[:]); err != nil {
		return err
	}
	if r[0] != 5 {
		return errors.New("this is not a SOCKS5 proxy")
	}
	if r[1] != 0 {
		if s := socksErrors[r[1]]; s != "" {
			return errors.New(s)
		}
		return fmt.Errorf("error %d", r[1])
	}
	rest := 0
	switch r[3] {
	case 1:
		rest = 4 - 1 + 2
	case 3:
		rest = int(r[4]) + 2
	case 4:
		rest = 16 - 1 + 2
	default:
		return errors.New("the answer from the proxy was not understood")
	}
	_, err := io.CopyN(io.Discard, c, int64(rest))
	return err
}

// viaSOCKS4 also sends names (SOCKS4a). It has no password.
func viaSOCKS4(c io.ReadWriter, host string, port int, id string) error {
	if strings.ContainsRune(id, 0) { // it ends the name
		return errors.New("the user name or password is empty or too long for the proxy")
	}
	ip := net.ParseIP(host)
	addr := ip.To4()
	if ip != nil && addr == nil {
		return errors.New("SOCKS4 cannot connect to IPv6 addresses")
	}
	if ip == nil {
		addr = net.IP{0, 0, 0, 1} // "the name follows"
	}
	m := append([]byte{4, 1, byte(port >> 8), byte(port)}, addr...)
	m = append(append(m, id...), 0)
	if ip == nil {
		m = append(append(m, host...), 0)
	}
	if _, err := c.Write(m); err != nil {
		return err
	}
	var r [8]byte
	if _, err := io.ReadFull(c, r[:]); err != nil {
		return err
	}
	if r[0] != 0 && r[0] != 4 { // some answer with the version
		return errors.New("this is not a SOCKS4 proxy")
	}
	if r[1] != 90 {
		return errors.New("the proxy refused the connection")
	}
	return nil
}

// A header can list several schemes, and the realm is free text.
var (
	quoted    = regexp.MustCompile(`"(\\.|[^"\\])*"`)
	basicAuth = regexp.MustCompile(`(?i)(^|,)\s*basic(\s|,|$)`)
)

const maxProxyHeader = 32 << 10

// viaHTTP uses the CONNECT method (RFC 9110). auth is the header value.
func viaHTTP(c io.ReadWriter, addr, auth string) (err error) {
	status := 0
	defer func() {
		// With 5xx the proxy has tried, or is itself in trouble.
		if err != nil && auth != "" && status/100 != 5 {
			err = unaccepted{err}
		}
	}()
	req := "CONNECT " + addr + " HTTP/1.1\r\nHost: " + addr + "\r\n"
	if auth != "" {
		req += "Proxy-Authorization: " + auth + "\r\n"
	}
	if _, err := io.WriteString(c, req+"\r\n"); err != nil {
		return err
	}
	// One byte at a time: what follows the header belongs to the tunnel.
	var head []byte
	for b := make([]byte, 1); !bytes.HasSuffix(head, []byte("\r\n\r\n")); {
		if _, err := io.ReadFull(c, b); err != nil {
			return err
		}
		if head = append(head, b[0]); len(head) > maxProxyHeader {
			return errors.New("the answer from the proxy was not understood")
		}
	}
	r, err := http.ReadResponse(bufio.NewReader(bytes.NewReader(head)), &http.Request{Method: http.MethodConnect})
	if err != nil {
		return errors.New("the answer from the proxy was not understood")
	}
	r.Body.Close()
	status = r.StatusCode
	switch {
	case r.StatusCode/100 == 2:
		return nil
	case r.StatusCode == http.StatusProxyAuthRequired && auth != "":
		return errProxyRefused
	case r.StatusCode == http.StatusProxyAuthRequired:
		for _, v := range r.Header.Values("Proxy-Authenticate") {
			if basicAuth.MatchString(quoted.ReplaceAllString(v, "")) {
				return errProxyLogin
			}
		}
		return errors.New("the proxy wants a kind of login that is not supported")
	}
	return fmt.Errorf("the proxy answered %s", r.Status)
}
