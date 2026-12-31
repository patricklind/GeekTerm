package connection

import (
	"bytes"
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/geekterm/geekterm/internal/credentials"
	"github.com/geekterm/geekterm/internal/keys"
	"github.com/geekterm/geekterm/internal/security"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

// Target is one SSH server and how to log in to it.
type Target struct {
	Name, Host       string
	Port             int
	Username         string // overrides the profile's
	Profile          *credentials.Profile
	Key              string // the only one to offer; see CheckKey
	KeepaliveSec     int
	TimeoutSec       int
	LegacyAlgorithms bool
	AgentForwarding  bool
	Forwards         []string
	Command          string // run instead of a shell

	// How the first server is reached. At most one is set.
	Proxy        string // see ParseProxy
	ProxyProfile *credentials.Profile
	ProxyCommand string // see ParseCommand

	proxyLogin *proxyLogin // set while one connection is made in two steps

	// Set for another try, after a server that was offered too many keys.
	round      int
	shown      map[string]bool // public keys that it has seen
	ownKeyOnly bool
	ownRefused bool // the key file of the profile was not accepted
	noLocked   bool // the user did not want to open a key
	user       string
}

// addr is in lower case because known_hosts is compared exactly. Otherwise a
// changed key could look like a new host when the name is typed differently.
// The zone of an IPv6 address is case-sensitive.
func (t *Target) addr() string {
	host, zone, scoped := strings.Cut(t.Host, "%")
	host = strings.ToLower(host)
	if scoped {
		host += "%" + zone
	}
	return net.JoinHostPort(host, strconv.Itoa(t.Port))
}

// secretUser reports whether the user name must be fetched from a provider.
func (t *Target) secretUser() bool {
	return t.Username == "" && t.Profile != nil && t.Profile.Username == "" && t.Profile.UsernameRef != ""
}

// AsksUser reports whether the user has to type the user name.
func (t *Target) AsksUser() bool {
	return t.Username == "" && (t.Profile == nil || t.Profile.Username == "" && t.Profile.UsernameRef == "")
}

type Dialer struct {
	HostKeys *security.HostKeys
	Secrets  Resolver
	UI       UI
	// Audit is optional and never receives secrets.
	Audit func(kind, detail string)
	// Memory is optional: passwords the user asked to have remembered.
	Memory *credentials.Memory
	// NoDefaultKeys disables the ~/.ssh/id_* fallback (used by tests).
	NoDefaultKeys bool

	key   string // of the server that was verified last
	typed string // the user name for the last login, if the user typed it
}

func (d *Dialer) audit(kind, detail string) {
	if d.Audit != nil {
		d.Audit(kind, detail)
	}
}

type sshConn struct {
	clients []*ssh.Client // first hop first
	sess    *ssh.Session
	in      io.WriteCloser
	out     io.Reader
	down    chan error // the last client's transport error
	cancel  context.CancelFunc
	once    sync.Once
	key     string
	typed   string
	command bool // instead of a shell
}

func (t *Target) timeout() time.Duration { return time.Duration(max(t.TimeoutSec, 1)) * time.Second }

// SSH connects through hops (the target last) and opens an interactive shell.
func (d *Dialer) SSH(ctx context.Context, hops []Target, term string, cols, rows int) (_ Conn, err error) {
	if len(hops) == 0 {
		return nil, errors.New("no target")
	}
	life, cancel := context.WithCancel(context.Background())
	c := &sshConn{cancel: cancel}
	defer func() {
		if err != nil {
			c.Close()
		}
	}()
	via, err := d.hops(ctx, life, c, hops[:len(hops)-1])
	if err == nil {
		via, err = d.hop(ctx, life, c, via, &hops[len(hops)-1])
	}
	c.key, c.typed = d.key, d.typed
	if err != nil {
		return nil, err
	}
	// Nothing below takes a context, so cancelling closes the connection.
	defer context.AfterFunc(ctx, func() { c.clients[0].Close() })()
	c.down = make(chan error, 1)
	go func() { c.down <- via.Wait() }()
	t := &hops[len(hops)-1]
	// A device may accept the login and then never answer, and so may a jump
	// host. Only the first one has a socket whose end does not wait for them.
	var late atomic.Bool
	limit := time.AfterFunc(t.timeout(), func() { late.Store(true); c.clients[0].Close() })
	defer limit.Stop()
	defer func() {
		if err != nil && ctx.Err() != nil {
			err = ctx.Err()
		} else if err != nil && late.Load() {
			err = fmt.Errorf("connect to %s: %w", t.addr(), errTimeout)
		}
	}()
	for _, s := range t.Forwards {
		f, err := ParseForward(s)
		if err != nil {
			return nil, err
		}
		if err := f.start(life, via); err != nil {
			d.UI.Notice(err.Error()) // a busy port should not cost the user the session
		} else {
			d.UI.Notice("Forwarding " + s)
		}
	}
	// The login has worked, and still there is nothing to type in.
	shut := func(err error) error {
		return reason{t.addr() + " accepted the login, but did not open a terminal; too many may be open, or your user may not have one", err}
	}
	if c.sess, err = via.NewSession(); err != nil {
		return nil, shut(err)
	}
	if t.AgentForwarding {
		if err := d.forwardAgent(via, c.sess, t); err != nil {
			d.UI.Notice("Agent forwarding: " + err.Error())
		}
	}
	if c.in, err = c.sess.StdinPipe(); err != nil {
		return nil, err
	}
	if c.out, err = c.sess.StdoutPipe(); err != nil {
		return nil, err
	}
	if err = c.sess.RequestPty(term, rows, cols, ssh.TerminalModes{ssh.ECHO: 1, ssh.TTY_OP_ISPEED: 38400, ssh.TTY_OP_OSPEED: 38400}); err != nil {
		return nil, shut(err)
	}
	if c.command = t.Command != ""; c.command {
		if err = c.sess.Start(t.Command); err != nil {
			return nil, reason{t.addr() + " did not run the command of the session; check it under Advanced", err}
		}
	} else if err = c.sess.Shell(); err != nil {
		return nil, shut(err)
	}
	return c, nil
}

func (d *Dialer) forwardAgent(cl *ssh.Client, s *ssh.Session, t *Target) error {
	setting := ""
	if t.Profile != nil {
		setting = t.Profile.AgentSocket
	}
	p := credentials.AgentPath(setting)
	if p == "" {
		return errors.New("no agent available")
	}
	if err := agent.ForwardToRemote(cl, p); err != nil {
		return err
	}
	return agent.RequestAgentForwarding(s)
}

// Client is the SSH connection to the target, or nil when it is of another kind.
func Client(c Conn) *ssh.Client {
	if s, ok := c.(*sshConn); ok && len(s.clients) > 0 {
		return s.clients[len(s.clients)-1]
	}
	return nil
}

// HostKey is the fingerprint of the server at the end, or "".
func HostKey(c Conn) string {
	if s, ok := c.(*sshConn); ok {
		return s.key
	}
	return ""
}

// TypedUser is the user name that the login worked with, if the user was asked
// for it, or "".
func TypedUser(c Conn) string {
	if s, ok := c.(*sshConn); ok {
		return s.typed
	}
	return ""
}

func (c *sshConn) Read(p []byte) (int, error)  { return c.out.Read(p) }
func (c *sshConn) Write(p []byte) (int, error) { return c.in.Write(p) }
func (c *sshConn) Resize(cols, rows int) error { return c.sess.WindowChange(rows, cols) }

func (c *sshConn) Wait() string {
	err := c.sess.Wait()
	var ee *ssh.ExitError
	switch {
	case err == nil && c.command:
		return "the command is done"
	case err == nil:
		return LoggedOut
	case errors.As(err, &ee) && ee.Signal() != "":
		return "terminated by signal " + ee.Signal()
	case errors.As(err, &ee):
		return "exit status " + strconv.Itoa(ee.ExitStatus())
	}
	// No status. The transport tells a server that hung up from a lost network.
	select {
	case err = <-c.down:
		if err != nil && !errors.Is(err, io.EOF) && !strings.HasPrefix(err.Error(), "ssh: disconnect") {
			return Lost
		}
	case <-time.After(200 * time.Millisecond):
	}
	return "closed by the remote host"
}

func (c *sshConn) Close() error {
	c.once.Do(func() {
		c.cancel()
		// The first hop owns the socket. Closing it first makes writes that
		// are stuck in the others fail, where they would block a polite close.
		for _, cl := range c.clients {
			cl.Close()
		}
	})
	return nil
}

func keepalive(ctx context.Context, c *ssh.Client, sec int) {
	if sec <= 0 {
		return
	}
	every := time.Duration(sec) * time.Second
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		done := make(chan error, 1)
		go func() { _, _, err := c.SendRequest("keepalive@openssh.com", true, nil); done <- err }()
		select {
		case <-ctx.Done():
			return
		case err := <-done:
			if err != nil {
				return
			}
		case <-time.After(max(3*every, 15*time.Second)):
			c.Close() // unblocks Read, which reports the loss
			return
		}
	}
}

