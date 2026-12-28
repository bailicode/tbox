//go:build windows

package sysops

import (
	"context"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/bailicode/saber/internal/cli"
)

var (
	modKernel32                 = windows.NewLazySystemDLL("kernel32.dll")
	procGlobalMemoryStatusEx    = modKernel32.NewProc("GlobalMemoryStatusEx")
	procGetTickCount64          = modKernel32.NewProc("GetTickCount64")
	procGetSystemTimes          = modKernel32.NewProc("GetSystemTimes")
	procGetLogicalDriveStringsW = modKernel32.NewProc("GetLogicalDriveStringsW")
	procGetDriveTypeW           = modKernel32.NewProc("GetDriveTypeW")
	procGetDiskFreeSpaceExW     = modKernel32.NewProc("GetDiskFreeSpaceExW")
	procGetVolumeInformationW   = modKernel32.NewProc("GetVolumeInformationW")
)

type memoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

func collectHostSnapshot(ctx context.Context, _ float64, opts *cli.GlobalOptions, errW io.Writer) (HostSnapshot, error) {
	hostname, _ := os.Hostname()
	snap := HostSnapshot{
		Hostname:     hostname,
		OS:           runtime.GOOS,
		Arch:         runtime.GOARCH,
		OSVersion:    queryWindowsOSVersion(),
		CPUModel:     queryWindowsCPUModel(),
		LogicalCores: runtime.NumCPU(),
	}

	tickMs, _, _ := procGetTickCount64.Call()
	snap.UptimeSeconds = uint64(tickMs) / 1000

	mem, swap, err := queryWindowsMemory()
	if err != nil {
		return HostSnapshot{}, fmt.Errorf("query memory: %w", err)
	}
	snap.Memory = mem
	snap.Swap = swap

	snap.CPUUsagePercent = sampleWindowsCPUPercent(ctx)
	snap.Disks = queryWindowsDisks(opts, errW)

	return snap, nil
}

func queryWindowsOSVersion() string {
	ver := windows.RtlGetVersion()
	var productName, displayVersion string

	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion`, registry.QUERY_VALUE); err == nil {
		productName, _, _ = k.GetStringValue("ProductName")
		displayVersion, _, _ = k.GetStringValue("DisplayVersion")
		_ = k.Close()
	}

	if ver != nil && ver.MajorVersion == 10 && ver.BuildNumber >= 22000 && strings.Contains(productName, "Windows 10") {
		productName = strings.Replace(productName, "Windows 10", "Windows 11", 1)
	}

	if productName != "" && ver != nil {
		if displayVersion != "" {
			return fmt.Sprintf("%s %s (Build %d)", productName, displayVersion, ver.BuildNumber)
		}
		return fmt.Sprintf("%s (Build %d)", productName, ver.BuildNumber)
	}
	if ver != nil {
		return fmt.Sprintf("Windows %d.%d (Build %d)", ver.MajorVersion, ver.MinorVersion, ver.BuildNumber)
	}
	return "Windows"
}

func queryWindowsCPUModel() string {
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\CentralProcessor\0`, registry.QUERY_VALUE); err == nil {
		name, _, err := k.GetStringValue("ProcessorNameString")
		_ = k.Close()
		if err == nil && strings.TrimSpace(name) != "" {
			return strings.TrimSpace(name)
		}
	}
	return strings.TrimSpace(os.Getenv("PROCESSOR_IDENTIFIER"))
}

func queryWindowsMemory() (MemStats, SwapStats, error) {
	var ms memoryStatusEx
	ms.Length = uint32(unsafe.Sizeof(ms))
	r1, _, callErr := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&ms)))
	if r1 == 0 {
		return MemStats{}, SwapStats{}, callErr
	}

	avail := ms.AvailPhys
	if avail > ms.TotalPhys {
		avail = ms.TotalPhys
	}
	used := ms.TotalPhys - avail
	mem := MemStats{
		TotalBytes:     ms.TotalPhys,
		UsedBytes:      used,
		AvailableBytes: avail,
	}

	if swap, ok := queryWindowsPageFiles(); ok {
		return mem, swap, nil
	}

	// Fallback approximation from commit charge when page file info is unavailable.
	var swap SwapStats
	if ms.TotalPageFile > ms.TotalPhys {
		swapTotal := ms.TotalPageFile - ms.TotalPhys
		var totalCommitted uint64
		if ms.TotalPageFile > ms.AvailPageFile {
			totalCommitted = ms.TotalPageFile - ms.AvailPageFile
		}
		var swapUsed uint64
		if totalCommitted > used {
			swapUsed = totalCommitted - used
		}
		if swapUsed > swapTotal {
			swapUsed = swapTotal
		}
		swap = SwapStats{
			TotalBytes: swapTotal,
			UsedBytes:  swapUsed,
			FreeBytes:  swapTotal - swapUsed,
		}
	}

	return mem, swap, nil
}

// systemPageFileInformation is SYSTEM_INFORMATION_CLASS value 18.
const systemPageFileInformation = 18

