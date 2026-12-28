//go:build !windows

package sysops

import (
	"context"
	"os/exec"
)

func buildShellCommand(ctx context.Context, cmdline string) *exec.Cmd {
	return exec.CommandContext(ctx, "sh", "-c", cmdline)
}
