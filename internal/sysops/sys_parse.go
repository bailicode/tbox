package sysops

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// parseProcMeminfo parses Linux /proc/meminfo text into MemStats and SwapStats.
func parseProcMeminfo(content string) (MemStats, SwapStats, error) {
	vals := make(map[string]uint64)
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		colon := strings.IndexByte(line, ':')
		if colon <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:colon])
		rest := strings.Fields(strings.TrimSpace(line[colon+1:]))
		if len(rest) == 0 {
			continue
		}
		num, err := strconv.ParseUint(rest[0], 10, 64)
		if err != nil {
			continue
		}
		if len(rest) >= 2 && strings.EqualFold(rest[1], "kb") {
			num *= 1024
		}
		vals[key] = num
	}

	memTotal, ok := vals["MemTotal"]
	if !ok || memTotal == 0 {
		return MemStats{}, SwapStats{}, fmt.Errorf("MemTotal not found in /proc/meminfo")
	}

	avail, hasAvail := vals["MemAvailable"]
	if !hasAvail {
		avail = vals["MemFree"] + vals["Buffers"] + vals["Cached"] + vals["SReclaimable"]
		if shmem := vals["Shmem"]; avail > shmem {
			avail -= shmem
		}
	}
	if avail > memTotal {
		avail = memTotal
	}
	used := memTotal - avail

	mem := MemStats{
		TotalBytes:     memTotal,
		UsedBytes:      used,
		AvailableBytes: avail,
	}

	swapTotal := vals["SwapTotal"]
	swapFree := vals["SwapFree"]
	if swapFree > swapTotal {
		swapFree = swapTotal
	}
	swap := SwapStats{
		TotalBytes: swapTotal,
		UsedBytes:  swapTotal - swapFree,
		FreeBytes:  swapFree,
	}

	return mem, swap, nil
}

// parseProcStat parses the aggregate "cpu " row from Linux /proc/stat and returns (idle, total) ticks.
func parseProcStat(content string) (uint64, uint64, error) {
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "cpu ") && !strings.HasPrefix(line, "cpu\t") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 5 {
			return 0, 0, fmt.Errorf("malformed cpu line in /proc/stat: %q", line)
		}
		// Sum up to 8 standard fields: user, nice, system, idle, iowait, irq, softirq, steal.
		// (guest and guest_nice are already accounted for in user and nice.)
		limit := len(fields)
		if limit > 9 {
			limit = 9
		}
		var nums [8]uint64
		var total uint64
		for i := 1; i < limit; i++ {
			v, err := strconv.ParseUint(fields[i], 10, 64)
			if err != nil {
				return 0, 0, fmt.Errorf("invalid tick value %q in /proc/stat: %w", fields[i], err)
			}
			nums[i-1] = v
			total += v
		}
		idle := nums[3] + nums[4] // idle + iowait
		return idle, total, nil
	}
	return 0, 0, fmt.Errorf("aggregate cpu line not found in /proc/stat")
}

func cpuDeltaPercent(idle1, total1, idle2, total2 uint64) float64 {
	if total2 <= total1 {
		return 0
	}
	totalDelta := total2 - total1
	var idleDelta uint64
	if idle2 > idle1 {
		idleDelta = idle2 - idle1
	}
	if idleDelta >= totalDelta {
		return 0
	}
	busy := totalDelta - idleDelta
	return clampPercent(float64(busy) * 100 / float64(totalDelta))
}

func parseProcUptime(content string) (uint64, error) {
	fields := strings.Fields(content)
	if len(fields) == 0 {
		return 0, fmt.Errorf("empty /proc/uptime")
	}
	f, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || f < 0 {
		return 0, fmt.Errorf("invalid /proc/uptime %q: %w", fields[0], err)
	}
	return uint64(f), nil
}

func parseProcLoadavg(content string) (*LoadAvg, error) {
	fields := strings.Fields(content)
	if len(fields) < 3 {
		return nil, fmt.Errorf("malformed /proc/loadavg: %q", content)
	}
	l1, err1 := strconv.ParseFloat(fields[0], 64)
	l5, err2 := strconv.ParseFloat(fields[1], 64)
	l15, err3 := strconv.ParseFloat(fields[2], 64)
	if err1 != nil || err2 != nil || err3 != nil {
		return nil, fmt.Errorf("invalid numbers in /proc/loadavg: %q", content)
	}
	return &LoadAvg{Load1: l1, Load5: l5, Load15: l15}, nil
}

