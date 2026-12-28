//go:build !windows

package sysops

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/unix"
)

// procTree places the watched child in its own process group so a
// timeout/cancel can SIGKILL the whole group (e.g. `sh -c "a; b"` children).
type procTree struct{}

// setupProcTree must be called before c.Start().
func setupProcTree(c *exec.Cmd) *procTree {
	if c.SysProcAttr == nil {
		c.SysProcAttr = &syscall.SysProcAttr{}
	}
	c.SysProcAttr.Setpgid = true
	c.Cancel = func() error {
		if c.Process == nil {
			return nil
		}
		// Negative PID targets the entire process group led by the child.
		_ = unix.Kill(-c.Process.Pid, unix.SIGKILL)
		return c.Process.Kill()
	}
	return &procTree{}
}

func (pt *procTree) attach(_ *exec.Cmd) {}

func (pt *procTree) release() {}
