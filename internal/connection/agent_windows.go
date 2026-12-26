package connection

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

// dialAgent opens the named pipe that Windows OpenSSH and 1Password use.
func dialAgent(path string) (io.ReadWriteCloser, error) {
	if !strings.HasPrefix(strings.ToLower(path), `\\.\pipe\`) {
		return nil, fmt.Errorf(`%q is not a local named pipe (\\.\pipe\...)`, path)
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	for try := 0; ; try++ {
		// Overlapped, so closing interrupts a read that waits for the user to
		// approve. Identification only, so the server cannot act as the user.
		h, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING,
			windows.FILE_FLAG_OVERLAPPED|windows.SECURITY_SQOS_PRESENT|windows.SECURITY_IDENTIFICATION, 0)
		if err == nil {
			return os.NewFile(uintptr(h), path), nil
		}
		if !errors.Is(err, windows.ERROR_PIPE_BUSY) || try == 40 {
			return nil, fmt.Errorf("open %s: %w", path, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
