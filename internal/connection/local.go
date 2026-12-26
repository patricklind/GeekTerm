package connection

import (
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"runtime"
	"strings"
	"sync"

	"github.com/creack/pty"
)

type localConn struct {
	*os.File
	cmd  *exec.Cmd
	once sync.Once
}

// Local starts the user's login shell on a pseudo terminal.
func Local(term string, cols, rows int) (Conn, error) {
	if runtime.GOOS == "windows" {
		return nil, fmt.Errorf("local shell is not implemented on Windows yet")
	}
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/sh"
	}
	cmd := exec.Command(shell, "-l")
	if u, err := user.Current(); err == nil {
		cmd.Dir = u.HomeDir
	}
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "TERM=") && !strings.HasPrefix(e, "TERM_PROGRAM") {
			cmd.Env = append(cmd.Env, e)
		}
	}
	cmd.Env = append(cmd.Env, "TERM="+term, "COLORTERM=truecolor", "TERM_PROGRAM=GeekTerm")
	if os.Getenv("LANG") == "" && os.Getenv("LC_ALL") == "" {
		cmd.Env = append(cmd.Env, "LANG=en_US.UTF-8") // Finder-launched apps have none
	}
	f, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
	if err != nil {
		return nil, fmt.Errorf("start %s: %w", shell, err)
	}
	return &localConn{File: f, cmd: cmd}, nil
}

func (c *localConn) Resize(cols, rows int) error {
	return pty.Setsize(c.File, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
}

func (c *localConn) Wait() string {
	c.cmd.Wait()
	return c.cmd.ProcessState.String()
}

func (c *localConn) Close() error {
	var err error
	c.once.Do(func() {
		err = c.File.Close() // the kernel sends SIGHUP to the foreground group
	})
	return err
}
