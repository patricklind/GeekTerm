package connection

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/credentials"
	"github.com/geekterm/geekterm/internal/security"
	"github.com/geekterm/geekterm/internal/testssh"
	"golang.org/x/crypto/ssh"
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
	var got bytes.Buffer
	done := make(chan error, 1)
	go func() {
		b := make([]byte, 4096)
		for !strings.Contains(got.String(), want) {
			n, err := r.Read(b)
			got.Write(b[:n])
			if err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	select {
	case err := <-done:
		if err != nil && !strings.Contains(got.String(), want) {
			t.Fatalf("waiting for %q: %v; got %q", want, err, got.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("timeout waiting for %q", want)
	}
	return got.String()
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
	c.Write([]byte("size\r"))
	expect(t, c, "132x50")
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
	d, u := dialer(t, func(q Question) Answer { return Answer{true, []string{"other"}} })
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
	reply = func(q Question) Answer { return Answer{true, []string{s.Addr}} }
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
	if err == nil || !strings.Contains(err.Error(), "legacy algorithms can be allowed") {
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
	lp, dp := free(), free()
	p := &credentials.Profile{PasswordRef: "op://a/b/pw"}
	tg := target(s, p)
	tg.Forwards = []string{"L " + lp + ":" + echo.Addr().String(), "D " + dp}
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
	for _, s := range []string{"", "L", "L 80", "X 1:a:2", "L 0:a:1", "L 1:a:99999", "D :1080", "D 1 2"} {
		if _, err := ParseForward(s); err == nil {
			t.Errorf("accepted %q", s)
		}
	}
}

// TestOpenSSHServer runs against the operating system's real sshd.
func TestOpenSSHServer(t *testing.T) {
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
	os.WriteFile(filepath.Join(dir, "auth"), ssh.MarshalAuthorizedKey(us.PublicKey()), 0o600)
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	conf := fmt.Sprintf("Port %d\nListenAddress 127.0.0.1\nHostKey %s\nAuthorizedKeysFile %s\nStrictModes no\nUsePAM no\nPasswordAuthentication no\nPidFile none\n", port, hostKey, filepath.Join(dir, "auth"))
	os.WriteFile(filepath.Join(dir, "conf"), []byte(conf), 0o600)
	var logs bytes.Buffer
	cmd := exec.Command(sshd, "-D", "-e", "-f", filepath.Join(dir, "conf"))
	cmd.Stderr = &logs
	if err := cmd.Start(); err != nil {
		t.Skip(err)
	}
	stopped := false
	stop := func() {
		if !stopped {
			stopped = true
			cmd.Process.Kill()
			cmd.Wait()
		}
	}
	defer stop()
	for i := 0; i < 50; i++ {
		if c, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port)); err == nil {
			c.Close()
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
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

func TestLocalShell(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip()
	}
	t.Setenv("SHELL", "/bin/sh")
	c, err := Local("xterm-256color", 91, 33)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.Write([]byte("stty size; exit 4\n"))
	expect(t, c, "33 91")
	io.Copy(io.Discard, c)
	if w := c.Wait(); w != "exit status 4" {
		t.Fatal(w)
	}
}
