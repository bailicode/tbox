//go:build windows

package netops

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os/exec"
	"strconv"
	"unsafe"

	"github.com/bailicode/saber/internal/cli"
	"golang.org/x/sys/windows"
)

const (
	afInet               = 2
	afInet6              = 23
	tcpTableOwnerPIDAll  = 5
	udpTableOwnerPID     = 1
	errorInsufficientBuf = 122
)

var (
	modIphlpapi             = windows.NewLazySystemDLL("iphlpapi.dll")
	procGetExtendedTcpTable = modIphlpapi.NewProc("GetExtendedTcpTable")
	procGetExtendedUdpTable = modIphlpapi.NewProc("GetExtendedUdpTable")
)

func collectSockets(opts *cli.GlobalOptions, errW io.Writer) ([]PortEntry, error) {
	pidNames := snapshotWindowsProcessNames()

	entries, err := collectWindowsNativeSockets(pidNames)
	if err == nil {
		return entries, nil
	}
	if opts != nil {
		opts.Debugf(errW, "Win32 iphlpapi socket query failed (%v), falling back to netstat -ano", err)
	}

	out, cmdErr := exec.Command("netstat", "-ano").Output()
	if cmdErr != nil {
		return nil, fmt.Errorf("iphlpapi failed (%v) and netstat fallback failed: %w", err, cmdErr)
	}
	return parseNetstatWindows(string(bytes.ReplaceAll(out, []byte("\r\n"), []byte("\n"))), pidNames)
}

func collectWindowsNativeSockets(pidNames map[int]string) ([]PortEntry, error) {
	tcp4, err := queryExtendedTCP4(pidNames)
	if err != nil {
		return nil, err
	}
	tcp6, err := queryExtendedTCP6(pidNames)
	if err != nil {
		return nil, err
	}
	udp4, err := queryExtendedUDP4(pidNames)
	if err != nil {
		return nil, err
	}
	udp6, err := queryExtendedUDP6(pidNames)
	if err != nil {
		return nil, err
	}

	total := len(tcp4) + len(tcp6) + len(udp4) + len(udp6)
	all := make([]PortEntry, 0, total)
	all = append(all, tcp4...)
	all = append(all, tcp6...)
	all = append(all, udp4...)
	all = append(all, udp6...)
	return all, nil
}

func callExtendedTable(proc *windows.LazyProc, af uintptr, tableClass uintptr) ([]byte, error) {
	if err := proc.Find(); err != nil {
		return nil, err
	}

	size := uint32(16 * 1024)
	for attempt := 0; attempt < 6; attempt++ {
		buf := make([]byte, size)
		ret, _, _ := proc.Call(
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(unsafe.Pointer(&size)),
			0,
			af,
			tableClass,
			0,
		)
		if ret == 0 {
			if size > uint32(len(buf)) {
				return buf, nil
			}
			return buf[:size], nil
		}
		if ret == errorInsufficientBuf {
			size += 8 * 1024
			continue
		}
		return nil, windows.Errno(ret)
	}
	return nil, errors.New("socket table exceeded maximum retry buffer allocation")
}

func queryExtendedTCP4(pidNames map[int]string) ([]PortEntry, error) {
	buf, err := callExtendedTable(procGetExtendedTcpTable, afInet, tcpTableOwnerPIDAll)
	if err != nil {
		return nil, fmt.Errorf("GetExtendedTcpTable(AF_INET): %w", err)
	}
	if len(buf) < 4 {
		return nil, nil
	}
	count := int(binary.LittleEndian.Uint32(buf[0:4]))
	const rowSize = 24
	entries := make([]PortEntry, 0, count)
	for i := 0; i < count; i++ {
		off := 4 + i*rowSize
		if off+rowSize > len(buf) {
			break
		}
		row := buf[off : off+rowSize]
		stateNum := binary.LittleEndian.Uint32(row[0:4])
		localIP := netip.AddrFrom4([4]byte{row[4], row[5], row[6], row[7]}).String()
		localPort := binary.BigEndian.Uint16(row[8:10])
		remoteIP := netip.AddrFrom4([4]byte{row[12], row[13], row[14], row[15]}).String()
		remotePort := binary.BigEndian.Uint16(row[16:18])
		pid := int(binary.LittleEndian.Uint32(row[20:24]))

		var remoteStr string
		if remotePort != 0 || !isWildcardAddr(remoteIP) {
			remoteStr = formatHostPort(remoteIP, remotePort)
		}

		entries = append(entries, PortEntry{
			Proto:      "TCP",
			LocalAddr:  localIP,
			Port:       localPort,
			RemoteAddr: remoteStr,
			State:      decodeWin32TCPState(stateNum),
			PID:        pid,
			Process:    pidNames[pid],
		})
	}
	return entries, nil
}

