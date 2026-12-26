//go:build !windows

package credentials

import "os/exec"

// Quiet matters on Windows only.
func Quiet(*exec.Cmd) {}