func algorithms(legacy bool) ssh.Algorithms {
	a := ssh.SupportedAlgorithms()
	if legacy {
		i := ssh.InsecureAlgorithms()
		a.KeyExchanges = append(a.KeyExchanges, i.KeyExchanges...)
		a.Ciphers = append(a.Ciphers, i.Ciphers...)
		a.MACs = append(a.MACs, i.MACs...)
		a.HostKeys = append(a.HostKeys, i.HostKeys...)
	}
	return a
}

// client logs in to one server. kill, if set, breaks the whole route.
func (d *Dialer) client(ctx context.Context, via *ssh.Client, t *Target, kill func()) (*ssh.Client, error) {
	// SSH wants the user name before it shows the host key. A name that comes
	// from a provider is therefore fetched only after a separate handshake
	// that ends once the key has been accepted.
	if t.secretUser() {
		// Both handshakes go through the proxy; its login is asked for once.
		t.proxyLogin = &proxyLogin{}
		defer func() { t.proxyLogin = nil }()
		if _, err := d.handshake(ctx, via, t, kill, true); !errors.Is(err, errVerified) {
			return nil, err
		}
	}
	return d.handshake(ctx, via, t, kill, false)
}

var errVerified = errors.New("host key accepted")

func (d *Dialer) handshake(ctx context.Context, via *ssh.Client, t *Target, kill func(), verifyOnly bool) (*ssh.Client, error) {
	addr := t.addr()
	timeout := t.timeout()
	nc, err := d.open(ctx, via, t)
	if err != nil {
		return nil, err
	}
	a := &auth{d: d, ctx: ctx, t: t}
	defer a.close()
	// Closing the socket is the only way to interrupt a handshake, and the
	// same goes for an agent that does not answer.
	abort := func() {
		a.close()
		if kill != nil {
			kill()
		}
		nc.Close()
	}
	stop := context.AfterFunc(ctx, abort)
	defer stop()
	// The limit covers waiting for the server, not the time the user spends
	// reading a prompt. A timer works for tunnelled connections too, which
	// have no deadlines.
	w := &watchdog{limit: timeout}
	w.timer = time.AfterFunc(timeout, func() { w.fired.Store(true); abort() })
	defer w.timer.Stop()

	user := "geekterm"
	if t.user != "" {
		user = t.user
	} else if !verifyOnly {
		if user, err = d.username(ctx, t, w); err != nil {
			nc.Close()
			return nil, err
		}
	}
	alg := algorithms(t.LegacyAlgorithms)
	if t.shown == nil {
		t.shown = map[string]bool{}
		defer func() { t.shown = nil }()
	}
	line := &watched{Conn: nc}
	a.w, a.user, a.line = w, user, line
	// once more makes a new connection. Nothing of this one may live on: its
	// clock would close the route while the user is asked.
	onceMore := func(again Target) (*ssh.Client, error) {
		w.timer.Stop()
		stop()
		a.close()
		again.user, again.ownRefused = user, again.ownRefused || t.shown[a.own]
		return d.handshake(ctx, via, &again, kill, false)
	}
	// The login starts after the host key. A proxy command may have logged in
	// to something on the way, and nobody can tell from here.
	accepted, verified := t.ProxyCommand != "", false
	var refused error // the host key
	cfg := &ssh.ClientConfig{
		User:              user,
		Config:            ssh.Config{KeyExchanges: alg.KeyExchanges, Ciphers: alg.Ciphers, MACs: alg.MACs},
		HostKeyAlgorithms: d.HostKeys.Prefer(addr, alg.HostKeys),
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			if err := d.verify(ctx, addr, key, w, nil); err != nil {
				refused = err
				return err
			}
			verified = true
			accepted, d.key = true, ssh.FingerprintSHA256(key)
			w.extend(max(timeout, authLimit))
			if verifyOnly {
				return errVerified
			}
			return nil
		},
		BannerCallback: func(m string) error { d.UI.Notice(m); return nil },
		Auth:           a.methods(),
	}
	conn, chans, reqs, err := ssh.NewClientConn(line, addr, cfg)
	if err != nil {
		nc.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if errors.Is(err, errVerified) {
			return nil, errVerified
		}
		if a.declined && !t.noLocked && !w.fired.Load() {
			again := *t
			again.noLocked, again.shown = true, nil
			return onceMore(again)
		}
		if a.err == errAgent {
			return nil, fmt.Errorf("connect to %s: %w", addr, errAgent)
		}
		if a.err != nil {
			return nil, a.err
		}
		if w.fired.Load() {
			err = fmt.Errorf("connect to %s: %w", addr, errTimeout)
			if !verified {
				err = reason{addr + " was reached, but did not start SSH in time; check that the port is the one for SSH, or try again", err}
			}
			if !accepted {
				err = early{err}
			}
			return nil, err
		}
		// A device that is starting up accepts connections and drops them.
		var op *net.OpError
		if !accepted && (errors.Is(err, io.EOF) || errors.As(err, &op)) {
			return nil, early{closedEarly(addr, err)}
		}
		var ne *ssh.AlgorithmNegotiationError
		if errors.As(err, &ne) {
			offer := ne.Error() // the server decides how long
			d.audit("ssh.algorithms", addr+" "+strings.ToValidUTF8(offer[:min(len(offer), 1000)], ""))
			return nil, noCommon(addr, ne, t.LegacyAlgorithms, err)
		}
		if refused != nil {
			return nil, refused
		}
		// A server counts each key as an attempt, and hangs up after some: with
		// an agent full of keys nobody would get as far as the password.
		if accepted && !verifyOnly && !t.ownKeyOnly && t.Key == "" && (a.offered > 1 || t.round > 0) && !a.login && !a.signed && (line.broken() != nil || !strings.Contains(err.Error(), "unable to authenticate")) {
			again := *t
			again.round++
			// It may have hung up without looking at the last one.
			delete(t.shown, a.last)
			if t.round == 0 && len(t.shown) < a.offered {
				d.UI.Notice("The server hung up after too many SSH keys. Trying again with the next ones. ~/.ssh/config or a credential profile can name the one to use.")
			} else {
				d.UI.Notice("The server hung up after too many SSH keys. Trying again without those of the agent. A credential profile can name the one to use.")
				again.ownKeyOnly = true
			}
			return onceMore(again)
		}
		return nil, a.refusal(addr, err, verified)
	}
	a.keep()
	if d.typed = ""; t.AsksUser() {
		d.typed = user
	}
	settle(nc)
	if t.secretUser() {
		d.audit("ssh.connected", addr)
	} else {
		d.audit("ssh.connected", user+"@"+addr)
	}
	return ssh.NewClient(conn, chans, reqs), nil
}

