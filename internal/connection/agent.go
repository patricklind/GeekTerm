package connection

import (
	"context"
	"crypto"
	"errors"
	"fmt"
	"time"

	"github.com/geekterm/geekterm/internal/credentials"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

// AddToAgent hands a key to the SSH agent of the system, for a limited time if
// life is not zero.
func AddToAgent(ctx context.Context, socket string, k crypto.Signer, cert *ssh.Certificate, comment string, life time.Duration) error {
	path := credentials.AgentPath(socket)
	if path == "" {
		return errors.New("no agent available")
	}
	c, err := dialAgent(ctx, path)
	if err != nil {
		return fmt.Errorf("SSH agent: %w", err)
	}
	defer c.Close()
	defer context.AfterFunc(ctx, func() { c.Close() })()
	add := agent.AddedKey{PrivateKey: k, Comment: comment, LifetimeSecs: uint32(life / time.Second)}
	cl := agent.NewClient(c)
	if err := cl.Add(add); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("SSH agent: %w", err)
	}
	if cert != nil {
		add.Certificate = cert
		if err := cl.Add(add); err != nil {
			return fmt.Errorf("SSH agent: %w", err)
		}
	}
	return nil
}
