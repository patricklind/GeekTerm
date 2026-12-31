//go:build !windows

package connection

import (
	"context"
	"io"
	"net"
	"time"
)

// dialAgent has a limit, as an agent that hangs may not even take the call.
func dialAgent(ctx context.Context, path string) (io.ReadWriteCloser, error) {
	return (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, "unix", path)
}
