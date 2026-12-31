//go:build !windows

package connection

import (
	"context"
	"net"
	"testing"

	"golang.org/x/sys/unix"
)

// A server marks the place where it threw output away. The text after the mark
// must come through whole.
func TestTelnetDataMark(t *testing.T) {
	tg := listen(t, func(c net.Conn) {
		c.Write([]byte{'a', iac})
		raw, err := c.(*net.TCPConn).SyscallConn()
		if err != nil {
			t.Error(err)
			return
		}
		raw.Write(func(fd uintptr) bool {
			if _, err := unix.SendmsgN(int(fd), []byte{242}, nil, nil, unix.MSG_OOB); err != nil {
				t.Error(err)
			}
			return true
		})
		c.Write([]byte("bcd\r\n"))
	})
	c, err := (&Dialer{UI: &ui{}}).Plain(context.Background(), nil, tg, Telnet, "xterm", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if got := readUntil(t, c, "\n"); got != "abcd\r\n" {
		t.Errorf("%q", got)
	}
}