var (
	errHostKey   = errors.New("host key was not accepted")
	errTimeout   = errors.New("the server did not answer in time")
	errAgent     = errors.New("the SSH agent did not answer in time; unlock or restart it")
	errCancelled = credentials.ErrCancelled
)

// authLimit is how long a server may take to answer a login step. It is long
// because approval on a phone or in an agent happens inside that step.
var authLimit = 2 * time.Minute

// watched remembers that the server closed the connection. The library would go
// on to the password there, and the user would be asked for nothing.
type watched struct {
	net.Conn
	err atomic.Pointer[error]
}

func (c *watched) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	if err != nil {
		c.err.CompareAndSwap(nil, &err)
	}
	return n, err
}

func (c *watched) broken() error {
	if err := c.err.Load(); err != nil {
		return *err
	}
	return nil
}

// watchdog closes a connection that keeps the user waiting.
type watchdog struct {
	timer *time.Timer
	limit time.Duration
	fired atomic.Bool
}

func (w *watchdog) extend(limit time.Duration) {
	w.limit = limit
	w.timer.Reset(limit)
}

// restart gives the next step the whole time, unless it is up already.
func (w *watchdog) restart() {
	if !w.fired.Load() {
		w.timer.Reset(w.limit)
	}
}

// pause stops the clock while the user is asked; call the result to go on.
func (w *watchdog) pause() func() {
	w.timer.Stop()
	return func() { w.timer.Reset(w.limit) }
}

