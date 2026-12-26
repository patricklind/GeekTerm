//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
)

// showError works before the application runs, unlike the Wails dialogs.
func showError(message string) {
	fmt.Fprintln(os.Stderr, message)
	if runtime.GOOS == "darwin" {
		// The message is an argument, so nothing in it is run as script.
		exec.Command("/usr/bin/osascript", "-e", `on run argv`, "-e",
			`display alert "GeekTerm" message (item 1 of argv) as critical`, "-e", `end run`, message).Run()
	}
}
