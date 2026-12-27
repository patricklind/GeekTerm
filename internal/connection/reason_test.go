package connection

import (
	"context"
	"errors"
	"net"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestReasons(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	_, err = net.Dial("tcp", addr)
	got := explain(addr, err)
	var op *net.OpError
	if !strings.HasPrefix(got.Error(), addr+" refused the connection") || !errors.As(got, &op) {
		t.Error(got)
	}
	for _, c := range []struct {
		err  error
		want string
	}{
		{&net.OpError{Op: "dial", Err: syscall.EHOSTUNREACH}, "there is no way to h:22"},
		{&net.OpError{Op: "dial", Err: syscall.Errno(10065)}, "there is no way to h:22"},
		{&net.DNSError{Name: "sw1.lan", IsNotFound: true}, "the name sw1.lan was not found"},
		{context.DeadlineExceeded, "h:22 does not answer"},
		{context.Canceled, "context canceled"},
		{errors.New("other"), "other"},
	} {
		if got := explain("h:22", c.err); !strings.HasPrefix(got.Error(), c.want) {
			t.Error(got)
		}
	}
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second)) // Windows may refuse before a short one is over
	defer cancel()
	_, err = (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	if got := explain(addr, err); !strings.Contains(got.Error(), "does not answer") {
		t.Error(got)
	}
}
