package sysops

import (
	"fmt"
	"strconv"
	"strings"
)

type linuxProcStatRecord struct {
	PID       int
	Comm      string
	State     string
	PPID      int
	UTime     uint64
	STime     uint64
	StartTime uint64
}

// parseLinuxProcStat parses /proc/<pid>/stat safely even when comm contains spaces or nested parentheses.
func parseLinuxProcStat(raw string) (linuxProcStatRecord, error) {
	line := strings.TrimSpace(raw)
	openIdx := strings.IndexByte(line, '(')
	closeIdx := strings.LastIndexByte(line, ')')
	if openIdx <= 0 || closeIdx <= openIdx || closeIdx+1 >= len(line) {
		return linuxProcStatRecord{}, fmt.Errorf("malformed /proc/pid/stat: %q", raw)
	}

	pid, err := strconv.Atoi(strings.TrimSpace(line[:openIdx]))
	if err != nil {
		return linuxProcStatRecord{}, fmt.Errorf("invalid pid in /proc/pid/stat: %w", err)
	}
	comm := line[openIdx+1 : closeIdx]
	fields := strings.Fields(line[closeIdx+1:])
	// fields[0]=state(3), fields[1]=ppid(4), fields[11]=utime(14), fields[12]=stime(15), fields[19]=starttime(22)
	if len(fields) < 20 {
		return linuxProcStatRecord{}, fmt.Errorf("insufficient fields (%d) in /proc/pid/stat", len(fields))
	}

	ppid, err := strconv.Atoi(fields[1])
	if err != nil {
		return linuxProcStatRecord{}, fmt.Errorf("invalid ppid in /proc/pid/stat: %w", err)
	}
	utime, _ := strconv.ParseUint(fields[11], 10, 64)
	stime, _ := strconv.ParseUint(fields[12], 10, 64)
	startTime, _ := strconv.ParseUint(fields[19], 10, 64)

	return linuxProcStatRecord{
		PID:       pid,
		Comm:      comm,
		State:     fields[0],
		PPID:      ppid,
		UTime:     utime,
		STime:     stime,
		StartTime: startTime,
	}, nil
}

// parseLinuxProcStatusRSS extracts VmRSS in bytes from /proc/<pid>/status.
func parseLinuxProcStatusRSS(raw string) uint64 {
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "VmRSS:") {
			continue
		}
		fields := strings.Fields(strings.TrimPrefix(line, "VmRSS:"))
		if len(fields) == 0 {
			return 0
		}
		kb, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			return 0
		}
		return kb * 1024
	}
	return 0
}

// parseLinuxCmdline converts NUL-delimited /proc/<pid>/cmdline bytes into a readable command string.
func parseLinuxCmdline(raw []byte, fallbackComm string) string {
	if len(raw) == 0 {
		if fallbackComm != "" {
			return "[" + fallbackComm + "]"
		}
		return ""
	}
	var parts []string
	start := 0
	for i, b := range raw {
		if b == 0 {
			if i > start {
				parts = append(parts, string(raw[start:i]))
			}
			start = i + 1
		}
	}
	if start < len(raw) {
		parts = append(parts, string(raw[start:]))
	}
	joined := strings.TrimSpace(strings.Join(parts, " "))
	if joined == "" && fallbackComm != "" {
		return "[" + fallbackComm + "]"
	}
	return joined
}

// parseDarwinPS parses output from `ps -axo pid=,ppid=,rss=,pcpu=,comm=,args=`.
func parseDarwinPS(raw string) ([]ProcessInfo, error) {
	var out []ProcessInfo
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		// Extract the 4 leading numeric tokens (pid, ppid, rss in KiB, pcpu) while preserving the tail string.
		toks, tail, ok := splitLeadingTokens(trimmed, 4)
		if !ok {
			continue
		}
		pid, err1 := strconv.Atoi(toks[0])
		ppid, err2 := strconv.Atoi(toks[1])
		rssKB, err3 := strconv.ParseUint(toks[2], 10, 64)
		pcpu, err4 := strconv.ParseFloat(toks[3], 64)
		if err1 != nil || err2 != nil || err3 != nil || err4 != nil {
			continue
		}

		comm, argsStr := splitDarwinCommAndArgs(tail)
		name := cleanExecBaseName(comm)
		if name == "" {
			name = cleanExecBaseName(argsStr)
		}
		if argsStr == "" {
			argsStr = comm
		}

		out = append(out, ProcessInfo{
			PID:         pid,
			PPID:        ppid,
			Name:        name,
			MemoryBytes: rssKB * 1024,
			MemoryHuman: "",
			CPUPercent:  round1(pcpu),
			State:       "running",
			Command:     argsStr,
		})
	}
	return out, nil
}

func splitLeadingTokens(s string, n int) ([]string, string, bool) {
	toks := make([]string, 0, n)
	i := 0
	for len(toks) < n {
		for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		start := i
		for i < len(s) && s[i] != ' ' && s[i] != '\t' {
			i++
		}
		if start == i {
			return nil, "", false
		}
		toks = append(toks, s[start:i])
	}
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return toks, strings.TrimSpace(s[i:]), true
}

func splitDarwinCommAndArgs(tail string) (comm, args string) {
	tail = strings.TrimSpace(tail)
	if tail == "" {
		return "", ""
	}
	// On macOS, `comm=` is often a full path that may contain spaces (e.g. "/Applications/Visual Studio Code.app/..."),
	// followed by `args=` which begins with that exact same path or command name.
	for i := 1; i < len(tail); i++ {
		if tail[i] != ' ' && tail[i] != '\t' {
			continue
		}
		candidateComm := tail[:i]
		rest := strings.TrimLeft(tail[i:], " \t")
		if rest == "" {
			break
		}
		if strings.HasPrefix(rest, candidateComm) {
			after := rest[len(candidateComm):]
			if after == "" || after[0] == ' ' || after[0] == '\t' {
				return candidateComm, rest
			}
		}
	}

	// Standard single-token comm followed by args.
	spaceIdx := strings.IndexAny(tail, " \t")
	if spaceIdx < 0 {
		return tail, tail
	}
	return tail[:spaceIdx], strings.TrimSpace(tail[spaceIdx+1:])
}

func cleanExecBaseName(p string) string {
	s := strings.TrimSpace(p)
	s = strings.Trim(s, "()")
	if s == "" {
		return ""
	}
	if idx := strings.LastIndexAny(s, `/\`); idx >= 0 && idx+1 < len(s) {
		s = s[idx+1:]
	}
	return s
}
