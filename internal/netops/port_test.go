package netops

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bailicode/saber/internal/cli"
)

func execRootArgs(t *testing.T, stdin io.Reader, args ...string) (string, string, int, error) {
	t.Helper()
	root := cli.NewRootCmd()
	var outBuf, errBuf bytes.Buffer
	root.SetOut(&outBuf)
	root.SetErr(&errBuf)
	if stdin != nil {
		root.SetIn(stdin)
	} else {
		root.SetIn(strings.NewReader(""))
	}
	root.SetArgs(args)
	err := root.Execute()
	return outBuf.String(), errBuf.String(), cli.ExitCode(err), err
}

func TestParseLsof(t *testing.T) {
	fixture := `COMMAND     PID   USER   FD   TYPE             DEVICE SIZE/OFF NODE NAME
rapportd    412   htop    4u  IPv4 0x1111111111111111      0t0  TCP *:49152 (LISTEN)
rapportd    412   htop    5u  IPv6 0x2222222222222222      0t0  TCP *:49152 (LISTEN)
node      18420   htop   22u  IPv6 0x3333333333333333      0t0  TCP [::1]:3000 (LISTEN)
Code\x20H  2200   htop   10u  IPv4 0x4444444444444444      0t0  TCP 127.0.0.1:8080 (LISTEN)
Chrome     1024   htop   31u  IPv4 0x5555555555555555      0t0  TCP 192.168.1.50:54321->142.250.80.46:443 (ESTABLISHED)
mDNSRespo   188 _mdnsr    7u  IPv4 0x6666666666666666      0t0  UDP *:5353
wireguard   901   root    9u  IPv4 0x7777777777777777      0t0  UDP 192.168.1.50:51820->203.0.113.10:51820
`
	entries, err := parseLsof(fixture)
	if err != nil {
		t.Fatalf("parseLsof failed: %v", err)
	}
	if len(entries) != 7 {
		t.Fatalf("len(entries) = %d, want 7: %+v", len(entries), entries)
	}

	if entries[0].LocalAddr != "0.0.0.0" || entries[0].Port != 49152 || entries[0].State != "LISTEN" || entries[0].PID != 412 {
		t.Fatalf("unexpected entry[0]: %+v", entries[0])
	}
	if entries[1].LocalAddr != "::" || entries[1].Port != 49152 || entries[1].State != "LISTEN" {
		t.Fatalf("unexpected entry[1] IPv6 wildcard: %+v", entries[1])
	}
	if entries[2].LocalAddr != "::1" || entries[2].Port != 3000 || entries[2].Process != "node" {
		t.Fatalf("unexpected entry[2]: %+v", entries[2])
	}
	if entries[3].Process != "Code H" || entries[3].Port != 8080 {
		t.Fatalf("expected unescaped lsof command 'Code H', got %+v", entries[3])
	}
	if entries[4].State != "ESTABLISHED" || entries[4].RemoteAddr != "142.250.80.46:443" {
		t.Fatalf("unexpected entry[4]: %+v", entries[4])
	}
	if entries[5].Proto != "UDP" || entries[5].State != "UNCONN" || entries[5].Port != 5353 {
		t.Fatalf("unexpected entry[5] UDP listener: %+v", entries[5])
	}
	if entries[6].Proto != "UDP" || entries[6].State != "ESTABLISHED" || entries[6].RemoteAddr != "203.0.113.10:51820" {
		t.Fatalf("unexpected entry[6] connected UDP: %+v", entries[6])
	}
}

