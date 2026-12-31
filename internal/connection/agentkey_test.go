//go:build !windows

package connection

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/geekterm/geekterm/internal/credentials"
	"github.com/geekterm/geekterm/internal/keys"
	"github.com/geekterm/geekterm/internal/testssh"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

// A session's own key is the only one that a server hears of.
func TestKeyOfTheSession(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "gt") // a socket path must be short
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	ring, sock := agent.NewKeyring(), filepath.Join(dir, "a")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go agent.ServeAgent(ring, c)
		}
	}()
	t.Setenv("SSH_AUTH_SOCK", sock)
	print := func(k ssh.PublicKey) string { return ssh.FingerprintSHA256(k) }
	var agentKeys []string
	for i := range 8 {
		k, _ := keys.Generate("ed25519")
		if err := AddToAgent(t.Context(), "system", k, nil, "key "+string(rune('a'+i)), 0); err != nil {
			t.Fatal(err)
		}
		pub, _ := ssh.NewPublicKey(k.Public())
		agentKeys = append(agentKeys, print(pub))
	}
	file := func(name, pass string) (path, finger string) {
		k, _ := keys.Generate("ed25519")
		path = filepath.Join(dir, name)
		if err := keys.Save(path, k, "", []byte(pass)); err != nil {
			t.Fatal(err)
		}
		pub, _ := ssh.NewPublicKey(k.Public())
		return path, print(pub)
	}
	own, ownPrint := file("own", "")
	profiles, profilePrint := file("profile", "s3cret")

	list, err := AgentKeys(t.Context(), "system")
	if err != nil || len(list) != 8 || list[5].Fingerprint != agentKeys[5] || list[5].Comment != "key f" || CheckKey(list[5].Key) != nil {
		t.Fatal(list, err)
	}
	public, _, _, _, err := ssh.ParseAuthorizedKey([]byte(list[5].Public))
	if err != nil || ssh.FingerprintSHA256(public) != agentKeys[5] || strings.Contains(list[5].Public, "PRIVATE KEY") {
		t.Fatal("agent returned an invalid or non-public key", list[5].Public, err)
	}
	selected, err := PublicAgentKey(t.Context(), list[5].Key)
	if err != nil || selected.Public != list[5].Public || selected.Fingerprint != list[5].Fingerprint {
		t.Fatal("selected agent key changed", selected, err)
	}
	if _, err := PublicAgentKey(t.Context(), "agent:system:"+ownPrint); err == nil {
		t.Error("a stale key reference was accepted")
	}
	if _, err := PublicAgentKey(t.Context(), "agent:/tmp/other:"+agentKeys[5]); err == nil {
		t.Error("an arbitrary agent socket was accepted")
	}
	if _, err := AgentKeys(t.Context(), sock); err == nil {
		t.Error("the interface can choose any socket")
	}

	for name, x := range map[string]struct {
		key, accept, seen, err string
		p                      *credentials.Profile
	}{
		"in the agent":               {list[5].Key, agentKeys[5], agentKeys[5], "", nil},
		"beside a profile":           {list[5].Key, agentKeys[5], agentKeys[5], "", &credentials.Profile{KeyPath: profiles, PassphraseRef: "op://a/b/pw", AgentSocket: "none"}},
		"a file":                     {own, ownPrint, ownPrint, "", nil},
		"a file and not the profile": {own, ownPrint, ownPrint, "", &credentials.Profile{KeyPath: profiles, PassphraseRef: "op://a/b/pw", CertPath: "/none", AgentSocket: "system"}},
		"the profile's own":          {profiles, profilePrint, profilePrint, "", &credentials.Profile{KeyPath: profiles, PassphraseRef: "op://a/b/pw", AgentSocket: "system"}},
		"not there":                  {"agent:system:" + ownPrint, ownPrint, "", "is not in the SSH agent", nil},
		"no file":                    {filepath.Join(dir, "x"), ownPrint, "", "was not found; choose it again", nil},
		"then the password":          {own, "", ownPrint, "", &credentials.Profile{PasswordRef: "op://a/b/pw"}},
	} {
		var mu sync.Mutex
		var seen []string
		s := testssh.Start(t, testssh.Options{Password: "s3cret", Interactive: map[string]string{"Password: ": "s3cret"}, Config: func(c *ssh.ServerConfig) {
			c.PublicKeyCallback = func(_ ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
				mu.Lock()
				defer mu.Unlock()
				if f := print(k); len(seen) == 0 || seen[len(seen)-1] != f {
					seen = append(seen, f)
				}
				if print(k) == x.accept {
					return nil, nil
				}
				return nil, os.ErrPermission
			}
		}})
		d, u := dialer(t, yes)
		tg := target(s, x.p)
		tg.Key = x.key
		c, err := d.SSH(ctxT(t), []Target{tg}, "xterm", 80, 24)
		if err == nil {
			c.Close()
		}
		if (err != nil) != (x.err != "") || err != nil && !strings.Contains(err.Error(), x.err) {
			t.Error(name, err, u.notices)
		}
		if got := strings.Join(seen, " "); got != x.seen {
			t.Errorf("%s: the server saw %q", name, got)
		}
		asked := 1
		if x.err != "" {
			asked = 2 // for a password, once, and told why
			if n := strings.Join(u.notices, "\n"); !strings.Contains(n, "SSH key: ") || !strings.Contains(n, x.err) {
				t.Errorf("%s: %q", name, u.notices)
			}
		}
		if len(u.asked) != asked {
			t.Errorf("%s: %+v", name, u.asked)
		}
	}
}

func TestCheckKey(t *testing.T) {
	f := "SHA256:" + strings.Repeat("a", 43)
	for k, ok := range map[string]bool{"~/.ssh/id": true, "/k": true, "id": false, "../id": false, "agent:system:" + f: true, "agent:1password:" + f: true, "agent:/tmp/x:" + f: false, "agent:system:" + f + "a": false, "agent:": false, "/a\nb": false} {
		if (CheckKey(k) == nil) != ok {
			t.Error(k)
		}
	}
}