func parseProcCPUInfo(content string) string {
	var fallback string
	for _, line := range strings.Split(content, "\n") {
		colon := strings.IndexByte(line, ':')
		if colon <= 0 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(line[:colon]))
		val := strings.TrimSpace(line[colon+1:])
		if val == "" {
			continue
		}
		switch key {
		case "model name", "cpu model":
			return val
		case "model", "hardware", "processor":
			if fallback == "" {
				// Ignore purely numeric processor indices like "processor : 0".
				if _, err := strconv.Atoi(val); err != nil {
					fallback = val
				}
			}
		}
	}
	return fallback
}

func parseOSReleasePrettyName(content string) string {
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "PRETTY_NAME=") {
			val := strings.TrimPrefix(line, "PRETTY_NAME=")
			return strings.Trim(val, `"'`)
		}
	}
	return ""
}

type procMountEntry struct {
	Device     string
	MountPoint string
	FSType     string
}

func parseProcMounts(content string) []procMountEntry {
	var out []procMountEntry
	seenDevices := make(map[string]int)

	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		dev := unescapeMountOctal(fields[0])
		mnt := unescapeMountOctal(fields[1])
		fsType := fields[2]

		if isPseudoFS(fsType) {
			continue
		}
		if strings.HasPrefix(mnt, "/proc/") || strings.HasPrefix(mnt, "/sys/") || strings.HasPrefix(mnt, "/dev/") || mnt == "/dev" {
			continue
		}

		if strings.HasPrefix(dev, "/dev/") {
			if idx, exists := seenDevices[dev]; exists {
				// Keep the shorter canonical mount point (e.g. "/" over a bind mount).
				if len(mnt) < len(out[idx].MountPoint) {
					out[idx] = procMountEntry{Device: dev, MountPoint: mnt, FSType: fsType}
				}
				continue
			}
			seenDevices[dev] = len(out)
		}

		out = append(out, procMountEntry{
			Device:     dev,
			MountPoint: mnt,
			FSType:     fsType,
		})
	}
	return out
}

func isPseudoFS(fsType string) bool {
	fs := strings.ToLower(strings.TrimSpace(fsType))
	if fs == "" || strings.HasPrefix(fs, "cgroup") || strings.HasPrefix(fs, "fuse.portal") {
		return true
	}
	switch fs {
	case "proc", "sysfs", "tmpfs", "devtmpfs", "devpts", "squashfs",
		"mqueue", "hugetlbfs", "pstore", "securityfs", "debugfs",
		"tracefs", "configfs", "fusectl", "autofs", "binfmt_misc",
		"efivarfs", "bpf", "nsfs", "ramfs", "rpc_pipefs", "devfs",
		"selinuxfs", "systemd-1", "iso9660":
		return true
	default:
		return false
	}
}