func (d *Dialer) verify(ctx context.Context, addr string, key ssh.PublicKey, w *watchdog, cert *Certificate) error {
	for {
		done, err := d.askHostKey(ctx, addr, key, w, cert)
		if done || err != nil {
			return err
		}
	}
}

// askHostKey returns false when another key was recorded while the user was
// asked, so that the question must be asked again as it is now.
func (d *Dialer) askHostKey(ctx context.Context, addr string, key ssh.PublicKey, w *watchdog, cert *Certificate) (bool, error) {
	v, old, err := d.HostKeys.Check(addr, key)
	if err != nil {
		return false, err
	}
	q := Question{Kind: "hostkey", Host: addr, Fingerprint: key.Type() + " " + ssh.FingerprintSHA256(key), Certificate: cert}
	switch v {
	case security.Trusted:
		return true, nil
	case security.Revoked:
		d.audit("hostkey.revoked", addr+" "+q.Fingerprint)
		return false, fmt.Errorf("the host key of %s is marked as revoked", addr)
	case security.Changed:
		q.Kind, q.Recorded = "hostkey-changed", old
		d.audit("hostkey.changed", addr+" "+q.Fingerprint)
	}
	defer w.pause()()
	a, err := d.UI.Ask(ctx, q)
	if err != nil {
		return false, err
	}
	if !a.OK {
		return false, errHostKey
	}
	// Replacing a key takes more than a click: the host name must be typed.
	if v == security.Changed && (len(a.Values) != 1 || strings.TrimSpace(a.Values[0]) != addr) {
		return false, errHostKey
	}
	done, err := d.HostKeys.Accept(addr, key, v, old)
	if done && err == nil {
		d.audit("hostkey.trusted", addr+" "+q.Fingerprint)
	}
	return done, err
}

