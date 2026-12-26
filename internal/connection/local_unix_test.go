//go:build !windows

package connection

import (
	"io"
	"syscall"
	"testing"
	"time"
)

func TestLocalShell(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	c, err := Local("xterm-256color", 91, 33)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.Write([]byte("stty size; exit 4\n"))
	expect(t, c, "33 91")
	io.Copy(io.Discard, c)
	if w := c.Wait(); w != "exit status 4" {
		t.Fatal(w)
	}
}

// Closing the tab at an idle prompt must end the shell and leave no zombie.
func TestLocalShellClose(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	c, err := Local("xterm", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	c.Write([]byte("echo re''ady\n"))
	expect(t, c, "ready")
	pid := c.(*localConn).cmd.Process.Pid
	within(t, 2*time.Second, "Close", func() {
		go func() { time.Sleep(50 * time.Millisecond); c.Close() }()
		io.Copy(io.Discard, c)
		c.Wait()
	})
	if syscall.Kill(pid, 0) == nil {
		t.Fatal("the shell is still there")
	}
}
