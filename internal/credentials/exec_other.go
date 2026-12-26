//go:build !windows

package credentials

import "os/exec"

func quiet(*exec.Cmd) {}
