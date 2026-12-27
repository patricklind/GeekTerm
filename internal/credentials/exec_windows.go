package credentials

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// Quiet keeps a console window from flashing up when a program runs.
func Quiet(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
}