func (d *Dialer) username(ctx context.Context, t *Target, w *watchdog) (string, error) {
	if t.Username != "" {
		return t.Username, nil
	}
	if t.Profile != nil {
		if t.Profile.Username != "" {
			return t.Profile.Username, nil
		}
		if t.Profile.UsernameRef != "" {
			defer w.pause()()
			s, err := d.Secrets.Resolve(ctx, t.Profile.UsernameRef)
			if err != nil {
				return "", err
			}
			defer s.Wipe()
			return s.Reveal(), nil
		}
	}
	defer w.pause()()
	a, err := d.UI.Ask(ctx, Question{Kind: "auth", Host: t.addr(), Text: "User name", Fields: []Field{{Label: "User name", Echo: true, Required: true}}})
	if err != nil {
		return "", err
	}
	if !a.OK || len(a.Values) != 1 || strings.TrimSpace(a.Values[0]) == "" {
		return "", errors.New("no user name given")
	}
	return a.Values[0], nil
}

// auth supplies credentials for one server. Everything is resolved lazily:
// nothing is fetched until the host key is accepted and the server has asked.
type auth struct {
	d         *Dialer
	ctx       context.Context
	t         *Target
	w         *watchdog
	err       error // first provider failure, more useful than "unable to authenticate"
	user      string
	place     string // of a proxy, which has a memory of its own
	typed     string // to be remembered if it works
	asked     int    // when it was typed; see Memory.Generation
	tried     string // remembered, and sent
	pwUsed    bool
	sent      sentPassword
	unsure    bool // the proxy did not say whether the remembered one is wrong
	otpUsed   bool
	line      *watched
	own, last string // the key file of the profile, and what was shown last
	offered   int    // keys
	keys      bool   // the server takes keys
	signed    bool   // it accepted one
	unsigned  bool   // but that one could not be used
	declined  bool   // the user did not open the key it accepted
	told      bool   // why a password is asked for
	login     bool   // it came as far as a password
	cancelled bool   // the user wants no more questions

	mu    sync.Mutex // guards what follows
	agent io.ReadWriteCloser
	ended bool
}

// close ends the attempt, also from another goroutine while the agent is asked.
func (a *auth) close() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ended = true
	if a.agent != nil {
		a.agent.Close()
	}
}

func (a *auth) profile() credentials.Profile {
	if a.t.Profile != nil {
		return *a.t.Profile
	}
	return credentials.Profile{}
}

func (a *auth) methods() []ssh.AuthMethod {
	return []ssh.AuthMethod{
		ssh.PublicKeysCallback(a.signers),
		ssh.RetryableAuthMethod(ssh.PasswordCallback(a.password), 3),
		ssh.RetryableAuthMethod(ssh.KeyboardInteractive(a.interactive), 3),
	}
}

func (a *auth) fail(err error) error {
	if a.err == nil {
		a.err = err
	}
	return err
}

// noKey tells why the key that was chosen is not used, as the server may now
// accept a password instead.
func (a *auth) noKey(err error) error {
	if !a.cancelled && a.over() != errTimeout {
		a.d.UI.Notice("SSH key: " + err.Error())
	}
	a.told = true
	return err
}

func (a *auth) secret(ref string) (string, error) {
	defer a.w.pause()()
	s, err := a.d.Secrets.Resolve(a.ctx, ref)
	if err != nil {
		a.cancelled = a.cancelled || errors.Is(err, errCancelled)
		return "", a.fail(err)
	}
	defer s.Wipe()
	return s.Reveal(), nil
}

// saved is secret for what the user can type instead. If it is gone from the
// keychain, text says so.
func (a *auth) saved(ref, what string) (v, text string, err error) {
	before := a.err
	v, err = a.secret(ref)
	if errors.Is(err, credentials.ErrNotInKeychain) {
		a.err = before
		text = "The " + what + " of the profile “" + a.profile().Name + "” is not in the keychain of this computer. Type it here, and save it again under Credential profiles."
		a.d.UI.Notice(text)
		return "", text, nil
	}
	return v, "", err
}

// sentPassword is where the password that the server got last came from.
type sentPassword int

const (
	sentNone sentPassword = iota
	sentTyped
	sentSaved // in the profile
)

// rejected is what to say when a password is asked for once more.
func (a *auth) rejected() string {
	if n := a.profile().Name; a.sent == sentSaved && n != "" {
		return "The saved password in the credential profile " + n + " was rejected. Type the right one, and change it under Credential profiles."
	}
	return "The password was rejected."
}

func (a *auth) memoryKey() string {
	where := a.t.addr()
	if a.place != "" {
		where = a.place
	}
	return "password\x00" + a.user + "\x00" + where
}

// remembered returns a password that the user typed earlier. It is used once.
func (a *auth) remembered() (string, bool) {
	if a.pwUsed || a.profile().PasswordRef != "" {
		return "", false
	}
	v, ok := a.d.Memory.Get(a.memoryKey())
	if ok {
		a.pwUsed, a.tried = true, v
	}
	return v, ok
}

// refused forgets a remembered password when the server asks again.
func (a *auth) refused() {
	if a.tried != "" {
		a.d.Memory.Drop(a.memoryKey(), a.tried)
		a.tried = ""
	}
}

// keep remembers what was typed, now that the login has worked.
func (a *auth) keep() {
	if a.typed != "" {
		a.d.Memory.Put(a.memoryKey(), a.typed, a.asked)
		a.typed = ""
	}
}

