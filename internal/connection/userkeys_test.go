//go:build !windows

package connection

import (
	"bytes"
	"crypto/ed25519"
	"encoding/pem"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/credentials"
	"github.com/geekterm/geekterm/internal/testssh"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

type homeKeys struct {
	t    *testing.T
	dir  string
	sock string
	pubs []ssh.PublicKey // in the agent
}

// home makes a home folder, and an agent with n keys that only a
// configuration can lead to.
func home(t *testing.T, n int) *homeKeys {
	dir, err := os.MkdirTemp("", "gt") // a socket's path must be short
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	t.Setenv("HOME", dir)
	t.Setenv("SSH_AUTH_SOCK", "")
	h := &homeKeys{t: t, dir: dir, sock: filepath.Join(dir, "a")}
	os.Mkdir(filepath.Join(dir, ".ssh"), 0o700)
	ring := agent.NewKeyring()
	for range n {
		_, k, _ := ed25519.GenerateKey(nil)
		ring.Add(agent.AddedKey{PrivateKey: k})
		p, _ := ssh.NewPublicKey(k.Public())
		h.pubs = append(h.pubs, p)
	}
	l, err := net.Listen("unix", h.sock)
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
	return h
}

func (h *homeKeys) write(name, text string) {
	if err := os.WriteFile(filepath.Join(h.dir, ".ssh", name), []byte(text), 0o600); err != nil {
		h.t.Fatal(err)
	}
}

// key writes a private key file, locked if there is a passphrase.
func (h *homeKeys) key(name, pass string) ssh.PublicKey {
	_, k, _ := ed25519.GenerateKey(nil)
	b, err := ssh.MarshalPrivateKey(k, "")
	if pass != "" {
		b, err = ssh.MarshalPrivateKeyWithPassphrase(k, "", []byte(pass))
	}
	if err != nil {
		h.t.Fatal(err)
	}
	h.write(name, string(pem.EncodeToMemory(b)))
	p, _ := ssh.NewPublicKey(k.Public())
	return p
}

// server that takes one key or a password.
func (h *homeKeys) server(good ssh.PublicKey, seen *[]string) *testssh.Server {
	return testssh.Start(h.t, testssh.Options{Password: "s3cret", Config: func(c *ssh.ServerConfig) {
		c.PublicKeyCallback = func(_ ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
			if good != nil && bytes.Equal(k.Marshal(), good.Marshal()) {
				return nil, nil
			}
			*seen = append(*seen, string(k.Marshal()))
			return nil, os.ErrPermission
		}
	}})
}

// login returns what the user was asked for after the host key.
func (h *homeKeys) login(s *testssh.Server, p *credentials.Profile, answer func(Question) Answer) (texts, notices []string, err error) {
	d, u := dialer(h.t, func(q Question) Answer {
		if q.Kind != "auth" {
			return Answer{OK: true}
		}
		texts = append(texts, q.Text)
		return answer(q)
	})
	d.NoDefaultKeys, d.Memory = false, nil
	tg := Target{Host: s.Host, Port: s.Port, Username: "admin", Profile: p, TimeoutSec: 5}
	c, err := d.SSH(ctxT(h.t), []Target{tg}, "xterm", 80, 24)
	if err == nil {
		c.Close()
	}
	return texts, u.notices, err
}

func reply(v string) func(Question) Answer {
	return func(Question) Answer { return Answer{OK: true, Values: []string{v}} }
}

func said(notices []string, part string) bool {
	return strings.Contains(strings.Join(notices, "\n"), part)
}

// The agent is only known from ~/.ssh/config, as when a password manager has
// the keys and the program was started from the desktop.
func TestAgentOfTheConfiguration(t *testing.T) {
	h := home(t, 20)
	h.write("config", "Host *\n  IdentityAgent \""+h.sock+"\"\n")
	for _, p := range []*credentials.Profile{nil, {AgentSocket: "system", PasswordRef: "op://a/b/pw"}} {
		var seen []string
		// The key is found though this server hangs up after twelve.
		texts, notices, err := h.login(h.server(h.pubs[15], &seen), p, reply("s3cret"))
		if err != nil || len(texts) != 0 || !said(notices, "next ones") {
			t.Fatalf("%v, asked %q, told %q", err, texts, notices)
		}
	}
	// A profile without an agent keeps it so.
	var seen []string
	if texts, _, err := h.login(h.server(h.pubs[0], &seen), &credentials.Profile{AgentSocket: "none"}, reply("s3cret")); err != nil || len(texts) != 1 {
		t.Errorf("%v %q", err, texts)
	}
}

func TestConfigurationNamesTheKey(t *testing.T) {
	h := home(t, 11)
	h.write("mine.pub", string(ssh.MarshalAuthorizedKey(h.pubs[9])))
	h.write("config", "Host 127.0.0.1\n  IdentityFile ~/.ssh/mine.pub\n  IdentitiesOnly yes\nHost *\n  IdentityAgent "+h.sock+"\n")
	var seen []string
	texts, _, err := h.login(h.server(h.pubs[9], &seen), nil, reply("s3cret"))
	if err != nil || len(texts) != 0 || len(seen) != 0 {
		t.Errorf("%v, asked %q, %d other keys were shown", err, texts, len(seen))
	}
	// Nothing else is offered to a server that refuses it.
	texts, notices, err := h.login(h.server(nil, &seen), nil, reply("s3cret"))
	if err != nil || len(texts) != 1 || len(seen) != 1 || !said(notices, "did not accept the SSH key") {
		t.Errorf("%v %q %d %q", err, texts, len(seen), notices)
	}
}

func TestPasswordOnlyAfterAllKeys(t *testing.T) {
	h := home(t, 11)
	h.write("config", "IdentityAgent "+h.sock+"\n")
	var seen []string
	texts, notices, err := h.login(h.server(nil, &seen), nil, reply("s3cret"))
	distinct := map[string]bool{}
	for _, k := range seen {
		distinct[k] = true
	}
	if err != nil || len(texts) != 1 || len(distinct) != 11 || !said(notices, "none of the 11 SSH keys") {
		t.Errorf("%v, asked %q, %d keys, told %q", err, texts, len(distinct), notices)
	}
}

func TestLockedKeyFile(t *testing.T) {
	h := home(t, 0)
	good := h.key("id_ed25519", "open sesame")
	var seen []string
	s := h.server(good, &seen)
	n := 0
	texts, _, err := h.login(s, nil, func(q Question) Answer {
		if n++; n == 1 {
			return Answer{OK: true, Values: []string{"wrong"}}
		}
		return Answer{OK: true, Values: []string{"open sesame"}}
	})
	if err != nil || len(texts) != 2 || !strings.HasPrefix(texts[0], "Passphrase for") || !strings.HasPrefix(texts[1], "That passphrase") {
		t.Errorf("%v %q", err, texts)
	}
	// Whoever does not know the passphrase still gets to the password.
	texts, _, err = h.login(s, nil, func(q Question) Answer {
		return Answer{OK: q.Text == "Password", Values: []string{"s3cret"}}
	})
	if err != nil || len(texts) != 2 || texts[1] != "Password" {
		t.Errorf("%v %q", err, texts)
	}
	// It is not asked for when the server does not want the key.
	texts, _, err = h.login(h.server(nil, &seen), nil, reply("s3cret"))
	if err != nil || len(texts) != 1 || texts[0] != "Password" {
		t.Errorf("%v %q", err, texts)
	}
}

func TestNoKeysAtAll(t *testing.T) {
	h := home(t, 0)
	var seen []string
	if _, notices, err := h.login(h.server(nil, &seen), nil, reply("s3cret")); err != nil || !said(notices, "No SSH key was found") {
		t.Errorf("%v %q", err, notices)
	}
	s := testssh.Start(t, testssh.Options{Password: "s3cret"})
	if _, notices, err := h.login(s, nil, reply("s3cret")); err != nil || !said(notices, "does not take SSH keys") {
		t.Errorf("%v %q", err, notices)
	}
}

// OpenSSH hangs up after six to twelve keys, depending on its version, and the
// right one comes later. The first of these places is in the second round of
// a server of the strict kind, the other in that of the patient kind.
func TestOpenSSHServerAndAgentFullOfKeys(t *testing.T) {
	port, _, authorized, logs, stop := startSSHD(t)
	h := home(t, 20)
	h.write("config", "IdentityAgent "+h.sock+"\n")
	me, _ := user.Current()
	for _, at := range []int{7, 14} {
		if err := os.WriteFile(authorized, ssh.MarshalAuthorizedKey(h.pubs[at]), 0o600); err != nil {
			t.Fatal(err)
		}
		d, u := dialer(t, yes)
		d.NoDefaultKeys = false
		c, err := d.SSH(ctxT(t), []Target{{Host: "127.0.0.1", Port: port, Username: me.Username, TimeoutSec: 5}}, "xterm", 80, 24)
		if err != nil {
			stop()
			t.Fatalf("key %d: %v, told %q\nsshd: %s", at, err, u.notices, logs)
		}
		c.Close()
		if said(u.notices, "next ones") {
			return
		}
	}
	stop()
	t.Errorf("the server never hung up\nsshd: %s", logs)
}

func passwords(h *homeKeys, good ssh.PublicKey, got *int) *testssh.Server {
	return testssh.Start(h.t, testssh.Options{Config: func(c *ssh.ServerConfig) {
		c.PasswordCallback = func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) { *got++; return nil, os.ErrPermission }
		c.PublicKeyCallback = func(_ ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
			if bytes.Equal(k.Marshal(), good.Marshal()) {
				return nil, nil
			}
			return nil, os.ErrPermission
		}
	}})
}

