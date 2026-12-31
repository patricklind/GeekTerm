//go:build !windows

// Package process starts programs that end together with what they have started.
package process

import (
	"os/exec"
	"syscall"
)

// Start starts a program so that kill also reaches what it has started. Wait
// for it only after kill. How much memory it may use can be limited on Windows
// only; 0 is no limit.
func Start(cmd *exec.Cmd, _ uint64) (kill func(), err error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	// The process is not waited for until it is killed, so its id is its own.
	return func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }, nil
}
