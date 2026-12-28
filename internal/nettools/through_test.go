package nettools

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func TestCheckPortsThrough(t *testing.T) {
	answers := map[string]error{
		"sw1:1": nil,
		"sw1:2": &ssh.OpenChannelError{Reason: ssh.ConnectionFailed, Message: "Connection refused"},
		"sw1:3": &ssh.OpenChannelError{Reason: ssh.ConnectionFailed, Message: "Connection timed out"},
		"sw1:4": &ssh.OpenChannelError{Reason: ssh.ConnectionFailed, Message: "No route to host"},
		"sw1:5": &ssh.OpenChannelError{Reason: ssh.Prohibited, Message: "open failed"},
		"sw1:6": &ssh.OpenChannelError{Reason: ssh.ConnectionFailed, Message: "open failed"},
		"sw1:7": &ssh.OpenChannelError{Reason: ssh.ConnectionFailed, Message: "Name or service not known"},
		"sw1:8": errors.New("EOF"),
	}
	dial := func(_ context.Context, _, a string) (net.Conn, error) {
		if err := answers[a]; err != nil {
			return nil, err
		}
		c, _ := net.Pipe()
		return c, nil
	}
	up := func(context.Context) bool { return true }
	got := map[int]string{}
	each := func(p Port) { got[p.Port] = p.State }
	if err := CheckPortsThrough(t.Context(), dial, up, "sw1", []int{1, 2, 3, 4, 5, 6}, each); err != nil || fmt.Sprint(got) != "map[1:open 2:closed 3:silent 4:unreachable 5:blocked 6:failed]" {
		t.Error(got, err)
	}
	for port, want := range map[int]string{5: "does not allow", 7: "cannot find the name sw1", 8: "was lost"} {
		if err := CheckPortsThrough(t.Context(), dial, up, "sw1", []int{port}, each); err == nil || !strings.Contains(err.Error(), want) {
			t.Error(port, err)
		}
	}
	if err := CheckPortsThrough(t.Context(), dial, up, "sw1", make([]int, 101), each); err == nil {
		t.Error("too many")
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if err := CheckPortsThrough(ctx, dial, up, "sw1", []int{1}, func(Port) { t.Error("after it was stopped") }); err != nil {
		t.Error(err)
	}
}

func TestLookupThrough(t *testing.T) {
	s := answers(t)
	asked := ""
	dial := func(ctx context.Context, network, a string) (net.Conn, error) {
		asked = network + " " + a
		return new(net.Dialer).DialContext(ctx, network, s)
	}
	if r, err := Lookup(t.Context(), dial, "sw1.example", "A", "ns.inside"); err != nil || len(r) != 1 || r[0].Value != "192.0.2.7" || asked != "tcp ns.inside:53" {
		t.Error(r, err, asked)
	}
	if _, err := Lookup(t.Context(), dial, "sw1.example", "A", ""); err == nil {
		t.Error("no server")
	}
	no := func(context.Context, string, string) (net.Conn, error) {
		return nil, &ssh.OpenChannelError{Reason: ssh.Prohibited}
	}
	if _, err := Lookup(t.Context(), no, "sw1.example", "A", "ns"); err == nil || err.Error() != "the SSH server does not allow connections through it" {
		t.Error(err)
	}
}

// A connection that has gone silent is not taken for the answer of the target,
// and holds nothing up.
func TestSilentConnection(t *testing.T) {
	t.Parallel()
	hang := func(ctx context.Context, _, _ string) (net.Conn, error) { <-ctx.Done(); return nil, ctx.Err() }
	for up, want := range map[bool]string{true: "<nil>", false: "the SSH connection does not answer"} {
		if err := CheckPortsThrough(t.Context(), hang, func(context.Context) bool { return up }, "h", []int{1, 2}, func(Port) {}); fmt.Sprint(err) != want {
			t.Error(up, err)
		}
	}
	deaf := func(context.Context, string, string) (net.Conn, error) { return deafConn{}, nil }
	from := time.Now()
	if _, err := Lookup(t.Context(), deaf, "h", "A", "ns"); err == nil || time.Since(from) > 6*time.Second {
		t.Error(time.Since(from), err)
	}
}

// deafConn does not end a read when it is closed, as a channel of SSH.
type deafConn struct{ net.Conn }

func (deafConn) Write(b []byte) (int, error) { return len(b), nil }
func (deafConn) Read([]byte) (int, error)    { select {} }
func (deafConn) Close() error                { return nil }
