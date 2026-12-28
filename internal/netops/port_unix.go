//go:build !windows

package netops

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func terminatePID(pid int, force bool) error {
	if err := syscall.Kill(pid, 0); err != nil {
		if errors.Is(err, syscall.ESRCH) {
			return nil
		}
	}

	sig := syscall.SIGTERM
	if force {
		sig = syscall.SIGKILL
	}
	if err := syscall.Kill(pid, sig); err != nil {
		if errors.Is(err, syscall.ESRCH) {
			return nil
		}
		return err
	}

	deadline := time.Now().Add(800 * time.Millisecond)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(pid, 0); errors.Is(err, syscall.ESRCH) {
			return nil
		}
		if isUnixZombie(pid) {
			return nil
		}
		time.Sleep(25 * time.Millisecond)
	}
	return nil
}

func isUnixZombie(pid int) bool {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return false
	}
	s := string(data)
	idx := strings.LastIndexByte(s, ')')
	if idx < 0 || idx+2 >= len(s) {
		return false
	}
	stateField := strings.TrimSpace(s[idx+1:])
	return strings.HasPrefix(stateField, "Z")
}
