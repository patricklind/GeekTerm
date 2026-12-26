package connection

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// localConn is a shell on a Windows pseudo console (ConPTY).
type localConn struct {
	in, out *os.File // our ends of the console's pipes
	console windows.Handle

	mu     sync.Mutex // guards ended, and console against use after close
	ended  bool
	once   sync.Once
	done   chan struct{} // closed when the shell has exited and status is set
	status uint32
	closed sync.Once
}

// Local starts PowerShell on a pseudo console.
func Local(term string, cols, rows int) (Conn, error) {
	shell, err := localShell()
	if err != nil {
		return nil, err
	}
	return startConsole(shell, term, cols, rows)
}

// localShell returns an absolute path, so a program with the same name in the
// current folder or early in PATH is never started instead.
func localShell() (string, error) {
	sys, err := windows.GetSystemDirectory()
	if err != nil {
		return "", err
	}
	for _, p := range []string{`WindowsPowerShell\v1.0\powershell.exe`, "cmd.exe"} {
		if p = filepath.Join(sys, p); fileExists(p) {
			return p, nil
		}
	}
	return "", fmt.Errorf("no shell found in %s", sys)
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func startConsole(shell, term string, cols, rows int) (_ Conn, err error) {
	var consoleIn, in, out, consoleOut windows.Handle
	if err := windows.CreatePipe(&consoleIn, &in, nil, 0); err != nil {
		return nil, fmt.Errorf("create pipe: %w", err)
	}
	if err := windows.CreatePipe(&out, &consoleOut, nil, 0); err != nil {
		windows.CloseHandle(consoleIn)
		windows.CloseHandle(in)
		return nil, fmt.Errorf("create pipe: %w", err)
	}
	c := &localConn{done: make(chan struct{})}
	err = windows.CreatePseudoConsole(coord(cols, rows), consoleIn, consoleOut, 0, &c.console)
	// The console holds its own copies of these two.
	windows.CloseHandle(consoleIn)
	windows.CloseHandle(consoleOut)
	if err != nil {
		windows.CloseHandle(in)
		windows.CloseHandle(out)
		return nil, fmt.Errorf("create console: %w", err)
	}
	c.in, c.out = os.NewFile(uintptr(in), "console-in"), os.NewFile(uintptr(out), "console-out")

	proc, err := spawn(shell, term, c.console)
	if err != nil {
		close(c.done)
		c.Close()
		return nil, fmt.Errorf("start %s: %w", shell, err)
	}
	go func() {
		windows.WaitForSingleObject(proc, windows.INFINITE)
		windows.GetExitCodeProcess(proc, &c.status)
		windows.CloseHandle(proc)
		close(c.done)
		// The console outlives the shell. Closing it is what ends the output.
		c.end()
	}()
	return c, nil
}

func spawn(shell, term string, console windows.Handle) (windows.Handle, error) {
	attrs, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return 0, err
	}
	defer attrs.Delete()
	// This attribute takes the handle itself, not a pointer to it.
	value := *(*unsafe.Pointer)(unsafe.Pointer(&console))
	if err := attrs.Update(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, value, unsafe.Sizeof(console)); err != nil {
		return 0, err
	}
	si := windows.StartupInfoEx{ProcThreadAttributeList: attrs.List()}
	si.Cb = uint32(unsafe.Sizeof(si))
	// Empty standard handles, or the shell would write to ours if we have any.
	si.Flags = windows.STARTF_USESTDHANDLES

	app, err := windows.UTF16PtrFromString(shell)
	if err != nil {
		return 0, err
	}
	line, err := windows.UTF16PtrFromString(windows.ComposeCommandLine([]string{shell}))
	if err != nil {
		return 0, err
	}
	var dir *uint16
	if home, err := os.UserHomeDir(); err == nil {
		dir, _ = windows.UTF16PtrFromString(home)
	}
	env := environment(term)
	var pi windows.ProcessInformation
	err = windows.CreateProcess(app, line, nil, nil, false,
		windows.EXTENDED_STARTUPINFO_PRESENT|windows.CREATE_UNICODE_ENVIRONMENT, &env[0], dir, &si.StartupInfo, &pi)
	if err != nil {
		return 0, err
	}
	windows.CloseHandle(pi.Thread)
	return pi.Process, nil
}

// environment is a block of NUL-terminated strings with a final NUL.
func environment(term string) []uint16 {
	var block []uint16
	add := func(s string) { block = append(append(block, utf16.Encode([]rune(s))...), 0) }
	for _, e := range os.Environ() {
		if up := strings.ToUpper(e); !strings.HasPrefix(up, "TERM=") && !strings.HasPrefix(up, "TERM_PROGRAM") && !strings.HasPrefix(up, "COLORTERM=") {
			add(e)
		}
	}
	add("TERM=" + term)
	add("COLORTERM=truecolor")
	add("TERM_PROGRAM=GeekTerm")
	return append(block, 0)
}

func coord(cols, rows int) windows.Coord { return windows.Coord{X: int16(cols), Y: int16(rows)} }

func (c *localConn) Read(p []byte) (int, error)  { return c.out.Read(p) }
func (c *localConn) Write(p []byte) (int, error) { return c.in.Write(p) }

func (c *localConn) Resize(cols, rows int) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ended {
		return nil
	}
	return windows.ResizePseudoConsole(c.console, coord(cols, rows))
}

// end closes the console, which stops whatever still runs in it. On older
// versions of Windows it blocks until all output has been read, so it must not
// hold the lock that Resize needs.
func (c *localConn) end() {
	c.once.Do(func() {
		c.mu.Lock()
		c.ended = true
		c.mu.Unlock()
		windows.ClosePseudoConsole(c.console)
	})
}

func (c *localConn) Wait() string {
	<-c.done
	return "exit status " + strconv.FormatUint(uint64(c.status), 10)
}

func (c *localConn) Close() error {
	c.closed.Do(func() {
		go io.Copy(io.Discard, c.out) // lets end return when nobody reads any more
		go func() {
			c.end()
			c.in.Close()
			c.out.Close()
		}()
	})
	return nil
}
