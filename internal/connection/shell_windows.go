package connection

import (
	"fmt"
	"path/filepath"

	"golang.org/x/sys/windows"
)

func standardShell() (Shell, error) {
	list := Shells()
	for _, id := range []string{"powershell", "cmd"} {
		for _, s := range list {
			if s.ID == id {
				return s, nil
			}
		}
	}
	return Shell{}, fmt.Errorf("no shell found on this computer")
}

// Shells are those that this computer has. Their paths are absolute, so a
// program with the same name in the current folder or early in PATH is never
// started instead.
func Shells() []Shell {
	out := []Shell{}
	add := func(id, name, dir, file string, args ...string) {
		if p := filepath.Join(dir, file); dir != "" && fileExists(p) {
			out = append(out, Shell{ID: id, Name: name, path: p, args: append([]string{p}, args...)})
		}
	}
	system, _ := windows.GetSystemDirectory()
	programs, _ := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	add("pwsh", "PowerShell 7", programs, `PowerShell\7\pwsh.exe`)
	add("powershell", "Windows PowerShell", system, `WindowsPowerShell\v1.0\powershell.exe`)
	add("cmd", "Command Prompt", system, "cmd.exe")
	add("wsl", "WSL (Linux)", system, "wsl.exe", "~") // in the home folder there
	add("gitbash", "Git Bash", programs, `Git\bin\bash.exe`, "--login", "-i")
	return out
}