// Saying no to a passphrase must not make the password go out twice, nor the
// question for it come twice.
func TestPasswordOnceAfterADeclinedPassphrase(t *testing.T) {
	h := home(t, 0)
	good, got := h.key("id_ed25519", "open"), 0
	no := func(Question) Answer { return Answer{} }
	s := passwords(h, good, &got)
	if texts, _, err := h.login(s, nil, no); err == nil || len(texts) != 2 || texts[1] != "Password" {
		t.Errorf("%v, asked %q", err, texts)
	}
	if _, _, err := h.login(s, &credentials.Profile{PasswordRef: "op://a/b/pw"}, no); err == nil || got != 1 {
		t.Errorf("%v, the stored password was sent %d times", err, got)
	}
}

// Servers hang up in different ways: with a word or without, and before or
// after they have looked at the last key.
func TestHangUps(t *testing.T) {
	h := home(t, 20)
	h.write("config", "IdentityAgent "+h.sock+"\n")
	for _, silent := range []bool{false, true} {
		for _, at := range []int{8, 9, 15} {
			var mu sync.Mutex // each connection has a goroutine of its own
			n := map[string]int{}
			s := testssh.Start(t, testssh.Options{Password: "s3cret", Config: func(c *ssh.ServerConfig) {
				c.MaxAuthTries = 5
				if silent {
					c.MaxAuthTries = -1
				}
				c.PublicKeyCallback = func(m ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
					mu.Lock()
					defer mu.Unlock()
					id := m.RemoteAddr().String()
					if n[id]++; n[id] == 10 {
						if silent {
							m.(interface{ Close() error }).Close()
						}
						return nil, os.ErrPermission
					}
					if bytes.Equal(k.Marshal(), h.pubs[at].Marshal()) {
						return nil, nil
					}
					return nil, os.ErrPermission
				}
			}})
			if texts, notices, err := h.login(s, nil, reply("s3cret")); err != nil || len(texts) != 0 {
				t.Errorf("silent %v, key %d: %v, asked %q, %q", silent, at, err, texts, notices)
			}
		}
	}
}

