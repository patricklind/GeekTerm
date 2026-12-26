package connection

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/geekterm/geekterm/internal/credentials"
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
	KeepaliveSec     int
	TimeoutSec       int
	LegacyAlgorithms bool
	AgentForwarding  bool
	Forwards         []string
}

func (t *Target) addr() string { return net.JoinHostPort(t.Host, strconv.Itoa(t.Port)) }

type Dialer struct {
	HostKeys *security.HostKeys
	Secrets  Resolver
	UI       UI
	// Audit is optional and never receives secrets.
	Audit func(kind, detail string)
	// NoDefaultKeys disables the ~/.ssh/id_* fallback (used by tests).
	NoDefaultKeys bool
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
	cancel  context.CancelFunc
	once    sync.Once
}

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
	var via *ssh.Client
	for i := range hops {
		cl, err := d.client(ctx, via, &hops[i])
		if err != nil {
			return nil, err
		}
		c.clients = append(c.clients, cl)
		go keepalive(life, cl, hops[i].KeepaliveSec)
		via = cl
	}
	t := &hops[len(hops)-1]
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
	if c.sess, err = via.NewSession(); err != nil {
		return nil, fmt.Errorf("open session: %w", err)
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
		return nil, fmt.Errorf("request terminal: %w", err)
	}
	if err = c.sess.Shell(); err != nil {
		return nil, fmt.Errorf("start shell: %w", err)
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

func (c *sshConn) Read(p []byte) (int, error)  { return c.out.Read(p) }
func (c *sshConn) Write(p []byte) (int, error) { return c.in.Write(p) }
func (c *sshConn) Resize(cols, rows int) error { return c.sess.WindowChange(rows, cols) }

func (c *sshConn) Wait() string {
	err := c.sess.Wait()
	var ee *ssh.ExitError
	switch {
	case err == nil:
		return "exit status 0"
	case errors.As(err, &ee) && ee.Signal() != "":
		return "terminated by signal " + ee.Signal()
	case errors.As(err, &ee):
		return "exit status " + strconv.Itoa(ee.ExitStatus())
	}
	return "connection lost"
}

func (c *sshConn) Close() error {
	c.once.Do(func() {
		c.cancel()
		if c.sess != nil {
			c.sess.Close()
		}
		for i := len(c.clients) - 1; i >= 0; i-- {
			c.clients[i].Close()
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
		case <-time.After(max(every, 15*time.Second)):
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

func (d *Dialer) client(ctx context.Context, via *ssh.Client, t *Target) (*ssh.Client, error) {
	addr := t.addr()
	timeout := time.Duration(max(t.TimeoutSec, 1)) * time.Second
	d.UI.Notice("Connecting to " + addr)

	dctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var nc net.Conn
	var err error
	if via == nil {
		nc, err = (&net.Dialer{}).DialContext(dctx, "tcp", addr)
	} else {
		nc, err = via.DialContext(dctx, "tcp", addr)
	}
	if err != nil {
		return nil, fmt.Errorf("connect to %s: %w", addr, err)
	}
	// Closing the socket is the only way to interrupt a handshake.
	stop := context.AfterFunc(ctx, func() { nc.Close() })
	defer stop()
	// The timeout covers the network part of the handshake, not the time the
	// user spends reading a prompt. A timer works for tunnelled connections
	// too, which have no deadlines.
	watchdog := time.AfterFunc(timeout, func() { nc.Close() })
	defer watchdog.Stop()

	user, err := d.username(ctx, t, watchdog)
	if err != nil {
		nc.Close()
		return nil, err
	}
	alg := algorithms(t.LegacyAlgorithms)
	a := &auth{d: d, ctx: ctx, t: t}
	defer a.close()
	cfg := &ssh.ClientConfig{
		User:              user,
		Config:            ssh.Config{KeyExchanges: alg.KeyExchanges, Ciphers: alg.Ciphers, MACs: alg.MACs},
		HostKeyAlgorithms: d.HostKeys.Prefer(addr, alg.HostKeys),
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			watchdog.Stop()
			return d.verify(ctx, addr, key)
		},
		BannerCallback: func(m string) error { d.UI.Notice(m); return nil },
		Auth:           a.methods(),
	}
	conn, chans, reqs, err := ssh.NewClientConn(nc, addr, cfg)
	if err != nil {
		nc.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if a.err != nil {
			return nil, a.err
		}
		var ne *ssh.AlgorithmNegotiationError
		if errors.As(err, &ne) && !t.LegacyAlgorithms {
			return nil, fmt.Errorf("%s offers only algorithms that are disabled as insecure; legacy algorithms can be allowed for this session: %w", addr, err)
		}
		return nil, fmt.Errorf("SSH to %s: %w", addr, err)
	}
	d.audit("ssh.connected", user+"@"+addr)
	return ssh.NewClient(conn, chans, reqs), nil
}

var errHostKey = errors.New("host key was not accepted")

func (d *Dialer) verify(ctx context.Context, addr string, key ssh.PublicKey) error {
	v, old, err := d.HostKeys.Check(addr, key)
	if err != nil {
		return err
	}
	q := Question{Kind: "hostkey", Host: addr, Fingerprint: key.Type() + " " + ssh.FingerprintSHA256(key)}
	switch v {
	case security.Trusted:
		return nil
	case security.Revoked:
		d.audit("hostkey.revoked", addr+" "+q.Fingerprint)
		return fmt.Errorf("the host key of %s is marked as revoked", addr)
	case security.Changed:
		q.Kind, q.Recorded = "hostkey-changed", old
		d.audit("hostkey.changed", addr+" "+q.Fingerprint)
	}
	a, err := d.UI.Ask(ctx, q)
	if err != nil {
		return err
	}
	if !a.OK {
		return errHostKey
	}
	// Replacing a key takes more than a click: the host name must be typed.
	if v == security.Changed && (len(a.Values) != 1 || strings.TrimSpace(a.Values[0]) != addr) {
		return errHostKey
	}
	d.audit("hostkey.trusted", addr+" "+q.Fingerprint)
	return d.HostKeys.Trust(addr, key)
}

func (d *Dialer) username(ctx context.Context, t *Target, w *time.Timer) (string, error) {
	if t.Username != "" {
		return t.Username, nil
	}
	if t.Profile != nil {
		if t.Profile.Username != "" {
			return t.Profile.Username, nil
		}
		if t.Profile.UsernameRef != "" {
			w.Stop()
			s, err := d.Secrets.Resolve(ctx, t.Profile.UsernameRef)
			if err != nil {
				return "", err
			}
			defer s.Wipe()
			return s.Reveal(), nil
		}
	}
	w.Stop()
	a, err := d.UI.Ask(ctx, Question{Kind: "auth", Host: t.addr(), Text: "User name", Fields: []Field{{Label: "User name", Echo: true}}})
	if err != nil {
		return "", err
	}
	if !a.OK || len(a.Values) != 1 || a.Values[0] == "" {
		return "", errors.New("no user name given")
	}
	return a.Values[0], nil
}

// auth supplies credentials for one server. Everything is resolved lazily:
// nothing is fetched until the host key is accepted and the server has asked.
type auth struct {
	d       *Dialer
	ctx     context.Context
	t       *Target
	err     error // first provider failure, more useful than "unable to authenticate"
	pwUsed  bool
	otpUsed bool
	agent   io.ReadWriteCloser
}

func (a *auth) close() {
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

func (a *auth) secret(ref string) (string, error) {
	s, err := a.d.Secrets.Resolve(a.ctx, ref)
	if err != nil {
		return "", a.fail(err)
	}
	defer s.Wipe()
	return s.Reveal(), nil
}

func (a *auth) ask(text string, f []Field) ([]string, error) {
	r, err := a.d.UI.Ask(a.ctx, Question{Kind: "auth", Host: a.t.addr(), Text: text, Fields: f})
	if err != nil {
		return nil, err
	}
	if !r.OK || len(r.Values) != len(f) {
		return nil, a.fail(errors.New("authentication cancelled"))
	}
	return r.Values, nil
}

func (a *auth) signers() ([]ssh.Signer, error) {
	p := a.profile()
	var out []ssh.Signer
	if p.KeyPath != "" {
		s, err := a.keyFile(p)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	if sock := credentials.AgentPath(p.AgentSocket); sock != "" {
		if c, err := dialAgent(sock); err == nil {
			a.agent = c
			if s, err := agent.NewClient(c).Signers(); err == nil {
				out = append(out, s...)
			} else {
				a.d.UI.Notice("SSH agent: " + err.Error())
			}
		} else if p.AgentSocket != "" && p.AgentSocket != "system" {
			a.d.UI.Notice("SSH agent: " + err.Error())
		}
	}
	if a.t.Profile == nil && !a.d.NoDefaultKeys {
		home, _ := os.UserHomeDir()
		for _, n := range []string{"id_ed25519", "id_ecdsa", "id_rsa"} {
			// Only keys that open without a passphrase; others belong in an agent.
			if b, err := os.ReadFile(filepath.Join(home, ".ssh", n)); err == nil {
				if s, err := ssh.ParsePrivateKey(b); err == nil {
					out = append(out, s)
				}
			}
		}
	}
	return out, nil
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
	b, err := os.ReadFile(expand(p.KeyPath))
	if err != nil {
		return nil, a.fail(fmt.Errorf("private key: %w", err))
	}
	defer clear(b)
	s, err := ssh.ParsePrivateKey(b)
	var missing *ssh.PassphraseMissingError
	if !errors.As(err, &missing) {
		if err != nil {
			return nil, a.fail(fmt.Errorf("private key %s: %w", p.KeyPath, err))
		}
		return s, nil
	}
	var pass string
	if p.PassphraseRef != "" {
		pass, err = a.secret(p.PassphraseRef)
	} else {
		var v []string
		if v, err = a.ask("Passphrase for "+p.KeyPath, []Field{{Label: "Passphrase"}}); err == nil {
			pass = v[0]
		}
	}
	if err != nil {
		return nil, err
	}
	if s, err = ssh.ParsePrivateKeyWithPassphrase(b, []byte(pass)); err != nil {
		return nil, a.fail(fmt.Errorf("private key %s: %w", p.KeyPath, err))
	}
	return s, nil
}

func (a *auth) password() (string, error) {
	if ref := a.profile().PasswordRef; ref != "" && !a.pwUsed {
		a.pwUsed = true
		return a.secret(ref)
	}
	text := "Password"
	if a.pwUsed {
		text = "The password was rejected. Password"
	}
	a.pwUsed = true
	v, err := a.ask(text, []Field{{Label: "Password"}})
	if err != nil {
		return "", err
	}
	return v[0], nil
}

var (
	passwordPrompt = regexp.MustCompile(`(?i)password`)
	otpPrompt      = regexp.MustCompile(`(?i)(one.?time|otp|verification|token|passcode|authenticator|\bcode\b)`)
)

// interactive answers what it safely can and asks the user for the rest. A
// stored secret is only sent for a hidden prompt that clearly names it.
func (a *auth) interactive(name, instruction string, questions []string, echos []bool) ([]string, error) {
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
	for i, q := range questions {
		var err error
		switch {
		case !a.otpUsed && p.OTPRef != "" && otpPrompt.MatchString(q):
			a.otpUsed = true
			out[i], err = a.secret(p.OTPRef)
		case !echos[i] && !a.pwUsed && p.PasswordRef != "" && passwordPrompt.MatchString(q) && !otpPrompt.MatchString(q):
			a.pwUsed = true
			out[i], err = a.secret(p.PasswordRef)
		default:
			fields, idx = append(fields, Field{Label: strings.TrimSpace(q), Echo: echos[i]}), append(idx, i)
		}
		if err != nil {
			return nil, err
		}
	}
	if len(fields) > 0 {
		v, err := a.ask(strings.TrimSpace(name+"\n"+instruction), fields)
		if err != nil {
			return nil, err
		}
		for j, i := range idx {
			out[i] = v[j]
		}
	}
	return out, nil
}
