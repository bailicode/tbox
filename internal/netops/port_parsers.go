package netops

import (
	"encoding/hex"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
)

// ProcSocketOwner maps a Linux socket inode to its owning PID and command name.
type ProcSocketOwner struct {
	PID     int
	Process string
}

// parseProcNet parses Linux /proc/net/{tcp,tcp6,udp,udp6} content and maps socket inodes to owning processes.
// proto must be "tcp", "tcp6", "udp", or "udp6" (case-insensitive).
func parseProcNet(proto, content string, inodeOwners map[uint64]ProcSocketOwner) ([]PortEntry, error) {
	pLower := strings.ToLower(strings.TrimSpace(proto))
	isUDP := strings.HasPrefix(pLower, "udp")
	isV6 := strings.HasSuffix(pLower, "6")
	normProto := "TCP"
	if isUDP {
		normProto = "UDP"
	}

	lines := strings.Split(content, "\n")
	entries := make([]PortEntry, 0, len(lines))

	for idx, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if idx == 0 && strings.HasPrefix(line, "sl") {
			continue
		}
		fields := strings.Fields(line)
		if strings.HasPrefix(fields[0], "sl") {
			continue
		}
		if len(fields) < 10 {
			continue
		}

		localIP, localPort, err := parseProcNetEndpoint(fields[1], isV6)
		if err != nil {
			return nil, fmt.Errorf("line %d local_address %q: %w", idx+1, fields[1], err)
		}
		remoteIP, remotePort, err := parseProcNetEndpoint(fields[2], isV6)
		if err != nil {
			return nil, fmt.Errorf("line %d rem_address %q: %w", idx+1, fields[2], err)
		}

		state := decodeProcNetState(fields[3], isUDP)
		inode, _ := strconv.ParseUint(fields[9], 10, 64)

		var owner ProcSocketOwner
		if inode > 0 && inodeOwners != nil {
			owner = inodeOwners[inode]
		}

		var remoteStr string
		if remotePort != 0 || !isWildcardAddr(remoteIP) {
			remoteStr = formatHostPort(remoteIP, remotePort)
		}

		entries = append(entries, PortEntry{
			Proto:      normProto,
			LocalAddr:  localIP,
			Port:       localPort,
			RemoteAddr: remoteStr,
			State:      state,
			PID:        owner.PID,
			Process:    owner.Process,
		})
	}
	return entries, nil
}

func parseProcNetEndpoint(raw string, isV6 bool) (string, uint16, error) {
	colon := strings.IndexByte(raw, ':')
	if colon <= 0 || colon == len(raw)-1 {
		return "", 0, fmt.Errorf("invalid endpoint %q", raw)
	}
	hexIP := raw[:colon]
	hexPort := raw[colon+1:]

	portVal, err := strconv.ParseUint(hexPort, 16, 16)
	if err != nil {
		return "", 0, fmt.Errorf("invalid hex port %q: %w", hexPort, err)
	}

	rawBytes, err := hex.DecodeString(hexIP)
	if err != nil {
		return "", 0, fmt.Errorf("invalid hex IP %q: %w", hexIP, err)
	}

	if !isV6 && len(rawBytes) == 4 {
		// Linux /proc/net/tcp prints 32-bit IPv4 in host (little-endian) word order.
		addr := netip.AddrFrom4([4]byte{rawBytes[3], rawBytes[2], rawBytes[1], rawBytes[0]})
		return addr.String(), uint16(portVal), nil
	}
	if len(rawBytes) == 16 {
		// Linux /proc/net/tcp6 prints four 32-bit words in host (little-endian) order.
		var b [16]byte
		for w := 0; w < 4; w++ {
			off := w * 4
			b[off+0] = rawBytes[off+3]
			b[off+1] = rawBytes[off+2]
			b[off+2] = rawBytes[off+1]
			b[off+3] = rawBytes[off+0]
		}
		addr := netip.AddrFrom16(b)
		if addr.Is4In6() {
			return addr.Unmap().String(), uint16(portVal), nil
		}
		return addr.String(), uint16(portVal), nil
	}
	return "", 0, fmt.Errorf("unexpected hex IP byte length %d", len(rawBytes))
}