func (a *auth) ask(text string, f []Field) ([]string, error) {
	r, err := a.question(Question{Text: text, Fields: f})
	return r.Values, err
}

func (a *auth) question(q Question) (Answer, error) {
	// The library tries the next method after a refusal, which must not
	// bring up another prompt.
	if a.cancelled {
		return Answer{}, a.err
	}
	r, err := a.prompt(q)
	if err != nil {
		return Answer{}, err
	}
	if !r.OK || len(r.Values) != len(q.Fields) {
		a.cancelled = true
		return Answer{}, a.fail(errCancelled)
	}
	return r, nil
}

func (a *auth) prompt(q Question) (Answer, error) {
	q.Kind, q.Host = "auth", a.t.addr()
	q.Remember = q.Remember && a.d.Memory != nil
	defer a.w.pause()()
	r, err := a.d.UI.Ask(a.ctx, q)
	// Not before: GeekTerm may have been locked and opened while it waited.
	r.Remember, r.asked = r.Remember && q.Remember, a.d.Memory.Generation()
	return r, err
}

// why tells once what came of the keys, before the user types a password.
func (a *auth) why() {
	if a.told || a.signed {
		return
	}
	a.told = true
	switch n := len(a.t.shown); {
	case !a.keys:
		a.d.UI.Notice("This server does not take SSH keys")
	case a.t.Key != "" && n > 0:
		a.d.UI.Notice("The server did not accept the SSH key chosen for this session. Its public key may not be on the server yet.")
	case n == 0:
		a.d.UI.Notice("No SSH key was found to try")
	case n == 1:
		a.d.UI.Notice("The server did not accept the SSH key that was tried")
	default:
		a.d.UI.Notice(fmt.Sprintf("The server accepted none of the %d SSH keys that were tried", n))
	}
}

func (a *auth) signers() (out []ssh.Signer, err error) {
	p := a.profile()
	defer func() {
		// Those that the server refused before it hung up are not shown again.
		var fresh []ssh.Signer
		for _, s := range out {
			if a.t.ownKeyOnly || !a.t.shown[string(s.PublicKey().Marshal())] {
				fresh = append(fresh, a.watch(s))
			}
		}
		out, a.offered, a.keys = fresh, len(fresh), true
	}()
	safe := func(s ssh.Signer) ssh.Signer {
		if a.t.LegacyAlgorithms {
			return s
		}
		return withoutSHA1(s)
	}
	chosen, inAgent := agentKey(a.t.Key)
	if a.t.Key != "" {
		if inAgent == "" && expand(p.KeyPath) != expand(a.t.Key) {
			// These belong to the profile's own key.
			p.KeyPath, p.CertPath, p.PassphraseRef = a.t.Key, "", ""
		} else if inAgent != "" {
			p.KeyPath, p.AgentSocket = "", chosen
		}
	}
	cert := a.certificate(p)
	same := func(a, b ssh.PublicKey) bool { return bytes.Equal(a.Marshal(), b.Marshal()) }
	// with offers the certificate before the bare key, and nothing twice.
	with := func(s ssh.Signer, own *ssh.Certificate) {
		if cert != nil && same(cert.Key, s.PublicKey()) {
			own, cert = cert, nil
		}
		for _, x := range out {
			if same(x.PublicKey(), s.PublicKey()) {
				return
			}
		}
		if own != nil {
			if c, err := ssh.NewCertSigner(own, s); err == nil {
				out = append(out, c)
			}
		}
		out = append(out, s)
	}
	if p.KeyPath != "" && !a.t.ownRefused { // its passphrase is not asked for in vain
		s, err := a.keyFile(p)
		if err != nil {
			return nil, a.noKey(err)
		}
		a.own = string(s.PublicKey().Marshal())
		with(safe(s), nil)
	}
	if inAgent != "" {
		s, err := a.fromAgent(p.AgentSocket, inAgent)
		if err != nil {
			return nil, a.noKey(a.fail(err))
		}
		for _, x := range s {
			with(safe(x), nil)
		}
	}
	if a.t.Key != "" || a.t.ownKeyOnly {
		return out, nil
	}
	conf := a.sshConfig()
	var held []ssh.Signer // by the agent
	sock, chose := credentials.AgentPath(p.AgentSocket), p.AgentSocket != "" && p.AgentSocket != "system"
	if chose && sock != "" {
		conf.Only = false // the user has said here which agent to use
	} else if conf.Off {
		return out, nil
	}
	if !chose && conf.Agent != "" {
		sock, chose = credentials.AgentPath(conf.Agent), true
	}
	if sock != "" {
		if held, err = a.held(sock); a.over() == errTimeout {
			return nil, err
		} else if err != nil && (chose || !errors.As(err, new(noAgent))) {
			a.d.UI.Notice(err.Error())
		}
	}
	files, usual := conf.Files, false
	if conf.Off {
		files = nil
	} else if len(files) == 0 && p.KeyPath == "" && !a.d.NoDefaultKeys {
		files, usual = usualKeys(), true
	}
	own := a.ownKeys(files)
	for _, k := range own {
		for _, s := range held {
			if raw, err := ssh.ParsePublicKey(s.PublicKey().Marshal()); err == nil && same(bare(raw), k.pub) {
				with(safe(s), k.cert)
				k.signer = nil // no passphrase is needed
			}
		}
		if k.signer != nil && !usual {
			with(safe(k.signer), k.cert)
		}
	}
	if !conf.Only {
		for _, s := range held {
			with(safe(s), nil)
		}
	}
	if usual {
		for _, k := range own {
			if k.signer != nil {
				with(safe(k.signer), k.cert)
			}
		}
	}
	if cert != nil && p.CertPath != "" && !a.t.ownRefused {
		a.d.UI.Notice("Certificate " + p.CertPath + ": its key is neither in the key file nor in the SSH agent")
	}
	return out, nil
}

