//go:build !windows

package connection

import (
	"os/exec"
	"syscall"
)

// ownGroup lets killGroup reach programs that the command has started.
func ownGroup(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

func killGroup(cmd *exec.Cmd) { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
