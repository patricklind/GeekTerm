//go:build !windows

package connection

import (
	"io"
	"testing"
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