func decodeProcNetState(stHex string, isUDP bool) string {
	code := strings.ToUpper(strings.TrimSpace(stHex))
	if isUDP {
		if code == "01" {
			return "ESTABLISHED"
		}
		return "UNCONN"
	}
	switch code {
	case "01":
		return "ESTABLISHED"
	case "02":
		return "SYN_SENT"
	case "03":
		return "SYN_RECV"
	case "04":
		return "FIN_WAIT1"
	case "05":
		return "FIN_WAIT2"
	case "06":
		return "TIME_WAIT"
	case "07":
		return "CLOSED"
	case "08":
		return "CLOSE_WAIT"
	case "09":
		return "LAST_ACK"
	case "0A":
		return "LISTEN"
	case "0B":
		return "CLOSING"
	default:
		return code
	}
}

// parseNetstatWindows parses `netstat -ano` output on Windows and optionally resolves PID -> Process name.
func parseNetstatWindows(content string, pidNames map[int]string) ([]PortEntry, error) {
	lines := strings.Split(content, "\n")
	entries := make([]PortEntry, 0, len(lines))

	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}

		proto := strings.ToUpper(fields[0])
		if proto != "TCP" && proto != "UDP" {
			continue
		}

		localHost, localPort, ok := splitNetstatAddrPort(fields[1])
		if !ok || localPort == 0 {
			continue
		}

		var (
			remoteStr string
			state     string
			pid       int
		)

		if proto == "TCP" {
			if len(fields) < 5 {
				continue
			}
			remHost, remPort, remOK := splitNetstatAddrPort(fields[2])
			if remOK && (remPort != 0 || !isWildcardAddr(remHost)) {
				remoteStr = formatHostPort(remHost, remPort)
			}
			state = normalizeSocketState(fields[3], false)
			pid, _ = strconv.Atoi(fields[4])
		} else {
			// UDP lines may omit State column: `UDP  0.0.0.0:5353  *:*  4812`
			remRaw := fields[2]
			if remRaw != "*:*" {
				if remHost, remPort, remOK := splitNetstatAddrPort(remRaw); remOK && (remPort != 0 || !isWildcardAddr(remHost)) {
					remoteStr = formatHostPort(remHost, remPort)
				}
			}
			if len(fields) >= 5 {
				state = normalizeSocketState(fields[3], true)
				pid, _ = strconv.Atoi(fields[4])
			} else {
				if remoteStr != "" {
					state = "ESTABLISHED"
				} else {
					state = "UNCONN"
				}
				pid, _ = strconv.Atoi(fields[3])
			}
		}

		var procName string
		if pidNames != nil {
			procName = pidNames[pid]
		}

		entries = append(entries, PortEntry{
			Proto:      proto,
			LocalAddr:  localHost,
			Port:       localPort,
			RemoteAddr: remoteStr,
			State:      state,
			PID:        pid,
			Process:    procName,
		})
	}
	return entries, nil
}

