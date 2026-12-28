//go:build !windows

package nettools

import (
	"errors"
	"net/netip"
	"os"
	"os/exec"
	"runtime"
)

func pingArgs(a netip.Addr, p Probe) (string, []string, error) {
	mac := runtime.GOOS == "darwin"
	if most := largest(); mac && p.Size > most {
		// Otherwise ping says that the message is too long, as if it were the MTU.
		return "", nil, errors.New("this computer can send at most " + number(most) + " bytes in a ping")
	}
	args := []string{"-n"}
	if p.Count > 0 {
		args = append(args, "-c", number(p.Count))
	}
	if p.Size > 0 {
		args = append(args, "-s", number(p.Size))
	}
	if !mac {
		args = append(args, "-O") // also says when there is no answer
	}
	if p.Whole && mac {
		args = append(args, "-D")
	} else if p.Whole {
		args = append(args, "-M", "do")
	}
	paths := []string{"/usr/bin/ping", "/bin/ping", "/sbin/ping"}
	if mac && a.Is4() {
		paths = []string{"/sbin/ping"}
	} else if mac {
		paths = []string{"/sbin/ping6"}
	}
	path, err := program(paths...)
	return path, append(args, a.String()), err
}

func traceArgs(a netip.Addr) (string, []string, error) {
	paths := []string{"/usr/sbin/traceroute", "/usr/bin/traceroute"}
	if runtime.GOOS == "darwin" && !a.Is4() {
		paths = []string{"/usr/sbin/traceroute6"}
	}
	path, err := program(paths...)
	return path, []string{"-n", "-w", "2", "-q", "2", "-m", "30", a.String()}, err
}

// prepare lets ping write its summary when it is stopped.
func prepare(cmd *exec.Cmd) {
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
}

func decode(b []byte) string { return string(b) }
