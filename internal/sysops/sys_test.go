package sysops

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/bailicode/saber/internal/cli"
)

func TestParseProcMeminfo(t *testing.T) {
	sample := `
MemTotal:       16384000 kB
MemFree:         2048000 kB
MemAvailable:    6144000 kB
Buffers:          512000 kB
Cached:          4096000 kB
SwapTotal:       4194304 kB
SwapFree:        3145728 kB
`
	mem, swap, err := parseProcMeminfo(sample)
	if err != nil {
		t.Fatalf("parseProcMeminfo error: %v", err)
	}
	if mem.TotalBytes != 16384000*1024 {
		t.Fatalf("TotalBytes = %d, want %d", mem.TotalBytes, 16384000*1024)
	}
	if mem.AvailableBytes != 6144000*1024 {
		t.Fatalf("AvailableBytes = %d, want %d", mem.AvailableBytes, 6144000*1024)
	}
	if mem.UsedBytes != (16384000-6144000)*1024 {
		t.Fatalf("UsedBytes = %d, want %d", mem.UsedBytes, (16384000-6144000)*1024)
	}
	if swap.TotalBytes != 4194304*1024 || swap.UsedBytes != (4194304-3145728)*1024 {
		t.Fatalf("unexpected swap stats: %+v", swap)
	}

	// Legacy kernel fallback without MemAvailable
	legacy := `
MemTotal:       8000000 kB
MemFree:        1000000 kB
Buffers:         500000 kB
Cached:         1500000 kB
SReclaimable:    200000 kB
Shmem:           100000 kB
SwapTotal:            0 kB
SwapFree:             0 kB
`
	mem2, swap2, err := parseProcMeminfo(legacy)
	if err != nil {
		t.Fatalf("parseProcMeminfo(legacy) error: %v", err)
	}
	wantAvail := uint64(1000000+500000+1500000+200000-100000) * 1024
	if mem2.AvailableBytes != wantAvail {
		t.Fatalf("legacy AvailableBytes = %d, want %d", mem2.AvailableBytes, wantAvail)
	}
	if swap2.TotalBytes != 0 || swap2.UsedBytes != 0 {
		t.Fatalf("expected zero swap, got %+v", swap2)
	}

	if _, _, err := parseProcMeminfo("SwapTotal: 100 kB\n"); err == nil {
		t.Fatal("expected error when MemTotal is missing")
	}
}

func TestParseProcStatAndCPUDelta(t *testing.T) {
	stat1 := "cpu  1000 100 500 8000 400 0 0 0 50 10\ncpu0 500 50 250 4000 200 0 0 0 25 5\n"
	stat2 := "cpu  1150 100 550 8650 450 0 0 0 50 10\ncpu0 575 50 275 4325 225 0 0 0 25 5\n"

	idle1, total1, err := parseProcStat(stat1)
	if err != nil {
		t.Fatalf("parseProcStat(stat1): %v", err)
	}
	// guest(50) and guest_nice(10) excluded from sum; idle = 8000 + 400 = 8400; total = 10000
	if idle1 != 8400 || total1 != 10000 {
		t.Fatalf("stat1 = (idle=%d, total=%d), want (8400, 10000)", idle1, total1)
	}

	idle2, total2, err := parseProcStat(stat2)
	if err != nil {
		t.Fatalf("parseProcStat(stat2): %v", err)
	}
	// total2 = 1150+100+550+8650+450 = 10900 (delta=900); idle2 = 9100 (delta=700); busy=200 => 22.2%
	pct := cpuDeltaPercent(idle1, total1, idle2, total2)
	if pct != 22.2 {
		t.Fatalf("cpuDeltaPercent = %.1f, want 22.2", pct)
	}
	if got := cpuDeltaPercent(100, 200, 100, 200); got != 0 {
		t.Fatalf("zero delta cpuDeltaPercent = %v, want 0", got)
	}
}

