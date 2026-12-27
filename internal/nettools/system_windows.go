package nettools

import (
	"net/netip"
	"os/exec"
	"path/filepath"
	"syscall"
	"unicode/utf8"

	"golang.org/x/sys/windows"
)

var getOEMCP = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetOEMCP")

func system(name string) (string, error) {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return "", err
	}
	return program(filepath.Join(dir, name))
}

func pingArgs(a netip.Addr, p Probe) (string, []string, error) {
	args := []string{"-t"}
	if p.Count > 0 {
		args = []string{"-n", number(p.Count)}
	}
	if p.Size > 0 {
		args = append(args, "-l", number(p.Size))
	}
	if p.Whole {
		args = append(args, "-f")
	}
	path, err := system("PING.EXE")
	return path, append(args, a.String()), err
}

func traceArgs(a netip.Addr) (string, []string, error) {
	path, err := system("TRACERT.EXE")
	return path, []string{"-d", "-w", "2000", "-h", "30", a.String()}, err
}

func prepare(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
}

// decode reads the character set of the console, in which these programs write.
func decode(b []byte) string {
	if len(b) == 0 || utf8.Valid(b) {
		return string(b)
	}
	cp, _, _ := getOEMCP.Call()
	out := make([]uint16, 2*len(b))
	n, err := windows.MultiByteToWideChar(uint32(cp), 0, &b[0], int32(len(b)), &out[0], int32(len(out)))
	if err != nil {
		return string(b)
	}
	return windows.UTF16ToString(out[:n])
}
