//go:build !windows

package connection

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/credentials"
	"github.com/geekterm/geekterm/internal/testssh"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

// slowAgent waits before it lists its keys or signs, for ever if the wait is
// negative. reached gets a value when it begins to wait.
type slowAgent struct {
	agent.Agent
	list, sign time.Duration
	reached    chan bool
}

func (s slowAgent) wait(d time.Duration) {
	if d != 0 {
		select {
		case s.reached <- true:
		default:
		}
	}
	time.Sleep(d)
	if d < 0 {
		select {}
	}
}

func (s slowAgent) List() ([]*agent.Key, error) { s.wait(s.list); return s.Agent.List() }
func (s slowAgent) Sign(k ssh.PublicKey, b []byte) (*ssh.Signature, error) {
	s.wait(s.sign)
	return s.Agent.Sign(k, b)
}

func serveSlowly(t *testing.T, list, sign time.Duration) (sock string, key ssh.PublicKey, reached chan bool, gone chan bool) {
	dir, err := os.MkdirTemp("/tmp", "gt") // a socket path must be short
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	ring := agent.NewKeyring()
	_, k, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if err := ring.Add(agent.AddedKey{PrivateKey: k}); err != nil {
		t.Fatal(err)
	}
	if key, err = ssh.NewPublicKey(k.Public()); err != nil {
		t.Fatal(err)
	}
	reached, gone = make(chan bool, 1), make(chan bool, 8)
	sock = filepath.Join(dir, "a")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			// The end of the connection is seen also while the agent hangs.
			r, w := io.Pipe()
			go func() { io.Copy(w, c); w.Close(); gone <- true }()
			go agent.ServeAgent(slowAgent{ring, list, sign, reached}, struct {
				io.Reader
				io.Writer
			}{r, c})
		}
	}()
	return sock, key, reached, gone
}

// The agent is locked, and nobody opens it. Both the time limit and Cancel must
// end the login, also when a jump host is in between.
func TestAgentThatDoesNotAnswer(t *testing.T) {
	old := authLimit
	defer func() { authLimit = old }()
	for _, what := range []string{"list", "sign", "chosen"} {
		for _, end := range []string{"timeout", "cancel", "timeout behind a jump host"} {
			t.Run(what+" "+end, func(t *testing.T) {
				list, sign := time.Duration(-1), time.Duration(0)
				if what == "sign" {
					list, sign = 0, -1
				}
				authLimit = 300 * time.Millisecond
				if end == "cancel" {
					authLimit = time.Hour
				}
				sock, key, reached, gone := serveSlowly(t, list, sign)
				s := testssh.Start(t, testssh.Options{Password: "s3cret", Authorized: key})
				d, u := dialer(t, yes)
				tg := target(s, &credentials.Profile{AgentSocket: sock})
				tg.TimeoutSec = 1
				if what == "chosen" {
					t.Setenv("SSH_AUTH_SOCK", sock)
					tg.Key = "agent:system:" + ssh.FingerprintSHA256(key)
				}
				hops := []Target{tg}
				if strings.Contains(end, "jump") {
					jump := testssh.Start(t, testssh.Options{Password: "s3cret"})
					hops = []Target{target(jump, &credentials.Profile{PasswordRef: "op://a/b/pw"}), tg}
				}
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				done := make(chan error, 1)
				go func() { _, err := d.SSH(ctx, hops, "xterm", 80, 24); done <- err }()
				select {
				case <-reached:
				case err := <-done:
					t.Fatal("the agent was not asked", err)
				}
				want := errAgent
				if end == "cancel" {
					cancel()
					want = context.Canceled
				}
				select {
				case err := <-done:
					if !errors.Is(err, want) || Unreachable(err) {
						t.Error(err)
					}
				case <-time.After(5 * time.Second):
					t.Fatal("the login still waits")
				}
				select {
				case <-gone:
				case <-time.After(5 * time.Second):
					t.Error("the connection to the agent is still open")
				}
				u.mu.Lock()
				defer u.mu.Unlock()
				for _, q := range u.asked {
					if q.Kind == "auth" {
						t.Errorf("asked for a password afterwards: %+v", q)
					}
				}
				if n := strings.Join(u.notices, "\n"); strings.Contains(n, "closed network") {
					t.Error(n)
				}
			})
		}
	}
}

// Unlocking the agent and approving the key each get the whole time.
func TestAgentThatTakesItsTime(t *testing.T) {
	old := authLimit
	defer func() { authLimit = old }()
	authLimit = 2 * time.Second
	sock, key, _, _ := serveSlowly(t, 1300*time.Millisecond, 1300*time.Millisecond)
	s := testssh.Start(t, testssh.Options{Authorized: key})
	d, _ := dialer(t, yes)
	tg := target(s, &credentials.Profile{AgentSocket: sock})
	tg.TimeoutSec = 1
	c, err := d.SSH(ctxT(t), []Target{tg}, "xterm", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
}

// The approval takes most of the time, and the server then needs a moment.
func TestServerIsSlowAfterTheApproval(t *testing.T) {
	old := authLimit
	defer func() { authLimit = old }()
	authLimit = 2 * time.Second
	sock, key, _, _ := serveSlowly(t, 0, 1500*time.Millisecond)
	s := testssh.Start(t, testssh.Options{Authorized: key, Config: func(c *ssh.ServerConfig) {
		c.AuthLogCallback = func(_ ssh.ConnMetadata, method string, err error) {
			if method == "publickey" && err == nil {
				time.Sleep(time.Second)
			}
		}
	}})
	d, _ := dialer(t, yes)
	tg := target(s, &credentials.Profile{AgentSocket: sock})
	tg.TimeoutSec = 1
	c, err := d.SSH(ctxT(t), []Target{tg}, "xterm", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
}
