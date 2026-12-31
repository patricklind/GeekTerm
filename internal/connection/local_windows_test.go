package connection

import (
	"io"
	"testing"
	"time"
)

func TestLocalShell(t *testing.T) {
	c, err := Local("", "xterm-256color", 91, 33)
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

// Those that the computer has all start. WSL needs a Linux of its own.
// For cmd it is one number, as Windows can put a new title between two outputs.
func TestShells(t *testing.T) {
	line := map[string]string{"pwsh": "echo \"a$(40+2)b\"\r", "powershell": "echo \"a$(40+2)b\"\r", "cmd": "set /a 400000+2\r", "gitbash": "echo a$((40+2))b\r"}
	want := map[string]string{"pwsh": "a42b", "powershell": "a42b", "cmd": "400002", "gitbash": "a42b"}
	for _, s := range Shells() {
		t.Log(s.ID, s.path)
		if line[s.ID] == "" {
			continue
		}
		t.Run(s.ID, func(t *testing.T) {
			t.Parallel()
			c, err := Local(s.ID, "xterm-256color", 80, 24)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			c.Write([]byte(line[s.ID]))
			expectIn(t, c, want[s.ID], time.Minute)
		})
	}
	if s, err := shellFor("nothing"); err != nil || s.ID != "powershell" {
		t.Fatal(s, err)
	}
}

// Closing a tab must end the shell even when nobody reads its output.
func TestLocalShellClose(t *testing.T) {
	c, err := Local("", "xterm-256color", 80, 24)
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
