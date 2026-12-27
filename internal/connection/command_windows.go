package connection

import (
	"os/exec"

	"github.com/geekterm/geekterm/internal/credentials"
)

func ownGroup(cmd *exec.Cmd) { credentials.Quiet(cmd) }

func killGroup(cmd *exec.Cmd) { _ = cmd.Process.Kill() }