func unescapeMountOctal(s string) string {
	if !strings.ContainsRune(s, '\\') {
		return s
	}
	replacer := strings.NewReplacer(
		`\040`, " ",
		`\011`, "\t",
		`\012`, "\n",
		`\134`, `\`,
	)
	return replacer.Replace(s)
}

// parseVmStat parses macOS `vm_stat` output combined with total physical memory bytes.
func parseVmStat(content string, totalMem uint64) (MemStats, error) {
	if totalMem == 0 {
		return MemStats{}, fmt.Errorf("totalMem must be > 0")
	}

	var pageSize uint64 = 4096
	pages := make(map[string]uint64)

	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.Contains(line, "page size of ") {
			idx := strings.Index(line, "page size of ")
			rest := line[idx+len("page size of "):]
			fields := strings.Fields(rest)
			if len(fields) > 0 {
				if ps, err := strconv.ParseUint(fields[0], 10, 64); err == nil && ps > 0 {
					pageSize = ps
				}
			}
			continue
		}
		colon := strings.IndexByte(line, ':')
		if colon <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:colon])
		valStr := strings.TrimSuffix(strings.TrimSpace(line[colon+1:]), ".")
		val, err := strconv.ParseUint(valStr, 10, 64)
		if err != nil {
			continue
		}
		pages[key] = val
	}

	if len(pages) == 0 {
		return MemStats{}, fmt.Errorf("no page counters parsed from vm_stat")
	}

	active := pages["Pages active"]
	wired := pages["Pages wired down"]
	compressed := pages["Pages occupied by compressor"]

	used := (active + wired + compressed) * pageSize
	if used > totalMem {
		used = totalMem
	}
	avail := totalMem - used

	return MemStats{
		TotalBytes:     totalMem,
		UsedBytes:      used,
		AvailableBytes: avail,
	}, nil
}

// parseDarwinSwapUsage parses `sysctl vm.swapusage` output.
func parseDarwinSwapUsage(raw string) (SwapStats, error) {
	parseMB := func(label string) (uint64, bool) {
		idx := strings.Index(raw, label)
		if idx < 0 {
			return 0, false
		}
		rest := strings.TrimSpace(raw[idx+len(label):])
		if strings.HasPrefix(rest, "=") {
			rest = strings.TrimSpace(rest[1:])
		}
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			return 0, false
		}
		tok := strings.TrimSpace(fields[0])
		unit := uint64(1)
		upper := strings.ToUpper(tok)
		switch {
		case strings.HasSuffix(upper, "G"):
			unit = 1 << 30
			tok = tok[:len(tok)-1]
		case strings.HasSuffix(upper, "M"):
			unit = 1 << 20
			tok = tok[:len(tok)-1]
		case strings.HasSuffix(upper, "K"):
			unit = 1 << 10
			tok = tok[:len(tok)-1]
		case strings.HasSuffix(upper, "B"):
			tok = tok[:len(tok)-1]
		}
		f, err := strconv.ParseFloat(tok, 64)
		if err != nil || f < 0 {
			return 0, false
		}
		return uint64(f * float64(unit)), true
	}

	total, ok1 := parseMB("total")
	used, ok2 := parseMB("used")
	free, ok3 := parseMB("free")
	if !ok1 || !ok2 {
		return SwapStats{}, fmt.Errorf("unable to parse vm.swapusage %q", raw)
	}
	if !ok3 {
		if total >= used {
			free = total - used
		}
	}
	if used > total {
		used = total
	}
	return SwapStats{
		TotalBytes: total,
		UsedBytes:  used,
		FreeBytes:  free,
	}, nil
}

// parseDarwinLoadavg parses `sysctl -n vm.loadavg` output like "{ 1.42 1.18 1.05 }".
func parseDarwinLoadavg(raw string) (*LoadAvg, error) {
	cleaned := strings.TrimSpace(strings.NewReplacer("{", " ", "}", " ", ",", " ").Replace(raw))
	fields := strings.Fields(cleaned)
	if len(fields) < 3 {
		return nil, fmt.Errorf("unable to parse vm.loadavg %q", raw)
	}
	l1, err1 := strconv.ParseFloat(fields[0], 64)
	l5, err2 := strconv.ParseFloat(fields[1], 64)
	l15, err3 := strconv.ParseFloat(fields[2], 64)
	if err1 != nil || err2 != nil || err3 != nil {
		return nil, fmt.Errorf("invalid loadavg numbers in %q", raw)
	}
	return &LoadAvg{Load1: l1, Load5: l5, Load15: l15}, nil
}

// parseDarwinBoottime parses `sysctl -n kern.boottime` output like "{ sec = 1735200000, usec = 0 } ...".
func parseDarwinBoottime(raw string, now time.Time) (uint64, error) {
	idx := strings.Index(raw, "sec")
	if idx < 0 {
		return 0, fmt.Errorf("sec field not found in kern.boottime %q", raw)
	}
	rest := raw[idx+len("sec"):]
	eq := strings.IndexByte(rest, '=')
	if eq < 0 {
		return 0, fmt.Errorf("malformed sec field in kern.boottime %q", raw)
	}
	rest = strings.TrimSpace(rest[eq+1:])
	end := 0
	for end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
		end++
	}
	if end == 0 {
		return 0, fmt.Errorf("missing timestamp in kern.boottime %q", raw)
	}
	bootSec, err := strconv.ParseInt(rest[:end], 10, 64)
	if err != nil || bootSec <= 0 {
		return 0, fmt.Errorf("invalid boot timestamp in %q", raw)
	}
	nowSec := now.Unix()
	if nowSec <= bootSec {
		return 0, nil
	}
	return uint64(nowSec - bootSec), nil
}

// parseDfKP parses POSIX `df -kP` output (1024-byte blocks), handling spaces in filesystem or mount names.
func parseDfKP(content string) ([]DiskStats, error) {
	lines := strings.Split(content, "\n")
	var disks []DiskStats
	seenDevices := make(map[string]int)

	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if i == 0 && strings.HasPrefix(strings.ToLower(trimmed), "filesystem") {
			continue
		}

		// Locate the Capacity% column (e.g. "45%") and the 3 numeric columns immediately preceding it.
		tokens := strings.Fields(trimmed)
		if len(tokens) < 6 {
			continue
		}

		capIdx := -1
		for idx := 4; idx < len(tokens)-1; idx++ {
			tok := tokens[idx]
			if strings.HasSuffix(tok, "%") {
				if _, err := strconv.Atoi(strings.TrimSuffix(tok, "%")); err == nil {
					capIdx = idx
					break
				}
			}
		}
		if capIdx < 4 {
			continue
		}

		blocks, err1 := strconv.ParseUint(tokens[capIdx-3], 10, 64)
		usedBlocks, err2 := strconv.ParseUint(tokens[capIdx-2], 10, 64)
		availBlocks, err3 := strconv.ParseUint(tokens[capIdx-1], 10, 64)
		if err1 != nil || err2 != nil || err3 != nil || blocks == 0 {
			continue
		}

		fsSpec := strings.Join(tokens[:capIdx-3], " ")
		// Extract mount point preserving exact internal spaces after the capacity token.
		mount := extractTrailingAfterToken(trimmed, tokens[capIdx], capIdx)
		if mount == "" {
			mount = strings.Join(tokens[capIdx+1:], " ")
		}

		lowerFS := strings.ToLower(fsSpec)
		if lowerFS == "devfs" || strings.HasPrefix(lowerFS, "map ") || lowerFS == "autofs" {
			continue
		}
		if isIgnoredDarwinSystemVolume(mount) {
			continue
		}

		totalBytes := blocks * 1024
		usedBytes := usedBlocks * 1024
		freeBytes := availBlocks * 1024
		if usedBytes > totalBytes {
			usedBytes = totalBytes
		}

		if strings.HasPrefix(fsSpec, "/dev/") {
			if prevIdx, ok := seenDevices[fsSpec]; ok {
				if len(mount) < len(disks[prevIdx].Mount) {
					disks[prevIdx].Mount = mount
				}
				continue
			}
			seenDevices[fsSpec] = len(disks)
		}

		disks = append(disks, DiskStats{
			Mount:      mount,
			Filesystem: fsSpec,
			TotalBytes: totalBytes,
			UsedBytes:  usedBytes,
			FreeBytes:  freeBytes,
		})
	}
	return disks, nil
}

func extractTrailingAfterToken(line, targetTok string, targetTokenIndex int) string {
	idx := 0
	tokCount := 0
	for idx < len(line) {
		for idx < len(line) && (line[idx] == ' ' || line[idx] == '\t') {
			idx++
		}
		start := idx
		for idx < len(line) && line[idx] != ' ' && line[idx] != '\t' {
			idx++
		}
		if start == idx {
			break
		}
		if tokCount == targetTokenIndex && line[start:idx] == targetTok {
			return strings.TrimSpace(line[idx:])
		}
		tokCount++
	}
	return ""
}

func isIgnoredDarwinSystemVolume(mount string) bool {
	if !strings.HasPrefix(mount, "/System/Volumes/") {
		return false
	}
	switch mount {
	case "/System/Volumes/VM",
		"/System/Volumes/Preboot",
		"/System/Volumes/Update",
		"/System/Volumes/xarts",
		"/System/Volumes/iSCPreboot",
		"/System/Volumes/Hardware":
		return true
	default:
		return false
	}
}
