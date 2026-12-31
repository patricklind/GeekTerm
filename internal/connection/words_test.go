package connection

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/credentials"
	"github.com/geekterm/geekterm/internal/keys"
	"github.com/geekterm/geekterm/internal/testssh"
	"golang.org/x/crypto/ssh"
)

// What a person is told when a connection fails, and what is asked at a login.

func fails(t *testing.T, d *Dialer, want string, hops ...Target) {
	t.Helper()
	c, err := d.SSH(ctxT(t), hops, "xterm", 80, 24)
	if err == nil {
		c.Close()
	}
	if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "ssh: ") {
		t.Errorf("%v, want %q", err, want)
	}
}

func answers(v ...string) func(Question) Answer {
	return func(q Question) Answer {
		if q.Kind != "auth" {
			return Answer{OK: true}
		}
		if len(v) == 0 {
			return Answer{}
		}
		a := Answer{OK: true, Values: []string{v[0]}}
		v = v[1:]
		return a
	}
}

func TestRefusedLoginsInPlainWords(t *testing.T) {
	pw := testssh.Start(t, testssh.Options{Password: "s3cret"})
	d, u := dialer(t, answers("a", "b", "c", "d", "e"))
	fails(t, d, "did not accept the login", target(pw, nil))
	if len(u.asked) != 4 { // the host key, and three times the password
		t.Errorf("%+v", u.asked)
	}
	d, _ = dialer(t, answers())
	fails(t, d, "only accepts SSH keys", target(testssh.Start(t, testssh.Options{Authorized: testssh.NewKey(t).PublicKey()}), nil))
	d, _ = dialer(t, func(Question) Answer { return Answer{} })
	fails(t, d, errHostKey.Error(), target(pw, nil))
}

func TestServersThatAreNotReady(t *testing.T) {
	for want, serve := range map[string]func(net.Conn){
		"closed the connection before the login": func(net.Conn) {},
		"answers, but not with SSH":              func(c net.Conn) { io.WriteString(c, strings.Repeat("x", 2000)); io.Copy(io.Discard, c) },
		"did not start SSH in time":              func(c net.Conn) { io.Copy(io.Discard, c) },
	} {
		d, _ := dialer(t, yes)
		tg := listen(t, serve)
		tg.Username, tg.TimeoutSec = "a", 1
		fails(t, d, want, tg)
		// Only what never began may be tried again by itself, as before.
		_, err := d.SSH(ctxT(t), []Target{tg}, "xterm", 80, 24)
		if Unreachable(err) != !strings.Contains(want, "not with SSH") {
			t.Error(want, "retry", Unreachable(err))
		}
	}
}

func TestReasonsOnTheWay(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	shut := l.Addr().(*net.TCPAddr)
	l.Close()
	gone := Target{Host: "127.0.0.1", Port: shut.Port, Username: "admin", TimeoutSec: 5}
	jump := target(testssh.Start(t, testssh.Options{Password: "s3cret"}), &credentials.Profile{PasswordRef: "op://a/b/pw"})
	d, _ := dialer(t, yes)
	fails(t, d, "the jump host could not reach "+shut.String(), jump, gone)
	gone.Proxy = "socks5://" + shut.String()
	fails(t, d, "the proxy at "+shut.String()+" refused the connection", gone)

	if err := explain("h:22", &ssh.OpenChannelError{Reason: ssh.Prohibited}); !strings.Contains(err.Error(), "does not allow") {
		t.Error(err)
	}
	if err := explain("h:22", &net.DNSError{Name: "h", Err: "server misbehaving"}); !strings.Contains(err.Error(), "could not be looked up") {
		t.Error(err)
	}
	for ip, want := range map[string]bool{"10.0.0.1": true, "169.254.1.1": true, "fe80::1": true, "8.8.8.8": false} {
		op := &net.OpError{Op: "dial", Addr: &net.TCPAddr{IP: net.ParseIP(ip)}, Err: syscall.EHOSTUNREACH}
		if macHides("darwin", op) != want || macHides("linux", op) {
			t.Error(ip)
		}
	}
}

func TestNoCommonAlgorithms(t *testing.T) {
	old := &ssh.AlgorithmNegotiationError{}
	old.RequestedAlgorithms = []string{"diffie-hellman-group1-sha1"}
	strange := &ssh.AlgorithmNegotiationError{}
	strange.RequestedAlgorithms = []string{"new@example.com"}
	for _, x := range []struct {
		e      *ssh.AlgorithmNegotiationError
		legacy bool
		want   string
	}{{old, false, "Allow legacy algorithms"}, {old, true, "in common"}, {strange, false, "in common"}} {
		if err := noCommon("h:22", x.e, x.legacy, x.e); !strings.Contains(err.Error(), x.want) || !errors.As(err, new(*ssh.AlgorithmNegotiationError)) {
			t.Error(err)
		}
	}
}

