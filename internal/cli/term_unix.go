//go:build !windows

package cli

import "golang.org/x/sys/unix"

func isTerminalFd(fd uintptr) bool {
	if fd == ^uintptr(0) {
		return false
	}
	_, err := unix.IoctlGetWinsize(int(fd), unix.TIOCGWINSZ)
	return err == nil
}