func queryExtendedTCP6(pidNames map[int]string) ([]PortEntry, error) {
	buf, err := callExtendedTable(procGetExtendedTcpTable, afInet6, tcpTableOwnerPIDAll)
	if err != nil {
		// IPv6 disabled on host is non-fatal
		return nil, nil
	}
	if len(buf) < 4 {
		return nil, nil
	}
	count := int(binary.LittleEndian.Uint32(buf[0:4]))
	const rowSize = 56
	entries := make([]PortEntry, 0, count)
	for i := 0; i < count; i++ {
		off := 4 + i*rowSize
		if off+rowSize > len(buf) {
			break
		}
		row := buf[off : off+rowSize]
		var lBytes, rBytes [16]byte
		copy(lBytes[:], row[0:16])
		localScope := binary.LittleEndian.Uint32(row[16:20])
		localPort := binary.BigEndian.Uint16(row[20:22])
		copy(rBytes[:], row[24:40])
		remoteScope := binary.LittleEndian.Uint32(row[40:44])
		remotePort := binary.BigEndian.Uint16(row[44:46])
		stateNum := binary.LittleEndian.Uint32(row[48:52])
		pid := int(binary.LittleEndian.Uint32(row[52:56]))

		localIP := formatIPv6WithScope(lBytes, localScope)
		remoteIP := formatIPv6WithScope(rBytes, remoteScope)
		var remoteStr string
		if remotePort != 0 || !isWildcardAddr(remoteIP) {
			remoteStr = formatHostPort(remoteIP, remotePort)
		}

		entries = append(entries, PortEntry{
			Proto:      "TCP",
			LocalAddr:  localIP,
			Port:       localPort,
			RemoteAddr: remoteStr,
			State:      decodeWin32TCPState(stateNum),
			PID:        pid,
			Process:    pidNames[pid],
		})
	}
	return entries, nil
}

func queryExtendedUDP4(pidNames map[int]string) ([]PortEntry, error) {
	buf, err := callExtendedTable(procGetExtendedUdpTable, afInet, udpTableOwnerPID)
	if err != nil {
		return nil, fmt.Errorf("GetExtendedUdpTable(AF_INET): %w", err)
	}
	if len(buf) < 4 {
		return nil, nil
	}
	count := int(binary.LittleEndian.Uint32(buf[0:4]))
	const rowSize = 12
	entries := make([]PortEntry, 0, count)
	for i := 0; i < count; i++ {
		off := 4 + i*rowSize
		if off+rowSize > len(buf) {
			break
		}
		row := buf[off : off+rowSize]
		localIP := netip.AddrFrom4([4]byte{row[0], row[1], row[2], row[3]}).String()
		localPort := binary.BigEndian.Uint16(row[4:6])
		pid := int(binary.LittleEndian.Uint32(row[8:12]))

		entries = append(entries, PortEntry{
			Proto:     "UDP",
			LocalAddr: localIP,
			Port:      localPort,
			State:     "UNCONN",
			PID:       pid,
			Process:   pidNames[pid],
		})
	}
	return entries, nil
}

func queryExtendedUDP6(pidNames map[int]string) ([]PortEntry, error) {
	buf, err := callExtendedTable(procGetExtendedUdpTable, afInet6, udpTableOwnerPID)
	if err != nil {
		return nil, nil
	}
	if len(buf) < 4 {
		return nil, nil
	}
	count := int(binary.LittleEndian.Uint32(buf[0:4]))
	const rowSize = 28
	entries := make([]PortEntry, 0, count)
	for i := 0; i < count; i++ {
		off := 4 + i*rowSize
		if off+rowSize > len(buf) {
			break
		}
		row := buf[off : off+rowSize]
		var lBytes [16]byte
		copy(lBytes[:], row[0:16])
		localScope := binary.LittleEndian.Uint32(row[16:20])
		localPort := binary.BigEndian.Uint16(row[20:22])
		pid := int(binary.LittleEndian.Uint32(row[24:28]))

		entries = append(entries, PortEntry{
			Proto:     "UDP",
			LocalAddr: formatIPv6WithScope(lBytes, localScope),
			Port:      localPort,
			State:     "UNCONN",
			PID:       pid,
			Process:   pidNames[pid],
		})
	}
	return entries, nil
}

func formatIPv6WithScope(raw [16]byte, scopeID uint32) string {
	addr := netip.AddrFrom16(raw)
	if scopeID != 0 {
		addr = addr.WithZone(strconv.FormatUint(uint64(scopeID), 10))
	}
	return addr.String()
}

func decodeWin32TCPState(state uint32) string {
	switch state {
	case 1:
		return "CLOSED"
	case 2:
		return "LISTEN"
	case 3:
		return "SYN_SENT"
	case 4:
		return "SYN_RECV"
	case 5:
		return "ESTABLISHED"
	case 6:
		return "FIN_WAIT1"
	case 7:
		return "FIN_WAIT2"
	case 8:
		return "CLOSE_WAIT"
	case 9:
		return "CLOSING"
	case 10:
		return "LAST_ACK"
	case 11:
		return "TIME_WAIT"
	case 12:
		return "DELETE_TCB"
	default:
		return strconv.FormatUint(uint64(state), 10)
	}
}

func snapshotWindowsProcessNames() map[int]string {
	names := map[int]string{
		0: "Idle",
		4: "System",
	}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return names
	}
	defer windows.CloseHandle(snap)

	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	if err := windows.Process32First(snap, &pe); err != nil {
		return names
	}
	for {
		name := windows.UTF16ToString(pe.ExeFile[:])
		if name != "" {
			names[int(pe.ProcessID)] = name
		}
		if err := windows.Process32Next(snap, &pe); err != nil {
			break
		}
	}
	return names
}

func terminatePID(pid int, _ bool) error {
	access := uint32(windows.PROCESS_TERMINATE | windows.SYNCHRONIZE)
	hasSync := true
	h, err := windows.OpenProcess(access, false, uint32(pid))
	if err != nil {
		hasSync = false
		h, err = windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(pid))
		if err != nil {
			return err
		}
	}
	defer windows.CloseHandle(h)

	if err := windows.TerminateProcess(h, 1); err != nil {
		return err
	}
	if hasSync {
		_, _ = windows.WaitForSingleObject(h, 1000)
	}
	return nil
}
