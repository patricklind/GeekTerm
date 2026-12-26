//go:build !windows

package connection

import (
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"
)

type localConn struct {
	*os.File
	cmd  *exec.Cmd
	done chan struct{} // closed once the shell has been reaped
	once sync.Once
}

// hangup is how long a shell may take to end after its terminal is closed.
const hangup = 3 * time.Second

// Local starts the user's login shell on a pseudo terminal.
func Local(term string, cols, rows int) (Conn, error) {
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
	c := &localConn{File: f, cmd: cmd, done: make(chan struct{})}
	go func() {
		cmd.Wait()
		close(c.done)
	}()
	return c, nil
}

func (c *localConn) Resize(cols, rows int) error {
	return pty.Setsize(c.File, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
}

func (c *localConn) Wait() string {
	<-c.done
	return c.cmd.ProcessState.String()
}

func (c *localConn) Close() error {
	var err error
	c.once.Do(func() {
		// Closing the file does not interrupt a pending Read, so the shell is
		// told to hang up. When it ends, the kernel tells its foreground job.
		c.cmd.Process.Signal(syscall.SIGHUP)
		err = c.File.Close()
		time.AfterFunc(hangup, func() {
			select {
			case <-c.done:
			default:
				c.cmd.Process.Kill()
			}
		})
	})
	return err
}
