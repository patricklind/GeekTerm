//go:build !windows

package connection

import (
	"crypto/ed25519"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/geekterm/geekterm/internal/credentials"
	"github.com/geekterm/geekterm/internal/testssh"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

// A server hangs up after some refused keys. The password must still get its
// turn, and only once.
func TestAgentFullOfKeys(t *testing.T) {
	ring := agent.NewKeyring()
	for range 20 {
		_, k, _ := ed25519.GenerateKey(nil)
		ring.Add(agent.AddedKey{PrivateKey: k})
	}
	dir, err := os.MkdirTemp("", "gt") // a socket's path must be short
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	sock := filepath.Join(dir, "a")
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
			go agent.ServeAgent(ring, c)
		}
	}()
	s := testssh.Start(t, testssh.Options{Password: "s3cret", Config: func(c *ssh.ServerConfig) {
		c.PublicKeyCallback = func(ssh.ConnMetadata, ssh.PublicKey) (*ssh.Permissions, error) { return nil, os.ErrPermission }
	}})
	d, u := dialer(t, yes)
	p := &credentials.Profile{PasswordRef: "op://a/b/pw", AgentSocket: sock}
	c, err := d.SSH(ctxT(t), []Target{target(s, p)}, "xterm", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if len(u.asked) != 1 {
		t.Errorf("%+v", u.asked)
	}
	// A refused password is never sent again by itself.
	d, u = dialer(t, func(q Question) Answer { return Answer{OK: q.Kind == "hostkey"} })
	_, err = d.SSH(ctxT(t), []Target{target(s, &credentials.Profile{PasswordRef: "op://a/b/otp", AgentSocket: sock})}, "xterm", 80, 24)
	if err == nil || strings.Contains(err.Error(), "too many") || len(u.asked) != 2 {
		t.Errorf("%v %+v %q", err, u.asked, u.notices)
	}
}
