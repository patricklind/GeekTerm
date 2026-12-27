package connection

import (
	"io"
	"testing"
	"time"
)

func TestLocalShell(t *testing.T) {
	c, err := Local("xterm-256color", 91, 33)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Resize(101, 35); err != nil {
		t.Fatal(err)
	}
	// The sum shows that the shell ran the line; an echo would show "40+2".
	c.Write([]byte("echo \"sum=$(40+2) term=$env:TERM_PROGRAM\"; exit 4\r"))
	// PowerShell can need more than ten seconds to start on a busy build server.
	expectIn(t, c, "sum=42 term=GeekTerm", time.Minute)
	ended := make(chan string)
	go func() { io.Copy(io.Discard, c); ended <- c.Wait() }()
	select {
	case w := <-ended:
		if w != "exit status 4" {
			t.Fatal(w)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("output did not end with the shell")
	}
}

// Closing a tab must end the shell even when nobody reads its output.
func TestLocalShellClose(t *testing.T) {
	c, err := Local("xterm-256color", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	c.Write([]byte("1..100000\r"))
	time.Sleep(time.Second)
	c.Close()
	ended := make(chan string)
	go func() { ended <- c.Wait() }()
	select {
	case <-ended:
	case <-time.After(20 * time.Second):
		t.Fatal("shell still running after close")
	}
}