// The clock of the first connection must not close the route of the second.
func TestSlowPasswordBehindAJumpHost(t *testing.T) {
	old := authLimit
	authLimit = time.Second
	defer func() { authLimit = old }()
	h := home(t, 20)
	h.write("config", "Host 127.0.0.1\n IdentityAgent "+h.sock+"\n")
	var seen []string
	s, j := h.server(nil, &seen), testssh.Start(t, testssh.Options{Password: "s3cret"})
	d, u := dialer(t, func(q Question) Answer {
		if q.Kind != "auth" {
			return Answer{OK: true}
		}
		time.Sleep(2 * time.Second)
		return Answer{OK: true, Values: []string{"s3cret"}}
	})
	d.NoDefaultKeys = false
	c, err := d.SSH(ctxT(t), []Target{
		{Host: j.Host, Port: j.Port, Username: "admin", TimeoutSec: 1, Profile: &credentials.Profile{PasswordRef: "op://a/b/pw", AgentSocket: "none"}},
		{Host: s.Host, Port: s.Port, Username: "admin", TimeoutSec: 1},
	}, "xterm", 80, 24)
	if err != nil {
		t.Fatalf("%v %q", err, u.notices)
	}
	c.Close()
}

type denying struct{ agent.ExtendedAgent }

func (denying) Sign(ssh.PublicKey, []byte) (*ssh.Signature, error) { return nil, os.ErrPermission }
func (denying) SignWithFlags(ssh.PublicKey, []byte, agent.SignatureFlags) (*ssh.Signature, error) {
	return nil, os.ErrPermission
}

