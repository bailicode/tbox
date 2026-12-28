//go:build windows

package sysops

import (
	"os/exec"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// procTree tracks a Win32 Job Object holding the watched child and all of its
// descendants, so a timeout/cancel terminates the whole tree (e.g. ping.exe
// spawned by cmd.exe) instead of orphaning grandchildren.
type procTree struct {
	mu       sync.Mutex
	job      windows.Handle
	canceled bool
}

// setupProcTree must be called before c.Start(). It installs a Cancel hook
// that terminates the job (whole tree) before killing the direct child.
func setupProcTree(c *exec.Cmd) *procTree {
	pt := &procTree{}
	c.Cancel = func() error {
		pt.mu.Lock()
		pt.canceled = true
		if pt.job != 0 {
			_ = windows.TerminateJobObject(pt.job, 1)
		}
		pt.mu.Unlock()
		if c.Process == nil {
			return nil
		}
		return c.Process.Kill()
	}
	return pt
}

// attach must be called right after a successful c.Start(). Failures are
// non-fatal: the Cancel hook then falls back to killing the direct child only.
func (pt *procTree) attach(c *exec.Cmd) {
	if c.Process == nil {
		return
	}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	_, _ = windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	)
	h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(c.Process.Pid))
	if err != nil {
		_ = windows.CloseHandle(job)
		return
	}
	defer func() { _ = windows.CloseHandle(h) }()
	if err := windows.AssignProcessToJobObject(job, h); err != nil {
		_ = windows.CloseHandle(job)
		return
	}
	pt.mu.Lock()
	if pt.canceled {
		_ = windows.TerminateJobObject(job, 1)
		_ = windows.CloseHandle(job)
		pt.mu.Unlock()
		return
	}
	pt.job = job
	pt.mu.Unlock()
}

// release closes the job handle after Wait returns.
func (pt *procTree) release() {
	pt.mu.Lock()
	defer pt.mu.Unlock()
	if pt.job != 0 {
		_ = windows.CloseHandle(pt.job)
		pt.job = 0
	}
}
