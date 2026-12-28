//go:build darwin

package sysops

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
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
		OSVersion:    queryDarwinOSVersion(),
		CPUModel:     queryDarwinCPUModel(),
		LogicalCores: runtime.NumCPU(),
	}

	if bootRaw, err := runDarwinCmd(ctx, "sysctl", "-n", "kern.boottime"); err == nil {
		if up, err := parseDarwinBoottime(bootRaw, time.Now()); err == nil {
			snap.UptimeSeconds = up
		}
	}
	if loadRaw, err := runDarwinCmd(ctx, "sysctl", "-n", "vm.loadavg"); err == nil {
		if la, err := parseDarwinLoadavg(loadRaw); err == nil {
			snap.LoadAvg = la
		}
	}

	totalMem, err := unix.SysctlUint64("hw.memsize")
	if err != nil || totalMem == 0 {
		return HostSnapshot{}, fmt.Errorf("sysctl hw.memsize: %w", err)
	}
	if vmRaw, err := runDarwinCmd(ctx, "vm_stat"); err == nil {
		if mem, err := parseVmStat(vmRaw, totalMem); err == nil {
			snap.Memory = mem
		}
	}
	if snap.Memory.TotalBytes == 0 {
		snap.Memory.TotalBytes = totalMem
	}

	if swapRaw, err := runDarwinCmd(ctx, "sysctl", "-n", "vm.swapusage"); err == nil {
		if sw, err := parseDarwinSwapUsage(swapRaw); err == nil {
			snap.Swap = sw
		}
	}

	snap.CPUUsagePercent = queryDarwinCPUPercent(ctx, snap.LogicalCores)

	if dfRaw, err := runDarwinCmd(ctx, "df", "-kP"); err == nil {
		if disks, err := parseDfKP(dfRaw); err == nil {
			for i := range disks {
				var st unix.Statfs_t
				if err := unix.Statfs(disks[i].Mount, &st); err == nil {
					if fsType := unix.ByteSliceToString(st.Fstypename[:]); fsType != "" {
						disks[i].Filesystem = fsType
					}
				}
			}
			snap.Disks = disks
		}
	} else {
		opts.Debugf(errW, "df -kP failed: %v", err)
	}

	return snap, nil
}

func queryDarwinOSVersion() string {
	prodVer, _ := unix.Sysctl("kern.osproductversion")
	kernRel, _ := unix.Sysctl("kern.osrelease")
	prodVer = strings.TrimSpace(prodVer)
	kernRel = strings.TrimSpace(kernRel)
	if prodVer != "" && kernRel != "" {
		return fmt.Sprintf("macOS %s (Darwin %s)", prodVer, kernRel)
	}
	if prodVer != "" {
		return "macOS " + prodVer
	}
	if kernRel != "" {
		return "Darwin " + kernRel
	}
	return "macOS"
}

func queryDarwinCPUModel() string {
	if brand, err := unix.Sysctl("machdep.cpu.brand_string"); err == nil && strings.TrimSpace(brand) != "" {
		return strings.TrimSpace(brand)
	}
	if model, err := unix.Sysctl("hw.model"); err == nil && strings.TrimSpace(model) != "" {
		return strings.TrimSpace(model)
	}
	return "Apple Silicon"
}

func queryDarwinCPUPercent(ctx context.Context, cores int) float64 {
	raw, err := runDarwinCmd(ctx, "ps", "-A", "-o", "%cpu=")
	if err != nil {
		return 0
	}
	var sum float64
	for _, tok := range strings.Fields(raw) {
		if v, err := strconv.ParseFloat(tok, 64); err == nil && v > 0 {
			sum += v
		}
	}
	if cores <= 0 {
		cores = 1
	}
	return clampPercent(sum / float64(cores))
}

func runDarwinCmd(ctx context.Context, name string, args ...string) (string, error) {
	c := exec.CommandContext(ctx, name, args...)
	out, err := c.Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}
