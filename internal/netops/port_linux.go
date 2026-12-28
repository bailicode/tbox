//go:build linux

package netops

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/bailicode/saber/internal/cli"
)

func collectSockets(opts *cli.GlobalOptions, errW io.Writer) ([]PortEntry, error) {
	entries, err := collectLinuxProcSockets()
	if err == nil {
		return entries, nil
	}
	if opts != nil {
		opts.Debugf(errW, "/proc/net socket scan failed (%v), falling back to ss -tunap", err)
	}

	out, ssErr := exec.Command("ss", "-tunap").Output()
	if ssErr != nil {
		out, ssErr = exec.Command("ss", "-tulnp").Output()
		if ssErr != nil {
			return nil, fmt.Errorf("/proc/net failed (%v) and ss fallback failed: %w", err, ssErr)
		}
	}
	return parseSS(string(out))
}

func collectLinuxProcSockets() ([]PortEntry, error) {
	files := []struct {
		proto    string
		path     string
		required bool
	}{
		{proto: "tcp", path: "/proc/net/tcp", required: true},
		{proto: "tcp6", path: "/proc/net/tcp6", required: false},
		{proto: "udp", path: "/proc/net/udp", required: false},
		{proto: "udp6", path: "/proc/net/udp6", required: false},
	}

	owners := scanProcSocketInodes("/proc")
	var all []PortEntry
	readAny := false

	for _, f := range files {
		data, err := os.ReadFile(f.path)
		if err != nil {
			if f.required && !readAny {
				return nil, err
			}
			continue
		}
		readAny = true
		parsed, err := parseProcNet(f.proto, string(data), owners)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.path, err)
		}
		all = append(all, parsed...)
	}
	if !readAny {
		return nil, fmt.Errorf("/proc/net unavailable")
	}
	return all, nil
}

func scanProcSocketInodes(procRoot string) map[uint64]ProcSocketOwner {
	owners := make(map[uint64]ProcSocketOwner)
	dirEntries, err := os.ReadDir(procRoot)
	if err != nil {
		return owners
	}

	for _, de := range dirEntries {
		if !de.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(de.Name())
		if err != nil || pid <= 0 {
			continue
		}

		fdDir := filepath.Join(procRoot, de.Name(), "fd")
		fds, err := os.ReadDir(fdDir)
		if err != nil {
			continue
		}

		var commLoaded bool
		var comm string

		for _, fd := range fds {
			target, err := os.Readlink(filepath.Join(fdDir, fd.Name()))
			if err != nil {
				continue
			}
			inode, ok := parseSocketLinkInode(target)
			if !ok || inode == 0 {
				continue
			}
			if _, exists := owners[inode]; exists {
				continue
			}
			if !commLoaded {
				commLoaded = true
				if b, err := os.ReadFile(filepath.Join(procRoot, de.Name(), "comm")); err == nil {
					comm = strings.TrimSpace(string(b))
				}
			}
			owners[inode] = ProcSocketOwner{
				PID:     pid,
				Process: comm,
			}
		}
	}
	return owners
}

func parseSocketLinkInode(target string) (uint64, bool) {
	// Standard format: socket:[12345] or [0000]:12345
	if strings.HasPrefix(target, "socket:[") && strings.HasSuffix(target, "]") {
		raw := target[len("socket:[") : len(target)-1]
		inode, err := strconv.ParseUint(raw, 10, 64)
		return inode, err == nil
	}
	if strings.HasPrefix(target, "[0000]:") {
		raw := target[len("[0000]:"):]
		inode, err := strconv.ParseUint(raw, 10, 64)
		return inode, err == nil
	}
	return 0, false
}
