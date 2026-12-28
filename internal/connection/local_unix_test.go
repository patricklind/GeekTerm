//go:build !windows

package connection

import (
	"bytes"
	"io"
	"syscall"
	"testing"
	"time"
)

func TestLocalShell(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	c, err := Local("", "xterm-256color", 91, 33)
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

// answering tells where the cursor is when the shell asks, as a terminal does.
// PowerShell waits for it.
type answering struct{ Conn }

func (a answering) Read(b []byte) (int, error) {
	n, err := a.Conn.Read(b)
	for range bytes.Count(b[:n], []byte("\x1b[6n")) {
		a.Write([]byte("\x1b[1;1R"))
	}
	return n, err
}

// Every shell in the list starts, with an environment of the user's own.
func TestShells(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	list := Shells()
	if len(list) == 0 {
		t.Skip("no list of shells here")
	}
	for _, s := range list {
		t.Run(s.ID, func(t *testing.T) {
			c, err := Local(s.ID, "xterm-256color", 80, 24)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			// Enter again and again: PowerShell takes one that comes before it is
			// ready as a new line in the same command.
			c.Write([]byte("echo re''ady\r"))
			enter := time.NewTicker(time.Second)
			defer enter.Stop()
			stop := make(chan struct{})
			defer close(stop)
			go func() {
				for {
					select {
					case <-stop:
						return
					case <-enter.C:
						c.Write([]byte("\r"))
					}
				}
			}()
			expect(t, answering{c}, "ready")
			if got := c.(*localConn).cmd.Path; got != s.ID {
				t.Fatal(got)
			}
			c.Close() // it may write its history before it ends
			c.Wait()
		})
	}
}

func TestShellList(t *testing.T) {
	if got := shells([]string{"# a list", "", "/bin/sh", " /bin/sh ", "bash", "/bin/ls", "/nowhere/zsh", "/bin/../bin/sh"}); len(got) != 1 || got[0].ID != "/bin/sh" {
		t.Fatalf("%+v", got)
	}
	// One that is gone, or a program that is no shell, gives the standard one.
	t.Setenv("SHELL", "/bin/sh")
	for _, id := range []string{"", "/nowhere/zsh", "/bin/ls", "pwsh"} {
		if s, err := shellFor(id); err != nil || s.path != "/bin/sh" {
			t.Errorf("%q: %+v %v", id, s, err)
		}
	}
}

// Closing the tab at an idle prompt must end the shell and leave no zombie.
func TestLocalShellClose(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	c, err := Local("", "xterm", 80, 24)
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
