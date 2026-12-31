// Package process starts programs that end together with what they have started.
package process

import (
	"errors"
	"os/exec"
	"unsafe"

	"github.com/geekterm/geekterm/internal/credentials"
	"golang.org/x/sys/windows"
)

// Start starts a program so that kill also reaches what it has started. Wait
// for it only after kill. memory is how many bytes it may use; 0 is no limit.
//
// It waits to run until it is in a job, or its first programs could be outside.
// The job also ends them if GeekTerm itself is stopped by force.
func Start(cmd *exec.Cmd, memory uint64) (kill func(), err error) {
	credentials.Quiet(cmd)
	job, jobErr := newJob(memory)
	if jobErr == nil {
		cmd.SysProcAttr.CreationFlags |= windows.CREATE_SUSPENDED
	}
	if err := cmd.Start(); err != nil {
		if jobErr == nil {
			_ = windows.CloseHandle(job)
		}
		return nil, err
	}
	alone := func() { _ = cmd.Process.Kill() }
	if jobErr != nil {
		return alone, nil
	}
	pid := uint32(cmd.Process.Pid)
	joined := join(job, pid)
	if err := resume(pid); err != nil {
		alone()
		_ = cmd.Wait()
		_ = windows.CloseHandle(job)
		return nil, err
	}
	if joined != nil {
		_ = windows.CloseHandle(job)
		return alone, nil
	}
	return func() {
		_ = windows.TerminateJobObject(job, 1)
		_ = windows.CloseHandle(job)
	}, nil
}

func newJob(memory uint64) (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, err
	}
	var x windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	x.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if memory > 0 {
		x.BasicLimitInformation.LimitFlags |= windows.JOB_OBJECT_LIMIT_PROCESS_MEMORY
		x.ProcessMemoryLimit = uintptr(memory)
	}
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&x)), uint32(unsafe.Sizeof(x))); err != nil {
		_ = windows.CloseHandle(job)
		return 0, err
	}
	return job, nil
}

func join(job windows.Handle, pid uint32) error {
	p, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, pid)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(p)
	return windows.AssignProcessToJobObject(job, p)
}

// resume lets the only thread of a new process run.
func resume(pid uint32) error {
	all, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(all)
	var e windows.ThreadEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Thread32First(all, &e); err == nil; err = windows.Thread32Next(all, &e) {
		if e.OwnerProcessID != pid {
			continue
		}
		t, err := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, e.ThreadID)
		if err != nil {
			return err
		}
		defer windows.CloseHandle(t)
		_, err = windows.ResumeThread(t)
		return err
	}
	return errors.New("the program did not start")
}
