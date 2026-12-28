package update

import (
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const programs = `Software\Microsoft\Windows\CurrentVersion\Uninstall`

// Kind is how this copy was installed, if it is by an installer that must do the
// update too.
var Kind = sync.OnceValue(func() string {
	exe, err := self()
	if err != nil {
		return ""
	}
	return kind(exe)
})

func kind(exe string) string {
	dir := filepath.Dir(exe)
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, listing, registry.QUERY_VALUE); err == nil {
		at, _, err := k.GetStringValue("InstallLocation")
		k.Close()
		if err == nil && same(at, dir) {
			return Setup
		}
	}
	// The package always goes here, and does not write where.
	if root, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0); err == nil && same(filepath.Join(root, "GeekTerm"), dir) && packaged() {
		return MSI
	}
	return ""
}

func same(a, b string) bool {
	x, err := os.Stat(a)
	y, err2 := os.Stat(b)
	return err == nil && err2 == nil && os.SameFile(x, y)
}

// packaged looks for GeekTerm among what Windows Installer has installed.
func packaged() bool {
	all, err := registry.OpenKey(registry.LOCAL_MACHINE, programs, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return false
	}
	defer all.Close()
	names, _ := all.ReadSubKeyNames(-1)
	for _, n := range names {
		k, err := registry.OpenKey(all, n, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		name, _, _ := k.GetStringValue("DisplayName")
		who, _, _ := k.GetStringValue("Publisher")
		msi, _, _ := k.GetIntegerValue("WindowsInstaller")
		k.Close()
		if name == "GeekTerm" && who == "GeekTerm contributors" && msi == 1 {
			return true
		}
	}
	return false
}

// Hand lets a helper install the new version when this process has ended. The
// helper is a copy of GeekTerm, as the installer must replace this file.
func Hand(j Job) error {
	exe, err := self()
	if err != nil {
		return err
	}
	helper := filepath.Join(filepath.Dir(j.File), "GeekTerm-update.exe")
	if err := duplicate(exe, helper); err != nil {
		return err
	}
	c := exec.Command(helper, installFlag, strconv.Itoa(os.Getpid()), j.Kind, j.File, j.Sum, exe)
	c.Dir = os.TempDir() // the folder of the program must be free
	c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.DETACHED_PROCESS}
	if err := c.Start(); err != nil {
		return err
	}
	return c.Process.Release()
}

func duplicate(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(to)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

// install waits for GeekTerm to end, installs and opens GeekTerm again: the new
// one, or the old one if the user or an administrator said no. That one tells
// that it was not replaced.
func install(pid int, j Job, exe string) {
	if p, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid)); err == nil {
		at, _ := windows.WaitForSingleObject(p, 60_000)
		windows.CloseHandle(p)
		if at != windows.WAIT_OBJECT_0 {
			return // it is still open, so nothing may be changed
		}
	}
	_ = j.run()
	_ = os.Remove(j.File)
	c := exec.Command(exe)
	c.Dir = filepath.Dir(exe)
	if c.Start() == nil {
		_ = c.Process.Release()
	}
}

func (j Job) run() error {
	// Nobody can change the file from here until the installer has ended.
	name, err := windows.UTF16PtrFromString(j.File)
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(h), j.File)
	defer f.Close()
	sum, want := sha512.New(), []byte(nil)
	if _, err := io.Copy(sum, f); err != nil {
		return err
	}
	if want, err = hex.DecodeString(j.Sum); err != nil || !equal(sum.Sum(nil), want) {
		return errSum
	}
	switch j.Kind {
	case Setup:
		return elevated(j.File, "/SP- /SILENT /SUPPRESSMSGBOXES /NORESTART /ALLUSERS")
	case MSI:
		system, err := windows.GetSystemDirectory()
		if err != nil {
			return err
		}
		return elevated(filepath.Join(system, "msiexec.exe"), "/i "+syscall.EscapeArg(j.File)+" /passive /norestart")
	}
	return errors.New("unknown installer")
}

type shellExecuteInfo struct {
	size       uint32
	mask       uint32
	window     uintptr
	verb       *uint16
	file       *uint16
	parameters *uint16
	directory  *uint16
	show       int32
	instance   uintptr
	list       uintptr
	class      *uint16
	classKey   uintptr
	hotKey     uint32
	icon       uintptr
	process    windows.Handle
}

var shellExecuteEx = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")

// elevated runs a program after Windows has asked for an administrator, and
// waits for it.
func elevated(file, parameters string) error {
	const keepProcess, wait = 0x40, 0x100
	verb, _ := windows.UTF16PtrFromString("runas")
	f, err := windows.UTF16PtrFromString(file)
	if err != nil {
		return err
	}
	p, err := windows.UTF16PtrFromString(parameters)
	if err != nil {
		return err
	}
	x := shellExecuteInfo{mask: keepProcess | wait, verb: verb, file: f, parameters: p, show: windows.SW_SHOWNORMAL}
	x.size = uint32(unsafe.Sizeof(x))
	if ok, _, err := shellExecuteEx.Call(uintptr(unsafe.Pointer(&x))); ok == 0 {
		return err // also when the user says no
	}
	if x.process == 0 {
		return errors.New("the installer did not start")
	}
	defer windows.CloseHandle(x.process)
	if _, err := windows.WaitForSingleObject(x.process, uint32((30 * time.Minute).Milliseconds())); err != nil {
		return err
	}
	var code uint32
	if err := windows.GetExitCodeProcess(x.process, &code); err != nil {
		return err
	}
	if code != 0 && code != 3010 { // 3010: when the computer is restarted
		return errors.New("the installer ended with code " + strconv.Itoa(int(code)))
	}
	return nil
}