// parseLsof parses `lsof -nP -iTCP -iUDP` output on macOS / Unix.
func parseLsof(content string) ([]PortEntry, error) {
	lines := strings.Split(content, "\n")
	entries := make([]PortEntry, 0, len(lines))

	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "COMMAND") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 8 {
			continue
		}

		cmdName := unescapeLsofCommand(fields[0])
		pid, err := strconv.Atoi(fields[1])
		if err != nil {
			continue
		}

		// Locate TYPE (IPv4/IPv6) and NODE (TCP/UDP) dynamically.
		isV6 := false
		protoIdx := -1
		var proto string
		for i := 3; i < len(fields)-1; i++ {
			tok := strings.ToUpper(fields[i])
			if tok == "IPV6" {
				isV6 = true
			}
			if tok == "TCP" || tok == "UDP" {
				proto = tok
				protoIdx = i
				break
			}
		}
		if protoIdx < 0 || protoIdx+1 >= len(fields) {
			continue
		}

		nameSpec := fields[protoIdx+1]
		var stateRaw string
		if protoIdx+2 < len(fields) {
			last := fields[len(fields)-1]
			if strings.HasPrefix(last, "(") && strings.HasSuffix(last, ")") {
				stateRaw = strings.TrimSuffix(strings.TrimPrefix(last, "("), ")")
			}
		}

		localPart := nameSpec
		var remotePart string
		if arrow := strings.Index(nameSpec, "->"); arrow > 0 {
			localPart = nameSpec[:arrow]
			remotePart = nameSpec[arrow+2:]
		}

		localHost, localPort, ok := splitLsofEndpoint(localPart, isV6)
		if !ok || localPort == 0 {
			continue
		}

		var remoteStr string
		if remotePart != "" {
			if rHost, rPort, rOK := splitLsofEndpoint(remotePart, isV6); rOK {
				remoteStr = formatHostPort(rHost, rPort)
			}
		}

		isUDP := proto == "UDP"
		var state string
		if stateRaw != "" {
			state = normalizeSocketState(stateRaw, isUDP)
		} else if isUDP {
			if remoteStr != "" {
				state = "ESTABLISHED"
			} else {
				state = "UNCONN"
			}
		} else {
			state = "CLOSED"
		}

		entries = append(entries, PortEntry{
			Proto:      proto,
			LocalAddr:  localHost,
			Port:       localPort,
			RemoteAddr: remoteStr,
			State:      state,
			PID:        pid,
			Process:    cmdName,
		})
	}
	return entries, nil
}

// parseSS parses Linux `ss -tulnp` or `ss -tunap` output as a fallback collector.
func parseSS(content string) ([]PortEntry, error) {
	lines := strings.Split(content, "\n")
	entries := make([]PortEntry, 0, len(lines))

	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "Netid") || strings.HasPrefix(line, "State") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}

		proto := strings.ToUpper(fields[0])
		if proto != "TCP" && proto != "UDP" {
			continue
		}
		isUDP := proto == "UDP"
		state := normalizeSocketState(fields[1], isUDP)
		localRaw := fields[4]

		localHost, localPort, ok := splitSSAddrPort(localRaw)
		if !ok || localPort == 0 {
			continue
		}

		var remoteStr string
		if len(fields) >= 6 {
			if rHost, rPort, rOK := splitSSAddrPort(fields[5]); rOK && (rPort != 0 || !isWildcardAddr(rHost)) {
				remoteStr = formatHostPort(rHost, rPort)
			}
		}

		var pid int
		var procName string
		if len(fields) >= 7 {
			usersCol := strings.Join(fields[6:], " ")
			procName, pid = extractSSProcess(usersCol)
		}

		entries = append(entries, PortEntry{
			Proto:      proto,
			LocalAddr:  localHost,
			Port:       localPort,
			RemoteAddr: remoteStr,
			State:      state,
			PID:        pid,
			Process:    procName,
		})
	}
	return entries, nil
}

func extractSSProcess(raw string) (string, int) {
	// Format: users:(("nginx",pid=1234,fd=6))
	var name string
	if q1 := strings.IndexByte(raw, '"'); q1 >= 0 {
		rest := raw[q1+1:]
		if q2 := strings.IndexByte(rest, '"'); q2 >= 0 {
			name = rest[:q2]
		}
	}
	var pid int
	if pIdx := strings.Index(raw, "pid="); pIdx >= 0 {
		rest := raw[pIdx+4:]
		end := 0
		for end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
			end++
		}
		if end > 0 {
			pid, _ = strconv.Atoi(rest[:end])
		}
	}
	return name, pid
}

func splitNetstatAddrPort(raw string) (string, uint16, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || s == "*:*" {
		return "", 0, false
	}
	idx := strings.LastIndexByte(s, ':')
	if idx <= 0 || idx == len(s)-1 {
		return "", 0, false
	}
	host := strings.TrimSuffix(strings.TrimPrefix(s[:idx], "["), "]")
	portStr := s[idx+1:]
	if portStr == "*" {
		return host, 0, true
	}
	p, err := strconv.ParseUint(portStr, 10, 16)
	if err != nil {
		return "", 0, false
	}
	return host, uint16(p), true
}

