package connection

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/geekterm/geekterm/internal/credentials"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

// A session can name the one key it wants. It is the path of a file, or a key
// in an agent as agent:system:SHA256:… or agent:1password:SHA256:…

var inAgent = regexp.MustCompile(`^agent:(system|1password):(SHA256:[A-Za-z0-9+/]{43})$`)

// CheckKey reports whether a text names a key.
func CheckKey(key string) error {
	switch {
	case strings.HasPrefix(key, "agent:"):
		if !inAgent.MatchString(key) {
			return errors.New("the key in the SSH agent is not written correctly")
		}
	case len(key) > 1024 || strings.ContainsFunc(key, unicode.IsControl):
		return errors.New("a field is too long or contains control characters")
	case !strings.HasPrefix(key, "~/") && !filepath.IsAbs(key):
		return errors.New("write the whole path of the key file, or begin with ~/")
	}
	return nil
}

func agentKey(key string) (socket, fingerprint string) {
	if m := inAgent.FindStringSubmatch(key); m != nil {
		return m[1], m[2]
	}
	return "", ""
}

// bare is the key itself, also when it has a certificate.
func bare(k ssh.PublicKey) ssh.PublicKey {
	if c, ok := k.(*ssh.Certificate); ok {
		return c.Key
	}
	return k
}

// fromAgent finds one key, and its certificates before it.
func (a *auth) fromAgent(socket, fingerprint string) ([]ssh.Signer, error) {
	path := credentials.AgentPath(socket)
	if path == "" {
		return nil, errors.New("SSH agent: no agent available")
	}
	all, err := a.held(path)
	if err != nil {
		return nil, err
	}
	var certs, keys []ssh.Signer
	for _, s := range all {
		raw, err := ssh.ParsePublicKey(s.PublicKey().Marshal()) // the agent gives a type of its own
		if err != nil || ssh.FingerprintSHA256(bare(raw)) != fingerprint {
			continue
		}
		if _, ok := raw.(*ssh.Certificate); ok {
			certs = append(certs, s)
		} else {
			keys = append(keys, s)
		}
	}
	if len(certs)+len(keys) == 0 {
		return nil, errors.New("the key that was chosen for this session is not in the SSH agent")
	}
	return append(certs, keys...), nil
}

// noAgent is an agent that is not running.
type noAgent struct{ error }

func (e noAgent) Unwrap() error { return e.error }

// held asks an agent for its keys. It may wait for the user to unlock it, but
// no longer than until the attempt ends, which closes the connection to it.
func (a *auth) held(path string) ([]ssh.Signer, error) {
	c, err := dialAgent(a.ctx, path)
	if err != nil {
		return nil, noAgent{fmt.Errorf("SSH agent: %w", err)}
	}
	a.mu.Lock()
	if a.agent != nil {
		a.agent.Close() // the server asks for keys once more
	}
	a.agent = c
	if a.ended {
		c.Close()
	}
	a.mu.Unlock()
	keys, err := agent.NewClient(c).Signers()
	if a.over() == errTimeout {
		return nil, a.fail(errAgent)
	}
	if err != nil {
		return nil, fmt.Errorf("SSH agent: %w", err)
	}
	a.w.restart() // the user may have to approve the key too
	return keys, nil
}

// AgentKey is a key in an agent. The agent never gives the key itself.
type AgentKey struct {
	Key         string `json:"key"` // for CheckKey
	Fingerprint string `json:"fingerprint"`
	Type        string `json:"type"`
	Comment     string `json:"comment"`
	Public      string `json:"public"` // public key only; private material stays in the agent
}

// PublicAgentKey re-reads one listed key by its opaque, constrained reference.
func PublicAgentKey(ctx context.Context, reference string) (AgentKey, error) {
	m := inAgent.FindStringSubmatch(reference)
	if m == nil {
		return AgentKey{}, errors.New("the key in the SSH agent is not written correctly")
	}
	list, err := AgentKeys(ctx, m[1])
	if err != nil {
		return AgentKey{}, err
	}
	for _, key := range list {
		if key.Key == reference {
			return key, nil
		}
	}
	return AgentKey{}, errors.New("the selected key is no longer available in the SSH agent")
}

// AgentKeys lists the public keys available from the named agent.
func AgentKeys(ctx context.Context, socket string) ([]AgentKey, error) {
	if socket != "system" && socket != "1password" {
		return nil, errors.New("no agent available")
	}
	path := credentials.AgentPath(socket)
	if path == "" {
		return nil, errors.New("no agent available")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	c, err := dialAgent(ctx, path)
	if err != nil {
		return nil, fmt.Errorf("SSH agent: %w", err)
	}
	defer c.Close()
	defer context.AfterFunc(ctx, func() { c.Close() })()
	list, err := agent.NewClient(c).List()
	if err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return nil, fmt.Errorf("SSH agent: %w", err)
	}
	out, seen := []AgentKey{}, map[string]bool{}
	for _, k := range list {
		raw, err := ssh.ParsePublicKey(k.Blob)
		if err != nil {
			continue
		}
		f := ssh.FingerprintSHA256(bare(raw))
		if seen[f] {
			continue
		}
		seen[f] = true
		out = append(out, AgentKey{Key: "agent:" + socket + ":" + f, Fingerprint: f, Type: bare(raw).Type(), Comment: k.Comment, Public: strings.TrimSpace(string(ssh.MarshalAuthorizedKey(bare(raw))))})
	}
	return out, nil
}
