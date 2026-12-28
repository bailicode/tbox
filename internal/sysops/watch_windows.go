//go:build windows

package sysops

import (
	"context"
	"os/exec"
	"syscall"
)

func buildShellCommand(ctx context.Context, cmdline string) *exec.Cmd {
	c := exec.CommandContext(ctx, "cmd.exe")
	c.SysProcAttr = &syscall.SysProcAttr{
		CmdLine: `cmd.exe /S /C "` + cmdline + `"`,
	}
	return c
}