func TestParseProcNet(t *testing.T) {
	owners := map[uint64]ProcSocketOwner{
		10001: {PID: 1122, Process: "sshd"},
		10002: {PID: 3344, Process: "vite"},
		10003: {PID: 5566, Process: "postgres"},
		10004: {PID: 7788, Process: "coredns"},
	}

	tcpFixture := `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 00000000:0016 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 10001 1 0000000000000000 100 0 0 10 0
   1: 0100007F:1F90 0100007F:D431 01 00000000:00000000 00:00000000 00000000  1000        0 10002 1 0000000000000000 20 4 30 10 -1
`
	tcpEntries, err := parseProcNet("tcp", tcpFixture, owners)
	if err != nil {
		t.Fatalf("parseProcNet(tcp) failed: %v", err)
	}
	if len(tcpEntries) != 2 {
		t.Fatalf("len(tcpEntries) = %d, want 2", len(tcpEntries))
	}
	if tcpEntries[0].LocalAddr != "0.0.0.0" || tcpEntries[0].Port != 22 || tcpEntries[0].State != "LISTEN" || tcpEntries[0].PID != 1122 || tcpEntries[0].Process != "sshd" {
		t.Fatalf("unexpected tcpEntries[0]: %+v", tcpEntries[0])
	}
	if tcpEntries[1].LocalAddr != "127.0.0.1" || tcpEntries[1].Port != 8080 || tcpEntries[1].RemoteAddr != "127.0.0.1:54321" || tcpEntries[1].State != "ESTABLISHED" {
		t.Fatalf("unexpected tcpEntries[1]: %+v", tcpEntries[1])
	}

	tcp6Fixture := `  sl  local_address                         remote_address                        st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 00000000000000000000000001000000:0BB8 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 10002 1 0000000000000000 100 0 0 10 0
   1: 0000000000000000FFFF00000100007F:1538 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000    70        0 10003 1 0000000000000000 100 0 0 10 0
`
	tcp6Entries, err := parseProcNet("tcp6", tcp6Fixture, owners)
	if err != nil {
		t.Fatalf("parseProcNet(tcp6) failed: %v", err)
	}
	if len(tcp6Entries) != 2 {
		t.Fatalf("len(tcp6Entries) = %d, want 2", len(tcp6Entries))
	}
	if tcp6Entries[0].LocalAddr != "::1" || tcp6Entries[0].Port != 3000 || tcp6Entries[0].Process != "vite" {
		t.Fatalf("unexpected tcp6Entries[0]: %+v", tcp6Entries[0])
	}
	if tcp6Entries[1].LocalAddr != "127.0.0.1" || tcp6Entries[1].Port != 5432 || tcp6Entries[1].Process != "postgres" {
		t.Fatalf("unexpected tcp6Entries[1]: %+v", tcp6Entries[1])
	}

	udpFixture := `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode ref pointer drops
  12: 00000000:0035 00000000:0000 07 00000000:00000000 00:00000000 00000000     0        0 10004 2 0000000000000000 0
`
	udpEntries, err := parseProcNet("udp", udpFixture, owners)
	if err != nil {
		t.Fatalf("parseProcNet(udp) failed: %v", err)
	}
	if len(udpEntries) != 1 || udpEntries[0].Proto != "UDP" || udpEntries[0].Port != 53 || udpEntries[0].State != "UNCONN" || udpEntries[0].Process != "coredns" {
		t.Fatalf("unexpected udpEntries: %+v", udpEntries)
	}
}

func TestParseNetstatWindowsAndParseSS(t *testing.T) {
	winFixture := `
Active Connections

  Proto  Local Address          Foreign Address        State           PID
  TCP    0.0.0.0:135            0.0.0.0:0              LISTENING       1120
  TCP    127.0.0.1:5173         127.0.0.1:54312        ESTABLISHED     19840
  TCP    [::]:445               [::]:0                 LISTENING       4
  UDP    0.0.0.0:5353           *:*                                    4812
  UDP    [fe80::1%14]:1900      *:*                                    2100
`
	pidMap := map[int]string{
		4:     "System",
		1120:  "svchost.exe",
		19840: "node.exe",
		4812:  "mdns.exe",
		2100:  "ssdp.exe",
	}
	entries, err := parseNetstatWindows(winFixture, pidMap)
	if err != nil {
		t.Fatalf("parseNetstatWindows failed: %v", err)
	}
	if len(entries) != 5 {
		t.Fatalf("len(entries) = %d, want 5: %+v", len(entries), entries)
	}
	if entries[0].State != "LISTEN" || entries[0].Process != "svchost.exe" || entries[0].Port != 135 {
		t.Fatalf("unexpected win entry[0]: %+v", entries[0])
	}
	if entries[2].LocalAddr != "::" || entries[2].Port != 445 || entries[2].PID != 4 || entries[2].Process != "System" {
		t.Fatalf("unexpected win entry[2]: %+v", entries[2])
	}
	if entries[3].Proto != "UDP" || entries[3].State != "UNCONN" || entries[3].Port != 5353 {
		t.Fatalf("unexpected win entry[3]: %+v", entries[3])
	}
	if entries[4].LocalAddr != "fe80::1%14" || entries[4].Port != 1900 {
		t.Fatalf("unexpected win entry[4]: %+v", entries[4])
	}

	ssFixture := `Netid State  Recv-Q Send-Q Local Address:Port  Peer Address:Port Process
udp   UNCONN 0      0      127.0.0.53%lo:53    0.0.0.0:*         users:(("systemd-resolve",pid=612,fd=13))
tcp   LISTEN 0      511          0.0.0.0:80    0.0.0.0:*         users:(("nginx",pid=1234,fd=6))
tcp   LISTEN 0      128             [::]:8080     [::]:*         users:(("saber",pid=9001,fd=8))
`
	ssEntries, err := parseSS(ssFixture)
	if err != nil {
		t.Fatalf("parseSS failed: %v", err)
	}
	if len(ssEntries) != 3 {
		t.Fatalf("len(ssEntries) = %d, want 3: %+v", len(ssEntries), ssEntries)
	}
	if ssEntries[0].LocalAddr != "127.0.0.53" || ssEntries[0].Port != 53 || ssEntries[0].PID != 612 || ssEntries[0].Process != "systemd-resolve" {
		t.Fatalf("unexpected ssEntries[0]: %+v", ssEntries[0])
	}
	if ssEntries[2].LocalAddr != "::" || ssEntries[2].Port != 8080 || ssEntries[2].PID != 9001 {
		t.Fatalf("unexpected ssEntries[2]: %+v", ssEntries[2])
	}
}