func TestParseProcHelpersAndMounts(t *testing.T) {
	up, err := parseProcUptime("12345.67 98765.43\n")
	if err != nil || up != 12345 {
		t.Fatalf("parseProcUptime = (%d, %v), want (12345, nil)", up, err)
	}

	la, err := parseProcLoadavg("0.75 1.25 0.98 2/815 4412\n")
	if err != nil || la.Load1 != 0.75 || la.Load5 != 1.25 || la.Load15 != 0.98 {
		t.Fatalf("parseProcLoadavg = (%+v, %v)", la, err)
	}

	cpuX86 := "processor\t: 0\nmodel name\t: AMD EPYC 9654 96-Core Processor\n"
	if got := parseProcCPUInfo(cpuX86); got != "AMD EPYC 9654 96-Core Processor" {
		t.Fatalf("parseProcCPUInfo(x86) = %q", got)
	}

	cpuARM := "processor\t: 0\nBogoMIPS\t: 48.00\nModel\t\t: Raspberry Pi 5 Model B Rev 1.0\n"
	if got := parseProcCPUInfo(cpuARM); got != "Raspberry Pi 5 Model B Rev 1.0" {
		t.Fatalf("parseProcCPUInfo(arm) = %q", got)
	}

	osRel := "NAME=\"Ubuntu\"\nPRETTY_NAME=\"Ubuntu 24.04.1 LTS\"\n"
	if got := parseOSReleasePrettyName(osRel); got != "Ubuntu 24.04.1 LTS" {
		t.Fatalf("parseOSReleasePrettyName = %q", got)
	}

	mounts := `
proc /proc proc rw,nosuid,nodev,noexec,relatime 0 0
sysfs /sys sysfs rw,nosuid,nodev,noexec,relatime 0 0
tmpfs /run tmpfs rw,nosuid,nodev 0 0
cgroup2 /sys/fs/cgroup cgroup2 rw 0 0
/dev/loop0 /snap/core22/1122 squashfs ro,nodev,relatime 0 0
/dev/nvme0n1p2 /var/lib/docker/btrfs ext4 rw,relatime 0 0
/dev/nvme0n1p2 / ext4 rw,relatime 0 0
/dev/sdb1 /mnt/My\040Backup xfs rw,relatime 0 0
`
	parsedMounts := parseProcMounts(mounts)
	if len(parsedMounts) != 2 {
		t.Fatalf("len(parseProcMounts) = %d, want 2: %+v", len(parsedMounts), parsedMounts)
	}
	if parsedMounts[0].MountPoint != "/" || parsedMounts[0].FSType != "ext4" {
		t.Fatalf("expected deduplicated '/' first, got %+v", parsedMounts[0])
	}
	if parsedMounts[1].MountPoint != "/mnt/My Backup" || parsedMounts[1].FSType != "xfs" {
		t.Fatalf("expected unescaped '/mnt/My Backup', got %+v", parsedMounts[1])
	}
}

func TestParseDarwinVmStatSysctlAndDfKP(t *testing.T) {
	vmSample := `Mach Virtual Memory Statistics: (page size of 16384 bytes)
Pages free:                               42150.
Pages active:                            320000.
Pages inactive:                          310000.
Pages speculative:                        12000.
Pages throttled:                              0.
Pages wired down:                        180000.
Pages purgeable:                          15000.
Pages occupied by compressor:            100000.
`
	const total32GB = 32 * 1024 * 1024 * 1024
	mem, err := parseVmStat(vmSample, total32GB)
	if err != nil {
		t.Fatalf("parseVmStat error: %v", err)
	}
	wantUsed := uint64(320000+180000+100000) * 16384
	if mem.UsedBytes != wantUsed || mem.TotalBytes != total32GB || mem.AvailableBytes != total32GB-wantUsed {
		t.Fatalf("unexpected vm_stat result: %+v (wantUsed=%d)", mem, wantUsed)
	}

	sw, err := parseDarwinSwapUsage("total = 2048.00M  used = 512.50M  free = 1535.50M  (encrypted)")
	if err != nil {
		t.Fatalf("parseDarwinSwapUsage: %v", err)
	}
	if sw.TotalBytes != 2048<<20 || sw.UsedBytes != uint64(512.5*float64(1<<20)) {
		t.Fatalf("unexpected darwin swap: %+v", sw)
	}

	la, err := parseDarwinLoadavg("{ 2.15 1.80 1.44 }")
	if err != nil || la.Load1 != 2.15 || la.Load5 != 1.80 || la.Load15 != 1.44 {
		t.Fatalf("parseDarwinLoadavg = (%+v, %v)", la, err)
	}

	now := time.Unix(1735203600, 0)
	up, err := parseDarwinBoottime("{ sec = 1735200000, usec = 54321 } Thu Dec 26", now)
	if err != nil || up != 3600 {
		t.Fatalf("parseDarwinBoottime = (%d, %v), want (3600, nil)", up, err)
	}

	dfSample := `Filesystem                        1024-blocks      Used Available Capacity  Mounted on
/dev/disk3s1s1                      971350180  15234560 720115620     3%    /
devfs                                     210       210         0   100%    /dev
/dev/disk3s6                        971350180   2097152 720115620     1%    /System/Volumes/VM
/dev/disk3s5                        971350180 234000000 720115620    25%    /System/Volumes/Data
map auto_home                               0         0         0   100%    /System/Volumes/Data/home
/dev/disk4s2                        500000000 450000000  50000000    90%    /Volumes/External SSD
`
	disks, err := parseDfKP(dfSample)
	if err != nil {
		t.Fatalf("parseDfKP error: %v", err)
	}
	if len(disks) != 3 {
		t.Fatalf("len(disks) = %d, want 3: %+v", len(disks), disks)
	}
	if disks[0].Mount != "/" || disks[1].Mount != "/System/Volumes/Data" || disks[2].Mount != "/Volumes/External SSD" {
		t.Fatalf("unexpected mounts: %+v", disks)
	}
	if disks[2].TotalBytes != 500000000*1024 || disks[2].UsedBytes != 450000000*1024 {
		t.Fatalf("unexpected External SSD sizes: %+v", disks[2])
	}
}

