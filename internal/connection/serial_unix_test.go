//go:build !windows

package connection

import (
	"io"
	"testing"
	"time"

	"github.com/creack/pty"
)

func TestSerialLine(t *testing.T) {
	far, near, err := pty.Open() // behaves like a cable with a device on it
	if err != nil {
		t.Skip(err)
	}
	defer far.Close()
	defer near.Close()
	d := &Dialer{UI: &ui{}}
	c, err := d.Serial(near.Name(), Serial{Baud: 115200})
	if err != nil {
		t.Fatal(err)
	}
	go far.Write([]byte("switch>"))
	if s := readUntil(t, c, ">"); s != "switch>" {
		t.Fatalf("%q", s)
	}
	if _, err := c.Write([]byte("en\r\x03")); err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 4)
	if _, err := io.ReadFull(far, b); err != nil || string(b) != "en\r\x03" {
		t.Fatalf("%q %v", b, err)
	}
	done := make(chan error, 1)
	go func() { _, err := c.Read(make([]byte, 1)); done <- err }()
	time.Sleep(50 * time.Millisecond)
	c.Close()
	c.Close()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("read succeeded after Close")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Close did not end Read")
	}
	if c.(Breaker).Break() == nil {
		t.Fatal("break on a closed port")
	}
}