// When the user says no in the password manager, that is what is told, and no
// other keys are tried instead.
func TestAgentThatDoesNotSign(t *testing.T) {
	h := home(t, 3)
	sock := filepath.Join(h.dir, "b")
	l, err := net.Listen("unix", sock)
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
			if up, err := net.Dial("unix", h.sock); err == nil {
				go agent.ServeAgent(denying{agent.NewClient(up)}, c)
			}
		}
	}()
	h.write("config", "IdentityAgent "+sock+"\n")
	for _, password := range []bool{true, false} {
		conns := map[string]bool{}
		s := testssh.Start(t, testssh.Options{Config: func(c *ssh.ServerConfig) {
			if password {
				c.PasswordCallback = func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) { return nil, nil }
			}
			c.PublicKeyCallback = func(m ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
				conns[m.RemoteAddr().String()] = true
				if bytes.Equal(k.Marshal(), h.pubs[0].Marshal()) {
					return nil, nil
				}
				return nil, os.ErrPermission
			}
		}})
		_, notices, err := h.login(s, nil, reply("x"))
		if (err == nil) != password || !said(notices, "could not be used") || said(notices, "too many") || len(conns) != 1 {
			t.Errorf("password %v: %v, %q, %d connections", password, err, notices, len(conns))
		}
	}
}

// A key that the server has refused is not opened again on the next connection.
func TestProfileKeyIsOpenedOnce(t *testing.T) {
	h := home(t, 40)
	h.key("prof", "open")
	h.write("config", "IdentityAgent "+h.sock+"\n")
	var seen []string
	texts, _, err := h.login(h.server(nil, &seen), &credentials.Profile{KeyPath: filepath.Join(h.dir, ".ssh", "prof")}, func(q Question) Answer {
		if q.Text == "Password" {
			return Answer{OK: true, Values: []string{"s3cret"}}
		}
		return Answer{OK: true, Values: []string{"open"}}
	})
	if err != nil || len(texts) != 2 {
		t.Errorf("%v, asked %q", err, texts)
	}
}

// The agent that a profile names counts more than ~/.ssh/config.
func TestAgentOfTheProfile(t *testing.T) {
	h := home(t, 3)
	var seen []string
	for _, line := range []string{"IdentitiesOnly yes", "PubkeyAuthentication no"} {
		h.write("config", "Host *\n "+line+"\n")
		s := h.server(h.pubs[0], &seen)
		if texts, notices, err := h.login(s, &credentials.Profile{AgentSocket: h.sock}, reply("s3cret")); err != nil || len(texts) != 0 {
			t.Errorf("%s: %v, asked %q, %q", line, err, texts, notices)
		}
		if texts, _, err := h.login(s, &credentials.Profile{AgentSocket: "none"}, reply("s3cret")); err != nil || len(texts) != 1 {
			t.Errorf("%s: no agent: %v, asked %q", line, err, texts)
		}
	}
}
