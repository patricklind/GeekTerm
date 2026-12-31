//go:build !windows

package connection

import (
	"errors"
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

// Local starts a shell on a pseudo terminal: a chosen one, or the user's own for "".
func Local(id, term string, cols, rows int) (Conn, error) {
	shell, err := shellFor(id)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(shell.path)
	cmd.Args = shell.args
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
	// macOS now and then refuses a new terminal just after another was closed.
	for i := 0; i < 5 && errors.Is(err, syscall.ENXIO) && cmd.Process == nil; i++ {
		time.Sleep(20 * time.Millisecond)
		f, err = pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
	}
	if err != nil {
		return nil, fmt.Errorf("start %s: %w", shell.path, err)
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
	if c.cmd.ProcessState.Success() {
		return LoggedOut
	}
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