func TestPortValidationAndKillGuards(t *testing.T) {
	ports, err := parsePortSpec(":8080, 3000,8080")
	if err != nil || len(ports) != 2 || ports[0] != 8080 || ports[1] != 3000 {
		t.Fatalf("parsePortSpec valid = (%v, %v), want [8080 3000]", ports, err)
	}

	for _, bad := range []string{"", ":", "0", "-5", "65536", "abc", "8080,"} {
		if _, bErr := parsePortSpec(bad); cli.ExitCode(bErr) != cli.ExitUsage {
			t.Fatalf("parsePortSpec(%q) exit code = %d, want %d", bad, cli.ExitCode(bErr), cli.ExitUsage)
		}
	}

	for _, protectedPID := range []int{0, 1, 4, 9999} {
		_, kErr := validateKillTargets([]PortEntry{
			{Proto: "TCP", LocalAddr: "127.0.0.1", Port: 8080, State: "LISTEN", PID: protectedPID, Process: "protected"},
		}, 9999)
		if cli.ExitCode(kErr) != cli.ExitConflict {
			t.Fatalf("validateKillTargets(pid=%d) exit code = %d, want %d", protectedPID, cli.ExitCode(kErr), cli.ExitConflict)
		}
	}

	targets, kErr := validateKillTargets([]PortEntry{
		{Proto: "TCP", LocalAddr: "0.0.0.0", Port: 8080, State: "LISTEN", PID: 5000, Process: "app"},
		{Proto: "TCP", LocalAddr: "::", Port: 3000, State: "LISTEN", PID: 5000, Process: "app"},
	}, 9999)
	if kErr != nil || len(targets) != 1 || len(targets[0].Ports) != 2 || targets[0].Ports[0] != 3000 || targets[0].Ports[1] != 8080 {
		t.Fatalf("validateKillTargets valid = (%+v, %v)", targets, kErr)
	}
}

func TestHelperPortChild(t *testing.T) {
	if os.Getenv("SABER_TEST_PORT_CHILD") != "1" {
		return
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "listen failed: %v\n", err)
		os.Exit(1)
	}
	defer ln.Close()

	port := ln.Addr().(*net.TCPAddr).Port
	_, _ = fmt.Fprintf(os.Stdout, "READY:%d\n", port)
	time.Sleep(30 * time.Second)
}

