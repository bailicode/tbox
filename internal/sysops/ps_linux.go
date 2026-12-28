//go:build linux

package sysops

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	"golang.org/x/sys/unix"
)

func listProcessesOS(ctx context.Context) ([]ProcessInfo, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, fmt.Errorf("read /proc: %w", err)
	}

	var sysTotal1 uint64
	if b, err := os.ReadFile("/proc/stat"); err == nil {
		_, sysTotal1, _ = parseProcStat(string(b))
	}

	var uptimeSec uint64
	if b, err := os.ReadFile("/proc/uptime"); err == nil {
		uptimeSec, _ = parseProcUptime(string(b))
	}

	type trackedTicks struct {
		ticks     uint64
		startTime uint64
	}
	ticks1 := make(map[int]trackedTicks, len(entries))
	procs := make([]ProcessInfo, 0, len(entries))

	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 {
			continue
		}
		procDir := filepath.Join("/proc", e.Name())
		statBytes, err := os.ReadFile(filepath.Join(procDir, "stat"))
		if err != nil {
			continue
		}
		rec, err := parseLinuxProcStat(string(statBytes))
		if err != nil {
			continue
		}

		var rss uint64
		if statusBytes, err := os.ReadFile(filepath.Join(procDir, "status")); err == nil {
			rss = parseLinuxProcStatusRSS(string(statusBytes))
		}
		cmdBytes, _ := os.ReadFile(filepath.Join(procDir, "cmdline"))
		cmdStr := parseLinuxCmdline(cmdBytes, rec.Comm)

		ticks1[pid] = trackedTicks{
			ticks:     rec.UTime + rec.STime,
			startTime: rec.StartTime,
		}

		procs = append(procs, ProcessInfo{
			PID:         rec.PID,
			PPID:        rec.PPID,
			Name:        rec.Comm,
			MemoryBytes: rss,
			State:       rec.State,
			Command:     cmdStr,
		})
	}

	// Brief 40ms delta sample across /proc/stat and /proc/<pid>/stat for live CPU%.
	numCPU := float64(runtime.NumCPU())
	if numCPU < 1 {
		numCPU = 1
	}
	sampled := false
	if sysTotal1 > 0 && len(procs) > 0 && ctx.Err() == nil {
		timer := time.NewTimer(40 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
		case <-timer.C:
			if b2, err := os.ReadFile("/proc/stat"); err == nil {
				if _, sysTotal2, err := parseProcStat(string(b2)); err == nil && sysTotal2 > sysTotal1 {
					sysDelta := sysTotal2 - sysTotal1
					sampled = true
					for i := range procs {
						t1, ok := ticks1[procs[i].PID]
						if !ok {
							continue
						}
						sb, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(procs[i].PID), "stat"))
						if err != nil {
							continue
						}
						rec2, err := parseLinuxProcStat(string(sb))
						if err != nil {
							continue
						}
						t2 := rec2.UTime + rec2.STime
						if t2 > t1.ticks {
							procs[i].CPUPercent = clampPercent(float64(t2-t1.ticks) * 100 * numCPU / float64(sysDelta))
						}
					}
				}
			}
		}
	}

	// Fallback lifetime CPU% if delta sample wasn't taken.
	if !sampled && uptimeSec > 0 {
		const clockHz = 100
		uptimeTicks := uptimeSec * clockHz
		for i := range procs {
			t1, ok := ticks1[procs[i].PID]
			if !ok || uptimeTicks <= t1.startTime {
				continue
			}
			elapsed := uptimeTicks - t1.startTime
			if elapsed > 0 {
				procs[i].CPUPercent = clampPercent(float64(t1.ticks) * 100 / float64(elapsed))
			}
		}
	}

	return procs, nil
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