// certificate reads the one the profile names, or the one beside its key.
func (a *auth) certificate(p credentials.Profile) *ssh.Certificate {
	path := p.CertPath
	if path == "" {
		if p.KeyPath == "" {
			return nil
		}
		path = keys.CertFor(p.KeyPath)
	}
	c, err := keys.Certificate(expand(path))
	if err != nil {
		if p.CertPath != "" || !errors.Is(err, os.ErrNotExist) {
			a.d.UI.Notice("Certificate " + path + ": " + err.Error())
		}
		return nil
	}
	if keys.Expired(c, time.Now()) {
		a.d.UI.Notice("Certificate " + path + ": " + keys.CertText(c, time.Now()))
		return nil
	}
	return c
}

// withoutSHA1 keeps an RSA key from signing with SHA-1, which the library
// would do for a server that does not say what it supports.
func withoutSHA1(s ssh.Signer) ssh.Signer {
	if as, ok := s.(ssh.AlgorithmSigner); ok && slices.Contains([]string{ssh.KeyAlgoRSA, ssh.CertAlgoRSAv01}, s.PublicKey().Type()) {
		if m, err := ssh.NewSignerWithAlgorithms(as, []string{ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSASHA512}); err == nil {
			return m
		}
	}
	return s
}

func expand(p string) string {
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, rest)
		}
	}
	return p
}

func (a *auth) keyFile(p credentials.Profile) (ssh.Signer, error) {
	b, err := keys.Read(expand(p.KeyPath))
	if err != nil {
		switch {
		case errors.Is(err, os.ErrNotExist):
			err = reason{"the key file " + p.KeyPath + " was not found; choose it again in the session or credential profile", err}
		case errors.Is(err, os.ErrPermission):
			err = reason{"you may not read the key file " + p.KeyPath + "; change its permissions, or choose another", err}
		default:
			err = fmt.Errorf("private key %s: %w", p.KeyPath, err)
		}
		return nil, a.fail(err)
	}
	defer clear(b)
	open := func(pass []byte) (ssh.Signer, error) {
		k, err := keys.Parse(b, pass)
		if err != nil {
			return nil, err
		}
		return ssh.NewSignerFromSigner(k)
	}
	s, err := open(nil)
	var missing *ssh.PassphraseMissingError
	if !errors.As(err, &missing) {
		if err != nil {
			return nil, a.fail(fmt.Errorf("private key %s: %w", p.KeyPath, err))
		}
		return s, nil
	}
	try := func(pass string) (ssh.Signer, error) {
		s, err := open([]byte(pass))
		if errors.Is(err, x509.IncorrectPasswordError) {
			return nil, reason{"the passphrase for " + p.KeyPath + " was wrong", err}
		} else if err != nil {
			return nil, fmt.Errorf("private key %s: %w", p.KeyPath, err)
		}
		return s, nil
	}
	what, text := "passphrase\x00"+p.KeyPath, "Passphrase for "+p.KeyPath
	if p.PassphraseRef != "" {
		pass, gone, err := a.saved(p.PassphraseRef, "passphrase")
		if err != nil {
			return nil, err
		}
		if gone == "" {
			if s, err = try(pass); err != nil {
				return nil, a.fail(err)
			}
			return s, nil
		}
		text = gone + "\n" + text
	} else {
		if pass, ok := a.d.Memory.Get(what); ok {
			if s, err := open([]byte(pass)); err == nil {
				return s, nil
			}
			a.d.Memory.Drop(what, pass) // the file has changed
		}
	}
	for range 3 {
		var r Answer
		if r, err = a.question(Question{Text: text, Fields: []Field{{Label: "Passphrase"}}, Remember: p.PassphraseRef == ""}); err != nil {
			return nil, err
		}
		if s, err = try(r.Values[0]); err == nil {
			if r.Remember {
				a.d.Memory.Put(what, r.Values[0], r.asked)
			}
			return s, nil
		}
		if !errors.Is(err, x509.IncorrectPasswordError) {
			break
		}
		text = "That passphrase did not open the key. Passphrase for " + p.KeyPath
	}
	return nil, a.fail(err)
}

