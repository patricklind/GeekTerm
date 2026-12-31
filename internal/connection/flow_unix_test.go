//go:build !windows

package connection

import (
	"io"
	"testing"
	"time"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"
)

func TestFlowControl(t *testing.T) {
	for _, x := range []struct {
		flow       string
		baud       int
		hard, soft bool
	}{{"", 9600, false, false}, {FlowHardware, 9600, true, false}, {FlowSoftware, 115200, false, true}, {FlowSoftware, 9600, false, true}} {
		far, near, err := pty.Open()
		if err != nil {
			t.Skip(err)
		}
		c, err := (&Dialer{UI: &ui{}}).Serial(near.Name(), Serial{Baud: x.baud, Flow: x.flow})
		if err != nil {
			t.Fatal(x, err)
		}
		is := func(hard, soft bool) {
			t.Helper()
			s, err := unix.IoctlGetTermios(int(near.Fd()), getTermios)
			if err != nil {
				t.Fatal(err)
			}
			if s.Cflag&unix.CRTSCTS != 0 != hard || s.Iflag&unix.IXON != 0 != soft || s.Iflag&unix.IXOFF != 0 != soft {
				t.Errorf("%+v: %x %x", x, s.Cflag, s.Iflag)
			}
		}
		is(x.hard, x.soft)
		if x.soft {
			// The other end asks for a pause, and then for more.
			if _, err := far.Write([]byte{0x13}); err != nil {
				t.Fatal(err)
			}
			time.Sleep(50 * time.Millisecond)
			// Linux holds the writer back too, and macOS only what it wrote.
			wrote := make(chan error, 2)
			write := func(s string) { _, err := c.Write([]byte(s)); wrote <- err }
			go write("x")
			b, come := make([]byte, 1), make(chan error, 1)
			go func() { _, err := io.ReadFull(far, b); come <- err }()
			select {
			case <-come:
				t.Error("sent during a pause")
			case <-time.After(200 * time.Millisecond):
				far.Write([]byte{0x11})
				if err := <-come; err != nil || b[0] != 'x' {
					t.Error(b, err)
				}
			}
			if err := <-wrote; err != nil {
				t.Fatal(err)
			}
			far.Write([]byte{0x13}) // a transfer is not held back by an older pause
			time.Sleep(50 * time.Millisecond)
			c.(Binary).Binary(true)
			is(false, false)
			go write("y")
			go func() { _, err := io.ReadFull(far, b); come <- err }()
			select {
			case err := <-come:
				if err != nil || b[0] != 'y' {
					t.Error(b, err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("the pause goes on")
			}
			c.(Binary).Binary(false)
			is(false, true)
			far.Write([]byte{0x13}) // closing does not wait for it either
			time.Sleep(50 * time.Millisecond)
			go c.Write(make([]byte, 1<<16))
			time.Sleep(50 * time.Millisecond)
		}
		done := make(chan struct{})
		go func() { c.Close(); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal(x, "Close waits")
		}
		far.Close()
		near.Close()
	}
}