func TestParsePageFileInfo(t *testing.T) {
	// Two chained entries (32-byte stride): 1000/250 pages and 500/100 pages.
	buf := make([]byte, 64)
	put := func(off int, v uint32) { binary.LittleEndian.PutUint32(buf[off:], v) }
	put(0, 32)
	put(4, 1000)
	put(8, 250)
	put(32, 0)
	put(36, 500)
	put(40, 100)
	total, used, ok := parsePageFileInfo(buf)
	if !ok || total != 1500 || used != 350 {
		t.Fatalf("parsePageFileInfo = (%d, %d, %v), want (1500, 350, true)", total, used, ok)
	}
	// Corrupt offset pointing past buffer end.
	put(0, 200)
	if _, _, ok := parsePageFileInfo(buf); ok {
		t.Fatal("expected failure on out-of-range NextEntryOffset")
	}
	if _, _, ok := parsePageFileInfo(buf[:8]); ok {
		t.Fatal("expected failure on short buffer")
	}
}

func TestSysCommandLiveTextJSONAndValidation(t *testing.T) {
	// Text mode
	root := cli.NewRootCmd()
	var outBuf, errBuf bytes.Buffer
	root.SetOut(&outBuf)
	root.SetErr(&errBuf)
	root.SetArgs([]string{"sys"})
	if err := root.Execute(); err != nil {
		t.Fatalf("saber sys failed: %v", err)
	}
	text := outBuf.String()
	for _, want := range []string{"Hostname", "OS / Arch", "CPU Usage", "Memory"} {
		if !strings.Contains(text, want) {
			t.Fatalf("saber sys output missing %q:\n%s", want, text)
		}
	}

	// JSON mode with custom --disk-warn
	rootJSON := cli.NewRootCmd()
	outBuf.Reset()
	errBuf.Reset()
	rootJSON.SetOut(&outBuf)
	rootJSON.SetErr(&errBuf)
	rootJSON.SetArgs([]string{"sys", "--disk-warn", "50", "--json"})
	if err := rootJSON.Execute(); err != nil {
		t.Fatalf("saber sys --json failed: %v", err)
	}
	var snap HostSnapshot
	if err := json.Unmarshal(outBuf.Bytes(), &snap); err != nil {
		t.Fatalf("invalid sys JSON: %v\n%s", err, outBuf.String())
	}
	if snap.OS == "" || snap.Arch == "" || snap.LogicalCores <= 0 || snap.Memory.TotalBytes == 0 {
		t.Fatalf("incomplete HostSnapshot: %+v", snap)
	}
	if snap.DiskWarnPercent != 50 {
		t.Fatalf("DiskWarnPercent = %v, want 50", snap.DiskWarnPercent)
	}

	// Invalid --disk-warn -> ExitUsage (2)
	rootBad := cli.NewRootCmd()
	rootBad.SetOut(&bytes.Buffer{})
	rootBad.SetErr(&bytes.Buffer{})
	rootBad.SetArgs([]string{"sys", "--disk-warn", "120"})
	err := rootBad.Execute()
	if got := cli.ExitCode(err); got != cli.ExitUsage {
		t.Fatalf("invalid --disk-warn ExitCode = %d (%v), want %d", got, err, cli.ExitUsage)
	}
}
