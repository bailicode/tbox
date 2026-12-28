//go:build linux

package sysops

import (
	"context"
	"fmt"
	"io"
	"os"
	"runtime"
	"time"

	"golang.org/x/sys/unix"

	"github.com/bailicode/saber/internal/cli"
)

func collectHostSnapshot(ctx context.Context, _ float64, opts *cli.GlobalOptions, errW io.Writer) (HostSnapshot, error) {
	hostname, _ := os.Hostname()
	snap := HostSnapshot{
		Hostname:     hostname,
		OS:           runtime.GOOS,
		Arch:         runtime.GOARCH,
		OSVersion:    queryLinuxOSVersion(),
		LogicalCores: runtime.NumCPU(),
	}

	if b, err := os.ReadFile("/proc/cpuinfo"); err == nil {
		snap.CPUModel = parseProcCPUInfo(string(b))
	}
	if b, err := os.ReadFile("/proc/uptime"); err == nil {
		if up, err := parseProcUptime(string(b)); err == nil {
			snap.UptimeSeconds = up
		}
	}
	if b, err := os.ReadFile("/proc/loadavg"); err == nil {
		if la, err := parseProcLoadavg(string(b)); err == nil {
			snap.LoadAvg = la
		}
	}

	memRaw, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return HostSnapshot{}, fmt.Errorf("read /proc/meminfo: %w", err)
	}
	mem, swap, err := parseProcMeminfo(string(memRaw))
	if err != nil {
		return HostSnapshot{}, err
	}
	snap.Memory = mem
	snap.Swap = swap

	snap.CPUUsagePercent = sampleLinuxCPUPercent(ctx)
	snap.Disks = queryLinuxDisks(opts, errW)

	return snap, nil
}

func queryLinuxOSVersion() string {
	var kernel string
	var uts unix.Utsname
	if err := unix.Uname(&uts); err == nil {
		kernel = unix.ByteSliceToString(uts.Release[:])
	}
	var pretty string
	if b, err := os.ReadFile("/etc/os-release"); err == nil {
		pretty = parseOSReleasePrettyName(string(b))
	}
	if pretty != "" && kernel != "" {
		return fmt.Sprintf("%s (Linux %s)", pretty, kernel)
	}
	if pretty != "" {
		return pretty
	}
	if kernel != "" {
		return "Linux " + kernel
	}
	return "Linux"
}

func sampleLinuxCPUPercent(ctx context.Context) float64 {
	b1, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0
	}
	idle1, total1, err := parseProcStat(string(b1))
	if err != nil {
		return 0
	}

	timer := time.NewTimer(120 * time.Millisecond)
	select {
	case <-ctx.Done():
		timer.Stop()
		return 0
	case <-timer.C:
	}

	b2, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0
	}
	idle2, total2, err := parseProcStat(string(b2))
	if err != nil {
		return 0
	}
	return cpuDeltaPercent(idle1, total1, idle2, total2)
}

func queryLinuxDisks(opts *cli.GlobalOptions, errW io.Writer) []DiskStats {
	raw, err := os.ReadFile("/proc/mounts")
	if err != nil {
		return nil
	}
	entries := parseProcMounts(string(raw))
	var disks []DiskStats

	for _, e := range entries {
		var st unix.Statfs_t
		if err := unix.Statfs(e.MountPoint, &st); err != nil {
			opts.Debugf(errW, "statfs %s: %v", e.MountPoint, err)
			continue
		}
		if st.Blocks == 0 || st.Bsize <= 0 {
			continue
		}
		bsize := uint64(st.Bsize)
		total := uint64(st.Blocks) * bsize
		freeAll := uint64(st.Bfree) * bsize
		freeAvail := uint64(st.Bavail) * bsize
		var used uint64
		if total > freeAll {
			used = total - freeAll
		}
		disks = append(disks, DiskStats{
			Mount:      e.MountPoint,
			Filesystem: e.FSType,
			TotalBytes: total,
			UsedBytes:  used,
			FreeBytes:  freeAvail,
		})
	}
	return disks
}