func splitLsofEndpoint(raw string, isV6 bool) (string, uint16, bool) {
	idx := strings.LastIndexByte(raw, ':')
	if idx <= 0 || idx == len(raw)-1 {
		return "", 0, false
	}
	host := raw[:idx]
	portStr := raw[idx+1:]
	if host == "*" {
		if isV6 {
			host = "::"
		} else {
			host = "0.0.0.0"
		}
	} else {
		host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	}
	if portStr == "*" {
		return host, 0, true
	}
	p, err := strconv.ParseUint(portStr, 10, 16)
	if err != nil {
		return "", 0, false
	}
	return host, uint16(p), true
}

func splitSSAddrPort(raw string) (string, uint16, bool) {
	idx := strings.LastIndexByte(raw, ':')
	if idx <= 0 || idx == len(raw)-1 {
		return "", 0, false
	}
	host := raw[:idx]
	portStr := raw[idx+1:]

	// Strip interface suffix on wildcard/IPv4 like `0.0.0.0%lo` or `*%eth0`
	if host == "*" {
		host = "0.0.0.0"
	} else if strings.HasPrefix(host, "[") && strings.Contains(host, "]") {
		endBracket := strings.IndexByte(host, ']')
		host = host[1:endBracket]
	} else if pct := strings.IndexByte(host, '%'); pct > 0 && !strings.Contains(host, ":") {
		inner := host[:pct]
		if inner == "*" {
			host = "0.0.0.0"
		} else {
			host = inner
		}
	}

	if portStr == "*" {
		return host, 0, true
	}
	p, err := strconv.ParseUint(portStr, 10, 16)
	if err != nil {
		return "", 0, false
	}
	return host, uint16(p), true
}

func unescapeLsofCommand(raw string) string {
	if !strings.Contains(raw, `\x`) {
		return raw
	}
	var sb strings.Builder
	sb.Grow(len(raw))
	for i := 0; i < len(raw); i++ {
		if i+3 < len(raw) && raw[i] == '\\' && raw[i+1] == 'x' {
			if b, err := strconv.ParseUint(raw[i+2:i+4], 16, 8); err == nil {
				sb.WriteByte(byte(b))
				i += 3
				continue
			}
		}
		sb.WriteByte(raw[i])
	}
	return sb.String()
}

func normalizeSocketState(raw string, isUDP bool) string {
	s := strings.ToUpper(strings.TrimSpace(raw))
	if isUDP {
		switch s {
		case "", "CLOSE", "CLOSED", "UNCONN", "NONE":
			return "UNCONN"
		case "ESTAB", "ESTABLISHED":
			return "ESTABLISHED"
		default:
			return s
		}
	}
	switch s {
	case "LISTENING", "LISTEN":
		return "LISTEN"
	case "ESTAB", "ESTABLISHED":
		return "ESTABLISHED"
	case "SYN-SENT", "SYN_SENT":
		return "SYN_SENT"
	case "SYN-RECV", "SYN_RCVD", "SYN_RECV":
		return "SYN_RECV"
	case "FIN-WAIT-1", "FIN_WAIT_1", "FIN_WAIT1":
		return "FIN_WAIT1"
	case "FIN-WAIT-2", "FIN_WAIT_2", "FIN_WAIT2":
		return "FIN_WAIT2"
	case "TIME-WAIT", "TIME_WAIT":
		return "TIME_WAIT"
	case "CLOSE-WAIT", "CLOSE_WAIT":
		return "CLOSE_WAIT"
	case "LAST-ACK", "LAST_ACK":
		return "LAST_ACK"
	case "CLOSE", "CLOSED":
		return "CLOSED"
	default:
		return s
	}
}

func isWildcardAddr(addr string) bool {
	return addr == "" || addr == "*" || addr == "0.0.0.0" || addr == "::"
}

func formatHostPort(host string, port uint16) string {
	if strings.Contains(host, ":") {
		return fmt.Sprintf("[%s]:%d", host, port)
	}
	return fmt.Sprintf("%s:%d", host, port)
}