// The permission belongs to the session of the jump host, not to the one opened.
func TestOldEncryptionOfAJumpHost(t *testing.T) {
	old := &ssh.AlgorithmNegotiationError{}
	old.RequestedAlgorithms = []string{"diffie-hellman-group1-sha1"}
	err := ofJumpHost(noCommon("h:22", old, false, old))
	if s := err.Error(); strings.Contains(s, "Allow legacy algorithms") || !strings.HasSuffix(s, "in the session of that jump host") || !errors.As(err, new(*ssh.AlgorithmNegotiationError)) {
		t.Error(err)
	}
	if ofJumpHost(net.ErrClosed) != net.ErrClosed {
		t.Error("another error was changed")
	}
}

func TestPortForwardInUse(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	_, port, _ := net.SplitHostPort(l.Addr().String())
	f, err := ParseForward("L " + port + ":h:80")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.start(t.Context(), nil); err == nil || !strings.HasPrefix(err.Error(), "port "+port+" on this computer is in use") {
		t.Error(err)
	}
}

func TestWhyACertificateIsNotTrusted(t *testing.T) {
	now := time.Now()
	leaf := &x509.Certificate{NotBefore: now.Add(-time.Hour)}
	early := &x509.Certificate{NotBefore: now.Add(time.Hour)}
	for _, x := range []struct {
		err  error
		leaf *x509.Certificate
		want string
	}{
		{x509.UnknownAuthorityError{}, leaf, "nobody that this computer trusts"},
		{x509.HostnameError{Certificate: leaf}, leaf, "another name"},
		{x509.CertificateInvalidError{Reason: x509.Expired}, leaf, "has expired"},
		{x509.CertificateInvalidError{Reason: x509.Expired}, early, "not valid yet"},
		{errors.New("other"), leaf, "other"},
	} {
		if got := distrust(x.err, x.leaf, now); !strings.Contains(got, x.want) {
			t.Error(got)
		}
	}
	tg := listen(t, func(c net.Conn) { io.WriteString(c, "login: "); io.Copy(io.Discard, c) })
	tg.TimeoutSec = 5
	d, _ := dialer(t, yes)
	_, err := d.Plain(ctxT(t), nil, tg, TelnetTLS, "xterm", 80, 24)
	if err == nil || !strings.Contains(err.Error(), "does not use TLS on this port") || !errors.As(err, new(tls.RecordHeaderError)) {
		t.Error(err)
	}
}

// told is said, which is not there on Windows.
func told(notices []string, part string) bool {
	return strings.Contains(strings.Join(notices, "\n"), part)
}

func auths(u *ui) (texts []string) {
	for _, q := range u.asked {
		if q.Kind == "auth" {
			texts = append(texts, q.Text)
		}
	}
	return texts
}

func TestRejectedPasswordSaysSo(t *testing.T) {
	saved := "The saved password in the credential profile Core was rejected."
	for _, o := range []testssh.Options{{Password: "right"}, {Interactive: map[string]string{"Password: ": "right"}}} {
		s := testssh.Start(t, o)
		for _, x := range []struct {
			p    *credentials.Profile
			want []string
		}{
			{nil, []string{"", "The password was rejected."}},
			{&credentials.Profile{Name: "Core", PasswordRef: "op://a/b/pw"}, []string{saved, "The password was rejected."}},
		} {
			d, u := dialer(t, answers("wrong", "right"))
			c, err := d.SSH(ctxT(t), []Target{target(s, x.p)}, "xterm", 80, 24)
			if err != nil {
				t.Fatal(err)
			}
			c.Close()
			got := auths(u)
			if len(got) != 2 || !strings.HasPrefix(got[0], x.want[0]) || got[1] != x.want[1] || x.p == nil && strings.Contains(got[0], "rejected") {
				t.Errorf("%q", got)
			}
		}
	}
}

// Neither a code nor the questions for a new password are a refusal.
func TestOtherQuestionsAreNoRefusal(t *testing.T) {
	for _, second := range []string{"Verification code: ", "New password: ", "Current password: "} {
		s := testssh.Start(t, testssh.Options{Config: func(c *ssh.ServerConfig) {
			c.KeyboardInteractiveCallback = func(_ ssh.ConnMetadata, ask ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
				for _, q := range []string{"Password: ", second} {
					if _, err := ask("", "", []string{q}, []bool{false}); err != nil {
						return nil, err
					}
				}
				return nil, nil
			}
		}})
		d, u := dialer(t, answers("a", "b"))
		c, err := d.SSH(ctxT(t), []Target{target(s, nil)}, "xterm", 80, 24)
		if err != nil {
			t.Fatal(err)
		}
		c.Close()
		if got := auths(u); len(got) != 2 || strings.Contains(strings.Join(got, ""), "rejected") {
			t.Errorf("%s: %q", second, got)
		}
	}
}

