//go:build windows

package cli

import "golang.org/x/sys/windows"

func isTerminalFd(fd uintptr) bool {
	if fd == ^uintptr(0) {
		return false
	}
	var mode uint32
	err := windows.GetConsoleMode(windows.Handle(fd), &mode)
	return err == nil
}