// over tells why nobody should be asked for more on this connection.
func (a *auth) over() error {
	a.mu.Lock()
	ended := a.ended
	a.mu.Unlock()
	if ended {
		return errTimeout
	}
	if a.declined && !a.t.noLocked {
		return errCancelled // the other keys come first, on a new one
	}
	if a.line == nil { // the login of a proxy
		return nil
	}
	return a.line.broken()
}

func (a *auth) password() (string, error) {
	if err := a.over(); err != nil {
		return "", err
	}
	a.login = true
	text := "Password"
	if ref := a.profile().PasswordRef; ref != "" && !a.pwUsed {
		a.pwUsed = true
		v, gone, err := a.saved(ref, "password")
		if err != nil || gone == "" {
			a.sent = sentSaved
			return v, err
		}
		text = gone
	} else if v, ok := a.remembered(); ok {
		a.sent = sentTyped
		return v, nil
	} else if a.pwUsed {
		text = a.rejected()
	}
	a.refused()
	if a.unsure {
		text = "The proxy did not connect with the remembered password, and does not say whether it is wrong."
	}
	a.pwUsed, a.sent = true, sentTyped
	return a.typedPassword(text)
}

func (a *auth) typedPassword(text string) (string, error) {
	a.typed = ""
	a.why()
	r, err := a.question(Question{Text: text, Fields: []Field{{Label: "Password"}}, Remember: a.profile().PasswordRef == ""})
	if err != nil {
		return "", err
	}
	if r.Remember {
		a.typed, a.asked = r.Values[0], r.asked
	}
	return r.Values[0], nil
}

var (
	passwordPrompt = regexp.MustCompile(`(?i)password`)
	// Changing one takes several, and none of them was rejected.
	newPassword = regexp.MustCompile(`(?i)\b(new|old|current|re-?type|re-?enter|repeat|again|confirm|verify|change|expired)\b`)
	otpPrompt   = regexp.MustCompile(`(?i)(one.?time|\b[th]?otp\b|verification code|passcode|authenticator|authentication code|2fa|^\W*(enter\s+)?(your\s+)?(token|code)\W*$)`)
)

// interactive answers what it safely can and asks the user for the rest. A
// stored secret is only sent for a hidden prompt that clearly names it.
func (a *auth) interactive(name, instruction string, questions []string, echos []bool) ([]string, error) {
	if err := a.over(); err != nil {
		return nil, err
	}
	a.login = true
	if len(questions) == 0 {
		if instruction != "" {
			a.d.UI.Notice(instruction)
		}
		return nil, nil
	}
	p := a.profile()
	out := make([]string, len(questions))
	var fields []Field
	var idx []int
	pw := -1 // the field that is a password, if there is exactly one
	text, from := "", a.sent
	for i, q := range questions {
		isPassword := !echos[i] && passwordPrompt.MatchString(q) && !otpPrompt.MatchString(q)
		if isPassword {
			if v, ok := a.remembered(); ok {
				out[i], from = v, sentTyped
				continue
			}
			a.refused()
			if len(questions) == 1 && a.sent != sentNone && !newPassword.MatchString(q+"\n"+instruction) {
				text = a.rejected()
			}
		}
		var err error
		switch {
		case !a.otpUsed && p.OTPRef != "" && otpPrompt.MatchString(q):
			a.otpUsed = true
			out[i], err = a.secret(p.OTPRef)
		case isPassword && !a.pwUsed && p.PasswordRef != "":
			a.pwUsed = true
			var gone string
			if out[i], gone, err = a.saved(p.PasswordRef, "password"); gone == "" {
				from = sentSaved
				break
			}
			text = gone
			fallthrough
		default:
			if isPassword {
				from = sentTyped
			}
			if isPassword && pw < 0 {
				pw = len(fields)
			} else if isPassword {
				pw = -2 // an old and a new one, perhaps
			}
			fields, idx = append(fields, Field{Label: strings.TrimSpace(q), Echo: echos[i]}), append(idx, i)
		}
		if err != nil {
			return nil, err
		}
	}
	if len(fields) > 0 {
		if pw != -1 {
			a.typed = ""
			a.why()
		}
		r, err := a.question(Question{Text: strings.TrimSpace(text), Said: strings.TrimSpace(name + "\n" + instruction), Fields: fields, Remember: pw >= 0 && p.PasswordRef == ""})
		if err != nil {
			return nil, err
		}
		for j, i := range idx {
			out[i] = r.Values[j]
		}
		if r.Remember {
			a.typed, a.asked = r.Values[pw], r.asked
		}
	}
	a.sent = from
	return out, nil
}