type emptyKeychain struct{}

func (emptyKeychain) Resolve(context.Context, string) (*credentials.Secret, error) {
	return nil, credentials.ErrNotInKeychain
}

// lockedFile makes a private key file with a passphrase.
func lockedFile(t *testing.T, pass string) (string, ssh.PublicKey) {
	k, err := keys.Generate("ed25519")
	if err != nil {
		t.Fatal(err)
	}
	b, err := ssh.MarshalPrivateKeyWithPassphrase(k, "", []byte(pass))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "k")
	if err := os.WriteFile(path, pem.EncodeToMemory(b), 0o600); err != nil {
		t.Fatal(err)
	}
	pub, _ := ssh.NewPublicKey(k.Public())
	return path, pub
}

func TestSecretsThatAreNotInTheKeychain(t *testing.T) {
	const gone = "is not in the keychain of this computer"
	for _, o := range []testssh.Options{{Password: "right"}, {Interactive: map[string]string{"Password: ": "right"}}} {
		d, u := dialer(t, answers("right"))
		d.Secrets = emptyKeychain{}
		c, err := d.SSH(ctxT(t), []Target{target(testssh.Start(t, o), &credentials.Profile{Name: "Core", PasswordRef: "keychain://x"})}, "xterm", 80, 24)
		if err != nil {
			t.Fatal(err)
		}
		c.Close()
		if got := auths(u); len(got) != 1 || !strings.Contains(got[0], "“Core” "+gone) || !told(u.notices, gone) {
			t.Errorf("%q %q", got, u.notices)
		}
	}
	path, pub := lockedFile(t, "open")
	d, u := dialer(t, answers("wrong", "open"))
	d.Secrets = emptyKeychain{}
	c, err := d.SSH(ctxT(t), []Target{target(testssh.Start(t, testssh.Options{Authorized: pub}), &credentials.Profile{Name: "Core", KeyPath: path, PassphraseRef: "keychain://x"})}, "xterm", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if got := auths(u); len(got) != 2 || !strings.Contains(got[0], gone) || !strings.HasPrefix(got[1], "That passphrase") {
		t.Errorf("%q", got)
	}
}

func TestWhyTheChosenKeyIsNotUsed(t *testing.T) {
	path, pub := lockedFile(t, "open")
	none := filepath.Join(t.TempDir(), "none")
	other := testssh.Options{Password: "s3cret", Authorized: testssh.NewKey(t).PublicKey()}
	for name, x := range map[string]struct {
		o       testssh.Options
		p       *credentials.Profile
		key     string
		answers []string
		want    string
	}{
		"no file in the profile": {other, &credentials.Profile{KeyPath: none}, "", []string{"s3cret"}, "SSH key: the key file " + none + " was not found"},
		"wrong passphrase":       {other, &credentials.Profile{KeyPath: path}, "", []string{"1", "2", "3", "s3cret"}, "SSH key: the passphrase for " + path + " was wrong"},
		"refused by the server":  {other, nil, path, []string{"open", "s3cret"}, "did not accept the SSH key chosen for this session"},
		"a slip":                 {testssh.Options{Authorized: pub}, nil, path, []string{"1", "open"}, ""},
	} {
		// Opening a key takes long on a busy computer, so there is no limit here.
		d, u := dialer(t, answers(x.answers...))
		tg := target(testssh.Start(t, x.o), x.p)
		tg.Key = x.key
		c, err := d.SSH(t.Context(), []Target{tg}, "xterm", 80, 24)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		c.Close()
		if !told(u.notices, x.want) || told(u.notices, "No SSH key was found") {
			t.Errorf("%s: %q", name, u.notices)
		}
	}
}

func TestTypedUserName(t *testing.T) {
	s := testssh.Start(t, testssh.Options{Password: "s3cret"})
	p := &credentials.Profile{PasswordRef: "op://a/b/pw"}
	d, u := dialer(t, answers("bob"))
	tg := target(s, p)
	tg.Username = ""
	c, err := d.SSH(ctxT(t), []Target{tg}, "xterm", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if TypedUser(c) != "bob" || !u.asked[0].Fields[0].Required {
		t.Errorf("%q %+v", TypedUser(c), u.asked)
	}
	tg.Username = "admin" // nobody typed this one
	if c, err = d.SSH(ctxT(t), []Target{tg}, "xterm", 80, 24); err != nil {
		t.Fatal(err)
	}
	c.Close()
	if TypedUser(c) != "" {
		t.Error(TypedUser(c))
	}
	tg.Username = ""
	d, _ = dialer(t, answers(" "))
	fails(t, d, "no user name given", tg)
}