func TestPortCommandLiveAndSubprocessKill(t *testing.T) {
	// 1. Open in-process listener (owned by os.Getpid())
	selfLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	defer selfLn.Close()
	selfPort := selfLn.Addr().(*net.TCPAddr).Port
	selfPortStr := strconv.Itoa(selfPort)

	// Verify `saber port <selfPort> --check --json`
	stdout, _, code, err := execRootArgs(t, nil, "port", selfPortStr, "--check", "--json")
	if err != nil || code != cli.ExitOK {
		t.Fatalf("port %s --check failed (code=%d): %v", selfPortStr, code, err)
	}
	var inspected []PortEntry
	if uErr := json.Unmarshal([]byte(stdout), &inspected); uErr != nil {
		t.Fatalf("invalid port JSON %q: %v", stdout, uErr)
	}
	if len(inspected) == 0 || inspected[0].Port != uint16(selfPort) || inspected[0].PID != os.Getpid() {
		t.Fatalf("expected own PID %d on port %d, got %+v", os.Getpid(), selfPort, inspected)
	}

	// Verify `saber port --check` without arg -> ExitUsage
	_, _, code, _ = execRootArgs(t, nil, "port", "--check")
	if code != cli.ExitUsage {
		t.Fatalf("port --check without arg code = %d, want %d", code, cli.ExitUsage)
	}

	// Verify `saber port kill <selfPort> -y` refuses os.Getpid() with ExitConflict!
	_, _, code, _ = execRootArgs(t, nil, "port", "kill", selfPortStr, "-y")
	if code != cli.ExitConflict {
		t.Fatalf("port kill selfPort code = %d, want %d (ExitConflict)", code, cli.ExitConflict)
	}

	// 2. Spawn helper child process with its own listening port
	child := exec.Command(os.Args[0], "-test.run=^TestHelperPortChild$")
	child.Env = append(os.Environ(), "SABER_TEST_PORT_CHILD=1")
	childOut, err := child.StdoutPipe()
	if err != nil {
		t.Fatalf("StdoutPipe: %v", err)
	}
	if err := child.Start(); err != nil {
		t.Fatalf("child.Start: %v", err)
	}
	t.Cleanup(func() {
		if child.Process != nil {
			_ = child.Process.Kill()
			_ = child.Wait()
		}
	})

	lineCh := make(chan string, 1)
	go func() {
		rd := bufio.NewReader(childOut)
		line, _ := rd.ReadString('\n')
		lineCh <- strings.TrimSpace(line)
	}()

	var readyLine string
	select {
	case readyLine = <-lineCh:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for helper child port")
	}
	if !strings.HasPrefix(readyLine, "READY:") {
		t.Fatalf("unexpected child ready output: %q", readyLine)
	}
	childPortStr := strings.TrimPrefix(readyLine, "READY:")

	// Non-interactive EOF without -y -> ExitCanceled
	_, _, code, _ = execRootArgs(t, strings.NewReader(""), "port", "kill", childPortStr)
	if code != cli.ExitCanceled {
		t.Fatalf("port kill EOF without -y code = %d, want %d", code, cli.ExitCanceled)
	}

	// Explicit "n" decline -> ExitCanceled
	_, _, code, _ = execRootArgs(t, strings.NewReader("n\n"), "port", "kill", childPortStr)
	if code != cli.ExitCanceled {
		t.Fatalf("port kill 'n' code = %d, want %d", code, cli.ExitCanceled)
	}

	// Confirm with `-y --json` -> terminates child cleanly
	killJSON, _, code, err := execRootArgs(t, nil, "port", "kill", childPortStr, "-y", "--json")
	if err != nil || code != cli.ExitOK {
		t.Fatalf("port kill -y failed (code=%d): %v", code, err)
	}
	var killRes []KillResult
	if uErr := json.Unmarshal([]byte(killJSON), &killRes); uErr != nil || len(killRes) != 1 || !killRes[0].Killed {
		t.Fatalf("unexpected port kill JSON %q: %v", killJSON, uErr)
	}

	_ = child.Wait()

	// Verify port is now unused (`--check` returns ExitError)
	deadline := time.Now().Add(2 * time.Second)
	for {
		_, _, code, _ = execRootArgs(t, nil, "port", childPortStr, "--check", "--json")
		if code == cli.ExitError {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("expected port %s to be free (ExitError), still got code=%d", childPortStr, code)
		}
		time.Sleep(40 * time.Millisecond)
	}
}

func TestConcurrentNewRootCmdFlagIsolation(t *testing.T) {
	errCh := make(chan error, 8)
	for i := 0; i < 8; i++ {
		useJSON := i%2 == 0
		go func(jsonMode bool) {
			root := cli.NewRootCmd()
			var outBuf, errBuf bytes.Buffer
			root.SetOut(&outBuf)
			root.SetErr(&errBuf)
			args := []string{"ip", "cidr", "192.168.10.5/24"}
			if jsonMode {
				args = append(args, "--json")
			}
			root.SetArgs(args)
			if err := root.Execute(); err != nil {
				errCh <- err
				return
			}
			s := strings.TrimSpace(outBuf.String())
			if jsonMode && !strings.HasPrefix(s, "{") {
				errCh <- fmt.Errorf("expected JSON output, got %q", s)
				return
			}
			if !jsonMode && strings.HasPrefix(s, "{") {
				errCh <- fmt.Errorf("expected plain table output, got JSON %q", s)
				return
			}
			errCh <- nil
		}(useJSON)
	}
	for i := 0; i < 8; i++ {
		if err := <-errCh; err != nil {
			t.Fatal(err)
		}
	}
}
