package connection

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/credentials"
	"github.com/geekterm/geekterm/internal/security"
	"github.com/geekterm/geekterm/internal/testssh"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

type ui struct {
	mu      sync.Mutex
	asked   []Question
	notices []string
	reply   func(Question) Answer
}

func (u *ui) Ask(_ context.Context, q Question) (Answer, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.asked = append(u.asked, q)
	return u.reply(q), nil
}
func (u *ui) Notice(s string) { u.mu.Lock(); u.notices = append(u.notices, s); u.mu.Unlock() }

type vault map[string]string

func (v vault) Resolve(_ context.Context, ref string) (*credentials.Secret, error) {
	if s, ok := v[ref]; ok {
		return credentials.NewSecret([]byte(s)), nil
	}
	return nil, errors.New("vault is locked")
}

func dialer(t testing.TB, reply func(Question) Answer) (*Dialer, *ui) {
	u := &ui{reply: reply}
	return &Dialer{HostKeys: &security.HostKeys{Path: filepath.Join(t.TempDir(), "known_hosts")}, Secrets: vault{"op://a/b/pw": "s3cret", "op://a/b/otp": "123456"}, UI: u, NoDefaultKeys: true}, u
}

func yes(q Question) Answer { return Answer{OK: strings.HasPrefix(q.Kind, "hostkey")} }

func target(s *testssh.Server, p *credentials.Profile) Target {
	if p != nil && p.AgentSocket == "" {
		p.AgentSocket = "none"
	}
	return Target{Host: s.Host, Port: s.Port, Username: "admin", Profile: p, TimeoutSec: 5}
}

func ctxT(t testing.TB) context.Context {
	c, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	return c
}

func expect(t testing.TB, r io.Reader, want string) string {
	t.Helper()
	return expectIn(t, r, want, 10*time.Second)
}