// queryWindowsPageFiles sums exact page file size/usage across all page files
// via NtQuerySystemInformation(SystemPageFileInformation).
func queryWindowsPageFiles() (SwapStats, bool) {
	buf := make([]byte, 64*1024)
	var retLen uint32
	if err := windows.NtQuerySystemInformation(systemPageFileInformation, unsafe.Pointer(&buf[0]), uint32(len(buf)), &retLen); err != nil {
		return SwapStats{}, false
	}
	if retLen == 0 {
		// No page file configured.
		return SwapStats{}, true
	}
	totalPages, usedPages, ok := parsePageFileInfo(buf[:min(int(retLen), len(buf))])
	if !ok {
		return SwapStats{}, false
	}
	pageSize := uint64(os.Getpagesize())
	total := totalPages * pageSize
	used := usedPages * pageSize
	if used > total {
		used = total
	}
	return SwapStats{TotalBytes: total, UsedBytes: used, FreeBytes: total - used}, true
}

func readWindowsSystemTimes() (idle, total uint64, ok bool) {
	var ftIdle, ftKernel, ftUser windows.Filetime
	r1, _, _ := procGetSystemTimes.Call(
		uintptr(unsafe.Pointer(&ftIdle)),
		uintptr(unsafe.Pointer(&ftKernel)),
		uintptr(unsafe.Pointer(&ftUser)),
	)
	if r1 == 0 {
		return 0, 0, false
	}
	idleTicks := uint64(ftIdle.HighDateTime)<<32 | uint64(ftIdle.LowDateTime)
	kernelTicks := uint64(ftKernel.HighDateTime)<<32 | uint64(ftKernel.LowDateTime)
	userTicks := uint64(ftUser.HighDateTime)<<32 | uint64(ftUser.LowDateTime)
	return idleTicks, kernelTicks + userTicks, true
}

func sampleWindowsCPUPercent(ctx context.Context) float64 {
	idle1, total1, ok := readWindowsSystemTimes()
	if !ok {
		return 0
	}
	timer := time.NewTimer(120 * time.Millisecond)
	select {
	case <-ctx.Done():
		timer.Stop()
		return 0
	case <-timer.C:
	}
	idle2, total2, ok := readWindowsSystemTimes()
	if !ok {
		return 0
	}
	return cpuDeltaPercent(idle1, total1, idle2, total2)
}

func queryWindowsDisks(opts *cli.GlobalOptions, errW io.Writer) []DiskStats {
	buf := make([]uint16, 512)
	n, _, _ := procGetLogicalDriveStringsW.Call(
		uintptr(len(buf)-1),
		uintptr(unsafe.Pointer(&buf[0])),
	)
	if n == 0 {
		return nil
	}
	if int(n) >= len(buf) {
		buf = make([]uint16, n+2)
		n, _, _ = procGetLogicalDriveStringsW.Call(
			uintptr(len(buf)-1),
			uintptr(unsafe.Pointer(&buf[0])),
		)
	}

	roots := splitUTF16MultiSZ(buf[:n])
	var disks []DiskStats

	for _, root := range roots {
		rootPtr, err := windows.UTF16PtrFromString(root)
		if err != nil {
			continue
		}
		driveType, _, _ := procGetDriveTypeW.Call(uintptr(unsafe.Pointer(rootPtr)))
		switch uint32(driveType) {
		case windows.DRIVE_FIXED, windows.DRIVE_REMOVABLE, windows.DRIVE_REMOTE, windows.DRIVE_RAMDISK:
		default:
			continue
		}

		var freeAvail, totalBytes, totalFree uint64
		r1, _, spaceErr := procGetDiskFreeSpaceExW.Call(
			uintptr(unsafe.Pointer(rootPtr)),
			uintptr(unsafe.Pointer(&freeAvail)),
			uintptr(unsafe.Pointer(&totalBytes)),
			uintptr(unsafe.Pointer(&totalFree)),
		)
		if r1 == 0 || totalBytes == 0 {
			opts.Debugf(errW, "skipping drive %s: %v", root, spaceErr)
			continue
		}

		var fsNameBuf [64]uint16
		var volNameBuf [128]uint16
		var fsName string
		vr, _, _ := procGetVolumeInformationW.Call(
			uintptr(unsafe.Pointer(rootPtr)),
			uintptr(unsafe.Pointer(&volNameBuf[0])),
			uintptr(len(volNameBuf)),
			0,
			0,
			0,
			uintptr(unsafe.Pointer(&fsNameBuf[0])),
			uintptr(len(fsNameBuf)),
		)
		if vr != 0 {
			fsName = windows.UTF16ToString(fsNameBuf[:])
		}

		var usedBytes uint64
		if totalBytes > totalFree {
			usedBytes = totalBytes - totalFree
		}

		disks = append(disks, DiskStats{
			Mount:      strings.TrimRight(root, `\`),
			Filesystem: fsName,
			TotalBytes: totalBytes,
			UsedBytes:  usedBytes,
			FreeBytes:  freeAvail,
		})
	}
	return disks
}

func splitUTF16MultiSZ(buf []uint16) []string {
	var res []string
	start := 0
	for i, v := range buf {
		if v == 0 {
			if i > start {
				res = append(res, windows.UTF16ToString(buf[start:i]))
			}
			start = i + 1
		}
	}
	if start < len(buf) {
		s := windows.UTF16ToString(buf[start:])
		if s != "" {
			res = append(res, s)
		}
	}
	return res
}
