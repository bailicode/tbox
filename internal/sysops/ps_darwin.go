//go:build darwin

package sysops

import (
	"context"
	"fmt"
	"os/exec"

	"golang.org/x/sys/unix"
)

func listProcessesOS(ctx context.Context) ([]ProcessInfo, error) {
	c := exec.CommandContext(ctx, "ps", "-axo", "pid=,ppid=,rss=,pcpu=,comm=,args=")
	out, err := c.Output()
	if err != nil {
		return nil, fmt.Errorf("ps -axo failed: %w", err)
	}
	return parseDarwinPS(string(out))
}

func killProcessOS(_ context.Context, pid int, force bool) (string, error) {
	sig := unix.SIGTERM
	name := "SIGTERM"
	if force {
		sig = unix.SIGKILL
		name = "SIGKILL"
	}
	if err := unix.Kill(pid, sig); err != nil {
		return "", err
	}
	return name, nil
}
