//go:build windows

package sysops

import (
	"context"
	"fmt"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modPsapi                 = windows.NewLazySystemDLL("psapi.dll")
	procGetProcessMemoryInfo = modPsapi.NewProc("GetProcessMemoryInfo")
)

type processMemoryCounters struct {
	CB                         uint32
	PageFaultCount             uint32
	PeakWorkingSetSize         uintptr
	WorkingSetSize             uintptr
	QuotaPeakPagedPoolUsage    uintptr
	QuotaPagedPoolUsage        uintptr
	QuotaPeakNonPagedPoolUsage uintptr
	QuotaNonPagedPoolUsage     uintptr
	PagefileUsage              uintptr
	PeakPagefileUsage          uintptr
}

func listProcessesOS(ctx context.Context) ([]ProcessInfo, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, fmt.Errorf("CreateToolhelp32Snapshot: %w", err)
	}
	defer func() { _ = windows.CloseHandle(snap) }()

	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	if err := windows.Process32First(snap, &pe); err != nil {
		return nil, fmt.Errorf("Process32First: %w", err)
	}

	var procs []ProcessInfo
	procTicks1 := make(map[uint32]uint64, 256)
	_, sysTotal1, hasSys1 := readWindowsSystemTimes()

	for {
		pid := pe.ProcessID
		name := windows.UTF16ToString(pe.ExeFile[:])
		info := ProcessInfo{
			PID:     int(pid),
			PPID:    int(pe.ParentProcessID),
			Name:    name,
			State:   "running",
			Command: name,
		}

		if pid > 0 {
			if h, openErr := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid); openErr == nil {
				info.MemoryBytes = queryWinProcessRSS(h)
				if imgPath := queryWinProcessImagePath(h); imgPath != "" {
					info.Command = imgPath
				}
				if ticks, ok := queryWinProcessTicks(h); ok {
					procTicks1[pid] = ticks
				}
				_ = windows.CloseHandle(h)
			}
		}

		procs = append(procs, info)
		if err := windows.Process32Next(snap, &pe); err != nil {
			break
		}
	}

	// Brief 40ms delta sample to populate CPU% for accessible processes.
	if hasSys1 && len(procTicks1) > 0 && ctx.Err() == nil {
		timer := time.NewTimer(40 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
		case <-timer.C:
			if _, sysTotal2, hasSys2 := readWindowsSystemTimes(); hasSys2 && sysTotal2 > sysTotal1 {
				sysDelta := sysTotal2 - sysTotal1
				for i := range procs {
					pid := uint32(procs[i].PID)
					t1, tracked := procTicks1[pid]
					if !tracked {
						continue
					}
					if h, openErr := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid); openErr == nil {
						if t2, ok := queryWinProcessTicks(h); ok && t2 > t1 {
							procs[i].CPUPercent = clampPercent(float64(t2-t1) * 100 / float64(sysDelta))
						}
						_ = windows.CloseHandle(h)
					}
				}
			}
		}
	}

	return procs, nil
}

func queryWinProcessRSS(h windows.Handle) uint64 {
	var pmc processMemoryCounters
	pmc.CB = uint32(unsafe.Sizeof(pmc))
	r1, _, _ := procGetProcessMemoryInfo.Call(
		uintptr(h),
		uintptr(unsafe.Pointer(&pmc)),
		uintptr(pmc.CB),
	)
	if r1 == 0 {
		return 0
	}
	return uint64(pmc.WorkingSetSize)
}

func queryWinProcessImagePath(h windows.Handle) string {
	var buf [1024]uint16
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err != nil || size == 0 {
		return ""
	}
	return windows.UTF16ToString(buf[:size])
}

func queryWinProcessTicks(h windows.Handle) (uint64, bool) {
	var createFT, exitFT, kernelFT, userFT windows.Filetime
	if err := windows.GetProcessTimes(h, &createFT, &exitFT, &kernelFT, &userFT); err != nil {
		return 0, false
	}
	k := uint64(kernelFT.HighDateTime)<<32 | uint64(kernelFT.LowDateTime)
	u := uint64(userFT.HighDateTime)<<32 | uint64(userFT.LowDateTime)
	return k + u, true
}

func killProcessOS(_ context.Context, pid int, force bool) (string, error) {
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		return "", fmt.Errorf("OpenProcess(%d): %w", pid, err)
	}
	defer func() { _ = windows.CloseHandle(h) }()

	if err := windows.TerminateProcess(h, 1); err != nil {
		return "", fmt.Errorf("TerminateProcess(%d): %w", pid, err)
	}
	if force {
		return "TerminateProcess (force)", nil
	}
	return "TerminateProcess", nil
}