func expectIn(t testing.TB, r io.Reader, want string, limit time.Duration) string {
	t.Helper()
	var mu sync.Mutex
	var got bytes.Buffer
	text := func() string { mu.Lock(); defer mu.Unlock(); return got.String() }
	done := make(chan error, 1)
	go func() {
		b := make([]byte, 4096)
		for !strings.Contains(text(), want) {
			n, err := r.Read(b)
			mu.Lock()
			got.Write(b[:n])
			mu.Unlock()
			if err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	select {
	case err := <-done:
		if err != nil && !strings.Contains(text(), want) {
			t.Fatalf("waiting for %q: %v; got %q", want, err, text())
		}
	case <-time.After(limit):
		t.Fatalf("timeout waiting for %q; got %q", want, text())
	}
	return text()
}

func TestStoredPasswordShellResizeExit(t *testing.T) {
	s := testssh.Start(t, testssh.Options{Password: "s3cret"})
	d, u := dialer(t, yes)
	c, err := d.SSH(ctxT(t), []Target{target(s, &credentials.Profile{PasswordRef: "op://a/b/pw"})}, "xterm-256color", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	expect(t, c, "sim# ")
	c.Resize(132, 50)
	// The simulated server handles resizes and input side by side, so the first
	// answer may still show the old size.
	seen := make(chan struct{})
	go func() {
		for {
			c.Write([]byte("size\r"))
			select {
			case <-seen:
				return
			case <-time.After(20 * time.Millisecond):
			}
		}
	}()
	expect(t, c, "132x50")
	seen <- struct{}{}
	c.Write([]byte("exit 3\r"))
	io.Copy(io.Discard, c)
	if w := c.Wait(); w != "exit status 3" {
		t.Fatal(w)
	}
	if len(u.asked) != 1 || u.asked[0].Kind != "hostkey" {
		t.Fatalf("%+v", u.asked)
	}
}

func TestWrongStoredPasswordFallsBackToPrompt(t *testing.T) {
	s := testssh.Start(t, testssh.Options{Password: "other"})
	d, u := dialer(t, func(q Question) Answer { return Answer{OK: true, Values: []string{"other"}} })
	c, err := d.SSH(ctxT(t), []Target{target(s, &credentials.Profile{PasswordRef: "op://a/b/pw"})}, "xterm", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if len(u.asked) != 2 || u.asked[1].Fields[0].Echo {
		t.Fatalf("%+v", u.asked)
	}
}

func TestProviderFailureIsReported(t *testing.T) {
	s := testssh.Start(t, testssh.Options{Password: "x"})
	d, _ := dialer(t, yes)
	_, err := d.SSH(ctxT(t), []Target{target(s, &credentials.Profile{PasswordRef: "op://a/b/gone"})}, "xterm", 80, 24)
	if err == nil || !strings.Contains(err.Error(), "vault is locked") {
		t.Fatal(err)
	}
}

func TestKeyboardInteractiveWithOTP(t *testing.T) {
	s := testssh.Start(t, testssh.Options{Interactive: map[string]string{"Password: ": "s3cret", "Verification code: ": "123456"}})
	d, u := dialer(t, yes)
	c, err := d.SSH(ctxT(t), []Target{target(s, &credentials.Profile{PasswordRef: "op://a/b/pw", OTPRef: "op://a/b/otp"})}, "xterm", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if len(u.asked) != 1 {
		t.Fatalf("asked although everything was stored: %+v", u.asked)
	}
}

func TestSecretIsNotFetchedBeforeHostKeyIsAccepted(t *testing.T) {
	s := testssh.Start(t, testssh.Options{Password: "s3cret"})
	d, _ := dialer(t, func(Question) Answer { return Answer{} })
	d.Secrets = panicVault{t}
	_, err := d.SSH(ctxT(t), []Target{target(s, &credentials.Profile{PasswordRef: "op://a/b/pw"})}, "xterm", 80, 24)
	if err == nil || !strings.Contains(err.Error(), errHostKey.Error()) {
		t.Fatal(err)
	}
}

type panicVault struct{ t *testing.T }

func (p panicVault) Resolve(context.Context, string) (*credentials.Secret, error) {
	p.t.Error("secret resolved for an untrusted host")
	return nil, errors.New("no")
}

func TestChangedHostKey(t *testing.T) {
	s := testssh.Start(t, testssh.Options{Password: "s3cret"})
	reply := func(q Question) Answer { return Answer{OK: true} }
	d, u := dialer(t, func(q Question) Answer { return reply(q) })
	tg := []Target{target(s, &credentials.Profile{PasswordRef: "op://a/b/pw"})}
	c, err := d.SSH(ctxT(t), tg, "xterm", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	s.Stop()
	s2 := testssh.Start(t, testssh.Options{Password: "s3cret", Listen: s.Addr})
	// OK alone must not be enough for a changed key.
	if _, err := d.SSH(ctxT(t), tg, "xterm", 80, 24); err == nil {
		t.Fatal("changed key accepted without typing the host")
	}
	q := u.asked[len(u.asked)-1]
	if q.Kind != "hostkey-changed" || len(q.Recorded) != 1 || !strings.Contains(q.Recorded[0], ssh.FingerprintSHA256(s.Key.PublicKey())) || !strings.Contains(q.Fingerprint, ssh.FingerprintSHA256(s2.Key.PublicKey())) {
		t.Fatalf("%+v", q)
	}
	reply = func(q Question) Answer { return Answer{OK: true, Values: []string{s.Addr}} }
	if c, err = d.SSH(ctxT(t), tg, "xterm", 80, 24); err != nil {
		t.Fatal(err)
	}
	c.Close()
	n := len(u.asked)
	if c, err = d.SSH(ctxT(t), tg, "xterm", 80, 24); err != nil {
		t.Fatal(err)
	}
	c.Close()
	if len(u.asked) != n {
		t.Fatal("asked again for a trusted key")
	}
}

func TestLegacyAlgorithmsNeedOptIn(t *testing.T) {
	s := testssh.Start(t, testssh.Options{Password: "s3cret", Config: func(c *ssh.ServerConfig) {
		c.KeyExchanges = []string{"diffie-hellman-group1-sha1"}
	}})
	d, _ := dialer(t, yes)
	tg := target(s, &credentials.Profile{PasswordRef: "op://a/b/pw"})
	_, err := d.SSH(ctxT(t), []Target{tg}, "xterm", 80, 24)
	if err == nil || !strings.Contains(err.Error(), "Allow legacy algorithms") {
		t.Fatal(err)
	}
	tg.LegacyAlgorithms = true
	c, err := d.SSH(ctxT(t), []Target{tg}, "xterm", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
}

func TestJumpHostAndForwards(t *testing.T) {
	jump := testssh.Start(t, testssh.Options{Password: "s3cret"})
	s := testssh.Start(t, testssh.Options{Password: "s3cret"})
	echo, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer echo.Close()
	go func() {
		for {
			c, err := echo.Accept()
			if err != nil {
				return
			}
			go func() { io.Copy(c, c); c.Close() }()
		}
	}()
	free := func() string {
		l, _ := net.Listen("tcp", "127.0.0.1:0")
		defer l.Close()
		_, p, _ := net.SplitHostPort(l.Addr().String())
		return p
	}
	lp, dp, rp := free(), free(), free()
	p := &credentials.Profile{PasswordRef: "op://a/b/pw"}
	tg := target(s, p)
	tg.Forwards = []string{"L " + lp + ":" + echo.Addr().String(), "D " + dp, "R " + rp + ":" + echo.Addr().String()}
	d, u := dialer(t, yes)
	c, err := d.SSH(ctxT(t), []Target{target(jump, p), tg}, "xterm", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	expect(t, c, "sim# ")
	if len(u.asked) != 2 {
		t.Fatalf("both host keys must be verified: %+v", u.asked)
	}
	round := func(nc net.Conn) {
		nc.SetDeadline(time.Now().Add(5 * time.Second))
		nc.Write([]byte("ping"))
		b := make([]byte, 4)
		if _, err := io.ReadFull(nc, b); err != nil || string(b) != "ping" {
			t.Fatal(err, string(b))
		}
		nc.Close()
	}
	if nc, err := net.Dial("tcp", "127.0.0.1:"+rp); err != nil {
		t.Fatal(err)
	} else {
		round(nc)
	}

	nc, err := net.Dial("tcp", "127.0.0.1:"+lp)
	if err != nil {
		t.Fatal(err)
	}
	round(nc)
	nc, err = net.Dial("tcp", "127.0.0.1:"+dp)
	if err != nil {
		t.Fatal(err)
	}
	nc.Write([]byte{5, 1, 0})
	io.ReadFull(nc, make([]byte, 2))
	a := echo.Addr().(*net.TCPAddr)
	nc.Write(append([]byte{5, 1, 0, 3, 9}, append([]byte("127.0.0.1"), byte(a.Port>>8), byte(a.Port))...))
	rep := make([]byte, 10)
	if io.ReadFull(nc, rep); rep[1] != 0 {
		t.Fatalf("SOCKS reply %v", rep)
	}
	round(nc)
	c.Close()
	time.Sleep(100 * time.Millisecond)
	if nc, err := net.Dial("tcp", "127.0.0.1:"+lp); err == nil {
		nc.Close()
		t.Fatal("forward outlived its session")
	}
}

func TestCancelAndTimeout(t *testing.T) {
	ln, _ := net.Listen("tcp", "127.0.0.1:0") // accepts, never speaks
	defer ln.Close()
	a := ln.Addr().(*net.TCPAddr)
	d, _ := dialer(t, yes)
	tg := Target{Host: "127.0.0.1", Port: a.Port, Username: "x", TimeoutSec: 1}
	start := time.Now()
	if _, err := d.SSH(ctxT(t), []Target{tg}, "xterm", 80, 24); err == nil || time.Since(start) > 4*time.Second {
		t.Fatal(err, time.Since(start))
	}
	tg.TimeoutSec = 60
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, cancel)
	if _, err := d.SSH(ctx, []Target{tg}, "xterm", 80, 24); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestParseForward(t *testing.T) {
	ok := map[string]Forward{
		"L 8080:web:80":           {'L', "127.0.0.1:8080", "web:80"},
		"l 0.0.0.0:8080:web:80":   {'L', "0.0.0.0:8080", "web:80"},
		"L 8080:[2001:db8::1]:80": {'L', "127.0.0.1:8080", "[2001:db8::1]:80"},
		"D [::1]:1080":            {'D', "[::1]:1080", ""},
		"R 9000:localhost:22":     {'R', "127.0.0.1:9000", "localhost:22"},
	}
	for s, want := range ok {
		if f, err := ParseForward(s); err != nil || f != want {
			t.Errorf("%s: %+v %v", s, f, err)
		}
	}
	for _, s := range []string{"", "L", "L 80", "X 1:a:2", "L 0:a:1", "L 1:a:99999", "D :1080", "D 1 2", "L 8080:[10.0.0.5:443]:80"} {
		if _, err := ParseForward(s); err == nil {
			t.Errorf("accepted %q", s)
		}
	}
}

// startSSHD runs the operating system's real sshd. It accepts the key in
// userKey, and those that are added to the file authorized.
func startSSHD(t *testing.T) (port int, userKey, authorized string, logs *bytes.Buffer, stop func()) {
	t.Helper()
	sshd := "/usr/sbin/sshd"
	if _, err := os.Stat(sshd); err != nil {
		t.Skip("no sshd")
	}
	dir := t.TempDir()
	write := func(name string) (string, ssh.Signer) {
		_, k, _ := ed25519.GenerateKey(rand.Reader)
		b, err := ssh.MarshalPrivateKey(k, "")
		if err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, name)
		os.WriteFile(p, pem.EncodeToMemory(b), 0o600)
		s, _ := ssh.NewSignerFromKey(k)
		return p, s
	}
	hostKey, _ := write("host")
	userKey, us := write("user")
	authorized = filepath.Join(dir, "auth")
	os.WriteFile(authorized, ssh.MarshalAuthorizedKey(us.PublicKey()), 0o600)
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	port = l.Addr().(*net.TCPAddr).Port
	l.Close()
	conf := fmt.Sprintf("Port %d\nListenAddress 127.0.0.1\nHostKey %s\nAuthorizedKeysFile %s\nStrictModes no\nUsePAM no\nPasswordAuthentication no\nPidFile none\n", port, hostKey, authorized)
	os.WriteFile(filepath.Join(dir, "conf"), []byte(conf), 0o600)
	logs = new(bytes.Buffer)
	cmd := exec.Command(sshd, "-D", "-e", "-f", filepath.Join(dir, "conf"))
	cmd.Stderr = logs
	cmd.WaitDelay = time.Second // its children may still have the pipe
	if err := cmd.Start(); err != nil {
		t.Skip(err)
	}
	stopped := false
	stop = func() {
		if !stopped {
			stopped = true
			cmd.Process.Kill()
			cmd.Wait()
		}
	}
	t.Cleanup(stop)
	for i := 0; i < 50; i++ {
		if c, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port)); err == nil {
			c.Close()
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	return port, userKey, authorized, logs, stop
}

func TestOpenSSHServer(t *testing.T) {
	port, userKey, _, logs, stop := startSSHD(t)
	me, _ := user.Current()
	d, _ := dialer(t, yes)
	tg := Target{Host: "127.0.0.1", Port: port, Username: me.Username, TimeoutSec: 5, KeepaliveSec: 1, Profile: &credentials.Profile{KeyPath: userKey, AgentSocket: "none"}}
	c, err := d.SSH(ctxT(t), []Target{tg}, "xterm-256color", 100, 30)
	if err != nil {
		stop()
		t.Fatalf("%v\nsshd: %s", err, logs.String())
	}
	defer c.Close()
	c.Resize(121, 41)
	c.Write([]byte("stty size; echo T=$TERM; exit 7\n"))
	out, _ := io.ReadAll(c)
	if !strings.Contains(string(out), "41 121") || !strings.Contains(string(out), "T=xterm-256color") {
		t.Fatalf("%q", out)
	}
	if w := c.Wait(); w != "exit status 7" {
		t.Fatal(w)
	}
}

// Every kind of key, and an agent that is lent to a real OpenSSH server.
func TestOpenSSHKeysAndForwarding(t *testing.T) {
	port, _, authorized, logs, _ := startSSHD(t)
	me, _ := user.Current()
	dir, err := os.MkdirTemp("", "gt") // a socket's path must be short
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	ring := agent.NewKeyring()
	r2, _ := rsa.GenerateKey(rand.Reader, 2048)
	r3, _ := rsa.GenerateKey(rand.Reader, 3072)
	p256, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	p384, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	p521, _ := ecdsa.GenerateKey(elliptic.P521(), rand.Reader)
	_, ed, _ := ed25519.GenerateKey(rand.Reader)
	for name, k := range map[string]crypto.Signer{"rsa2048": r2, "rsa3072": r3, "ecdsa256": p256, "ecdsa384": p384, "ecdsa521": p521, "ed25519": ed} {
		s, err := ssh.NewSignerFromSigner(k)
		if err != nil {
			t.Fatal(err)
		}
		os.WriteFile(authorized, ssh.MarshalAuthorizedKey(s.PublicKey()), 0o600)
		b, err := ssh.MarshalPrivateKey(k, "")
		if err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(dir, name)
		os.WriteFile(file, pem.EncodeToMemory(b), 0o600)
		only := agent.NewKeyring()
		only.Add(agent.AddedKey{PrivateKey: k})
		ring.Add(agent.AddedKey{PrivateKey: k, Comment: name})
		for how, p := range map[string]*credentials.Profile{"file": {KeyPath: file, AgentSocket: "none"}, "agent": {AgentSocket: serveAgent(t, dir, only)}} {
			d, _ := dialer(t, yes)
			c, err := d.SSH(ctxT(t), []Target{{Host: "127.0.0.1", Port: port, Username: me.Username, TimeoutSec: 5, Profile: p}}, "xterm", 80, 24)
			if err != nil {
				t.Errorf("%s from %s: %v\n%s", name, how, err, logs.String())
				continue
			}
			c.Close()
		}
	}
	// The server can use the agent when it is lent, and only then.
	us, _ := ssh.NewSignerFromSigner(ed)
	os.WriteFile(authorized, ssh.MarshalAuthorizedKey(us.PublicKey()), 0o600)
	sock := serveAgent(t, dir, ring)
	for _, lend := range []bool{true, false} {
		d, _ := dialer(t, yes)
		tg := Target{Host: "127.0.0.1", Port: port, Username: me.Username, TimeoutSec: 5, AgentForwarding: lend, Profile: &credentials.Profile{AgentSocket: sock}}
		c, err := d.SSH(ctxT(t), []Target{tg}, "xterm", 200, 24)
		if err != nil {
			t.Fatal(err, logs.String())
		}
		c.Write([]byte("unset HISTFILE; ssh-add -l; echo S=${SSH_AUTH_SOCK:+some}; exit\n"))
		out, _ := io.ReadAll(c)
		c.Close()
		if got := strings.Contains(string(out), "ecdsa384") && strings.Contains(string(out), "rsa3072"); got != lend {
			t.Errorf("lent %v: %q", lend, out)
		}
	}
}

func serveAgent(t *testing.T, dir string, ring agent.Agent) string {
	t.Helper()
	f, err := os.CreateTemp(dir, "a")
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	os.Remove(f.Name())
	l, err := net.Listen("unix", f.Name())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go agent.ServeAgent(ring, c)
		}
	}()
	return f.Name()
}

// A name from a provider is a secret too: SSH needs it early, but it must not
// be fetched, or written to the audit log, for a server that is not trusted.
func TestUserNameReference(t *testing.T) {
	s := testssh.Start(t, testssh.Options{Password: "s3cret"})
	for _, trust := range []bool{false, true} {
		d, _ := dialer(t, func(Question) Answer { return Answer{OK: trust} })
		v := &countingVault{vault: vault{"op://a/b/user": "admin", "op://a/b/pw": "s3cret"}}
		d.Secrets = v
		var audit strings.Builder
		d.Audit = func(kind, detail string) { audit.WriteString(kind + " " + detail + "\n") }
		tg := target(s, &credentials.Profile{UsernameRef: "op://a/b/user", PasswordRef: "op://a/b/pw"})
		tg.Username = ""
		c, err := d.SSH(ctxT(t), []Target{tg}, "xterm", 80, 24)
		if !trust {
			if !errors.Is(err, errHostKey) || v.n != 0 {
				t.Fatalf("error %v, %d secrets fetched", err, v.n)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		c.Close()
		if !strings.Contains(audit.String(), "ssh.connected") || strings.Contains(audit.String(), "admin") {
			t.Fatalf("audit: %s", audit.String())
		}
	}
}

type countingVault struct {
	vault
	n int
}

func (c *countingVault) Resolve(ctx context.Context, ref string) (*credentials.Secret, error) {
	c.n++
	return c.vault.Resolve(ctx, ref)
}

func TestHostNameCaseDoesNotHideChangedKey(t *testing.T) {
	for in, want := range map[string]string{"SW1.Example": "sw1.example:22", "FE80::1%En0": "[fe80::1%En0]:22"} {
		if got := (&Target{Host: in, Port: 22}).addr(); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
}

func TestOneTimeCodePrompts(t *testing.T) {
	for q, want := range map[string]bool{
		"One-time password (OATH) for `admin': ": true, "Verification code: ": true, "Enter token:": true, "Code: ": true, "OTP": true, "Passcode or option (1-3): ": true,
		"Enter discount code": false, "Password: ": false, "Country code": false, "Photopass: ": false,
	} {
		if otpPrompt.MatchString(q) != want {
			t.Errorf("%q: want %v", q, want)
		}
	}
}

func TestRSAKeysDoNotSignWithSHA1(t *testing.T) {
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	s, _ := ssh.NewSignerFromKey(k)
	m, ok := withoutSHA1(s).(ssh.MultiAlgorithmSigner)
	if !ok || slices.Contains(m.Algorithms(), ssh.KeyAlgoRSA) {
		t.Fatal("ssh-rsa is still offered")
	}
	// An agent may have the certificate as a key of its own.
	c := &ssh.Certificate{Key: s.PublicKey(), CertType: ssh.UserCert, ValidPrincipals: []string{"admin"}, ValidBefore: ssh.CertTimeInfinity}
	if err := c.SignCert(rand.Reader, testssh.NewKey(t)); err != nil {
		t.Fatal(err)
	}
	cs, err := ssh.NewCertSigner(c, struct{ ssh.AlgorithmSigner }{s.(ssh.AlgorithmSigner)})
	if err != nil {
		t.Fatal(err)
	}
	m, ok = withoutSHA1(cs).(ssh.MultiAlgorithmSigner)
	if !ok || slices.Contains(m.Algorithms(), ssh.KeyAlgoRSA) {
		t.Fatal("ssh-rsa is still offered with a certificate")
	}
}

// within fails the test when f takes longer than limit.
func within(t *testing.T, limit time.Duration, what string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { f(); close(done) }()
	select {
	case <-done:
	case <-time.After(limit):
		t.Fatal(what + " hangs")
	}
}

func TestServerThatNeverOpensTerminal(t *testing.T) {
	s := testssh.Start(t, testssh.Options{Password: "s3cret", Mute: true})
	d, _ := dialer(t, yes)
	tg := target(s, &credentials.Profile{PasswordRef: "op://a/b/pw"})
	ctx, cancel := context.WithCancel(ctxT(t))
	time.AfterFunc(300*time.Millisecond, cancel)
	within(t, 3*time.Second, "cancel", func() {
		if _, err := d.SSH(ctx, []Target{tg}, "xterm", 80, 24); !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
	})
	tg.TimeoutSec = 1
	within(t, 4*time.Second, "timeout", func() {
		if _, err := d.SSH(ctxT(t), []Target{tg}, "xterm", 80, 24); !errors.Is(err, errTimeout) {
			t.Error(err)
		}
	})
}

func TestServerThatNeverAnswersLogin(t *testing.T) {
	old := authLimit
	authLimit = 500 * time.Millisecond
	defer func() { authLimit = old }()
	stuck := make(chan struct{})
	defer close(stuck)
	s := testssh.Start(t, testssh.Options{Config: func(c *ssh.ServerConfig) {
		c.PasswordCallback = func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) { <-stuck; return nil, errors.New("no") }
	}})
	d, _ := dialer(t, yes)
	tg := target(s, &credentials.Profile{PasswordRef: "op://a/b/pw"})
	tg.TimeoutSec = 1
	within(t, 4*time.Second, "login", func() {
		if _, err := d.SSH(ctxT(t), []Target{tg}, "xterm", 80, 24); !errors.Is(err, errTimeout) {
			t.Error(err)
		}
	})
}

func TestCancelledPromptAsksOnlyOnce(t *testing.T) {
	s := testssh.Start(t, testssh.Options{Password: "s3cret", Interactive: map[string]string{"Password: ": "s3cret"}})
	n := 0
	d, _ := dialer(t, func(q Question) Answer {
		if q.Kind == "auth" {
			n++
			return Answer{}
		}
		return Answer{OK: true}
	})
	if _, err := d.SSH(ctxT(t), []Target{target(s, &credentials.Profile{})}, "xterm", 80, 24); !errors.Is(err, errCancelled) || n != 1 {
		t.Fatalf("error %v after %d prompts", err, n)
	}
}

// proxy relays to addr until frozen, then reads nothing; cut drops the link.
func proxy(t *testing.T, addr string) (tg *net.TCPAddr, freeze *atomic.Bool, cut func()) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	freeze = new(atomic.Bool)
	conns := make(chan net.Conn, 1)
	go func() {
		in, err := ln.Accept()
		if err != nil {
			return
		}
		conns <- in
		out, err := net.Dial("tcp", addr)
		if err != nil {
			return
		}
		go io.Copy(in, out)
		b := make([]byte, 4096)
		for !freeze.Load() {
			n, err := in.Read(b)
			if err != nil {
				return
			}
			out.Write(b[:n])
		}
	}()
	t.Cleanup(func() { ln.Close() })
	return ln.Addr().(*net.TCPAddr), freeze, func() { c := (<-conns).(*net.TCPConn); c.SetLinger(0); c.Close() }
}

func TestCloseOnStalledNetwork(t *testing.T) {
	s := testssh.Start(t, testssh.Options{Password: "s3cret"})
	a, freeze, _ := proxy(t, s.Addr)
	d, _ := dialer(t, yes)
	tg := target(s, &credentials.Profile{PasswordRef: "op://a/b/pw"})
	tg.Port = a.Port
	c, err := d.SSH(ctxT(t), []Target{tg}, "xterm", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	freeze.Store(true)
	go c.Write(make([]byte, 16<<20))
	time.Sleep(500 * time.Millisecond)
	within(t, 2*time.Second, "Close", func() { c.Close() })
}

func TestReasonForDisconnect(t *testing.T) {
	s := testssh.Start(t, testssh.Options{Password: "s3cret"})
	for _, want := range []string{"closed by the remote host", "connection lost"} {
		a, _, cut := proxy(t, s.Addr)
		d, _ := dialer(t, yes)
		tg := target(s, &credentials.Profile{PasswordRef: "op://a/b/pw"})
		tg.Port = a.Port
		c, err := d.SSH(ctxT(t), []Target{tg}, "xterm", 80, 24)
		if err != nil {
			t.Fatal(err)
		}
		expect(t, c, "sim# ")
		if want == "connection lost" {
			cut()
		} else {
			c.Write([]byte("hangup\r"))
		}
		io.Copy(io.Discard, c)
		if got := c.Wait(); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
		c.Close()
	}
}

func TestOnlyAnUnreachableHostIsTriedAgain(t *testing.T) {
	try := func(tg Target, a func(Question) Answer) error {
		d, _ := dialer(t, a)
		_, err := d.SSH(ctxT(t), []Target{tg}, "xterm", 80, 24)
		if err == nil {
			t.Fatal("connected")
		}
		return err
	}
	p := &credentials.Profile{PasswordRef: "op://a/b/pw"}
	s := testssh.Start(t, testssh.Options{Password: "s3cret"})
	tg := target(s, p)
	if err := try(tg, func(Question) Answer { return Answer{} }); Unreachable(err) {
		t.Errorf("refused host key: %v", err)
	}
	s.Stop()
	if err := try(tg, yes); !Unreachable(err) {
		t.Errorf("refused connection: %v", err)
	}
	// Hangs up before the host key, and in the middle of the login.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	early := tg
	early.Port = l.Addr().(*net.TCPAddr).Port
	if err := try(early, yes); !Unreachable(err) {
		t.Errorf("hangs up at once: %v", err)
	}
	// A proxy command may itself have been refused a login.
	if sh, err := exec.LookPath("false"); err == nil {
		cmd := tg
		cmd.ProxyCommand = sh
		if err := try(cmd, yes); Unreachable(err) {
			t.Errorf("proxy command: %v", err)
		}
	}
	var asked atomic.Int32
	drop := testssh.Start(t, testssh.Options{Config: func(c *ssh.ServerConfig) {
		c.MaxAuthTries = 1
		c.PasswordCallback = func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) {
			asked.Add(1)
			return nil, errors.New("no")
		}
	}})
	if err := try(target(drop, p), yes); asked.Load() == 0 || Unreachable(err) {
		t.Errorf("refused login (%d): %v", asked.Load(), err)
	}
}

type cancelledVault struct{}

func (cancelledVault) Resolve(context.Context, string) (*credentials.Secret, error) {
	return nil, credentials.ErrCancelled
}

// Whoever does not want to open the password manager is not asked for the
// password instead.
func TestCancelledUnlockAsksNoMore(t *testing.T) {
	s := testssh.Start(t, testssh.Options{Password: "s3cret", Interactive: map[string]string{"Password: ": "s3cret"}})
	n := 0
	d, _ := dialer(t, func(q Question) Answer {
		if q.Kind == "auth" {
			n++
		}
		return yes(q)
	})
	d.Secrets = cancelledVault{}
	if _, err := d.SSH(ctxT(t), []Target{target(s, &credentials.Profile{Username: "admin", PasswordRef: "op://a/b/pw"})}, "xterm", 80, 24); !errors.Is(err, errCancelled) || n != 0 {
		t.Error(err, n)
	}
}

// Two terminals ask about different keys of one server. The answer in the
// second must not replace the key of the first without the warning.
func TestHostKeyRecordedMeanwhile(t *testing.T) {
	first, second := testssh.NewKey(t).PublicKey(), testssh.NewKey(t).PublicKey()
	var d *Dialer
	d, u := dialer(t, func(q Question) Answer {
		if q.Kind == "hostkey" {
			if err := d.HostKeys.Trust("sw1:22", first); err != nil {
				t.Error(err)
			}
		}
		return Answer{OK: true} // and no name typed
	})
	w := &watchdog{timer: time.NewTimer(time.Hour), limit: time.Hour}
	if err := d.verify(ctxT(t), "sw1:22", second, w, nil); !errors.Is(err, errHostKey) {
		t.Fatal(err)
	}
	if len(u.asked) != 2 || u.asked[1].Kind != "hostkey-changed" || len(u.asked[1].Recorded) != 1 {
		t.Fatalf("%+v", u.asked)
	}
	if v, _, err := d.HostKeys.Check("sw1:22", first); v != security.Trusted || err != nil {
		t.Fatal(v, err)
	}
}
