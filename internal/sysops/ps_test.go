package sysops

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/bailicode/saber/internal/cli"
)

func TestParseDarwinPS(t *testing.T) {
	sample := `
    1     0   18432   0.1 /sbin/launchd /sbin/launchd
  412     1  102400  12.6 /usr/local/bin/node node server.js --port 3000
  889   412  524288   4.2 /Applications/Visual Studio Code.app/Contents/MacOS/Electron /Applications/Visual Studio Code.app/Contents/MacOS/Electron --type=renderer --lang=en-US
 1024     1    4096   0.0 /usr/sbin/syslogd
`
	procs, err := parseDarwinPS(sample)
	if err != nil {
		t.Fatalf("parseDarwinPS error: %v", err)
	}
	if len(procs) != 4 {
		t.Fatalf("len(procs) = %d, want 4: %+v", len(procs), procs)
	}

	if procs[0].PID != 1 || procs[0].PPID != 0 || procs[0].Name != "launchd" || procs[0].MemoryBytes != 18432*1024 {
		t.Fatalf("unexpected procs[0]: %+v", procs[0])
	}
	if procs[1].PID != 412 || procs[1].Name != "node" || procs[1].CPUPercent != 12.6 || procs[1].Command != "node server.js --port 3000" {
		t.Fatalf("unexpected procs[1]: %+v", procs[1])
	}
	if procs[2].PID != 889 || procs[2].Name != "Electron" || !strings.Contains(procs[2].Command, "--type=renderer") {
		t.Fatalf("unexpected procs[2] (path with spaces): %+v", procs[2])
	}
	if procs[3].PID != 1024 || procs[3].Name != "syslogd" || procs[3].Command != "/usr/sbin/syslogd" {
		t.Fatalf("unexpected procs[3]: %+v", procs[3])
	}
}

func TestParseLinuxProcFiles(t *testing.T) {
	// Comm contains spaces AND nested parentheses.
	statLine := "2468 (Web Content (3)) S 1357 2468 1357 0 -1 4194304 1200 0 5 0 450 150 0 0 20 0 12 0 987654 1073741824 25000 18446744073709551615 0 0 0 0 0 0 0 0 0 0 0 0 17 2 0 0 0 0 0\n"
	rec, err := parseLinuxProcStat(statLine)
	if err != nil {
		t.Fatalf("parseLinuxProcStat: %v", err)
	}
	if rec.PID != 2468 || rec.Comm != "Web Content (3)" || rec.State != "S" || rec.PPID != 1357 {
		t.Fatalf("unexpected stat record: %+v", rec)
	}
	if rec.UTime != 450 || rec.STime != 150 || rec.StartTime != 987654 {
		t.Fatalf("unexpected stat ticks: %+v", rec)
	}

	statusRaw := "Name:\tnode\nState:\tS (sleeping)\nVmPeak:\t 1200000 kB\nVmRSS:\t   96000 kB\nThreads:\t11\n"
	if got := parseLinuxProcStatusRSS(statusRaw); got != 96000*1024 {
		t.Fatalf("parseLinuxProcStatusRSS = %d, want %d", got, 96000*1024)
	}

	cmdline := []byte("/usr/bin/python3\x00-m\x00http.server\x008000\x00")
	if got := parseLinuxCmdline(cmdline, "python3"); got != "/usr/bin/python3 -m http.server 8000" {
		t.Fatalf("parseLinuxCmdline = %q", got)
	}
	if got := parseLinuxCmdline(nil, "kthreadd"); got != "[kthreadd]" {
		t.Fatalf("parseLinuxCmdline(kernel) = %q, want [kthreadd]", got)
	}
}

func newMockPsRoot(opts *cli.GlobalOptions, deps psDeps, in string) (*cobra.Command, *bytes.Buffer, *bytes.Buffer) {
	root := &cobra.Command{
		Use:           "saber",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return cli.WithExitCode(cli.ExitUsage, err)
	})
	root.PersistentFlags().BoolVar(&opts.JSON, "json", opts.JSON, "")
	root.PersistentFlags().BoolVar(&opts.NoColor, "no-color", opts.NoColor, "")
	root.PersistentFlags().BoolVar(&opts.Quiet, "quiet", opts.Quiet, "")

	psCmd := newPsCmdWithDeps(opts, deps)
	root.AddCommand(psCmd)

	var outBuf, errBuf bytes.Buffer
	root.SetOut(&outBuf)
	root.SetErr(&errBuf)
	root.SetIn(strings.NewReader(in))
	return root, &outBuf, &errBuf
}

func TestPsMockFilteringSortingAndKillGuards(t *testing.T) {
	mockProcs := []ProcessInfo{
		{PID: 4, PPID: 0, Name: "System", MemoryBytes: 256 * 1024, CPUPercent: 0.2, Command: "System"},
		{PID: 555, PPID: 1, Name: "saber.exe", MemoryBytes: 12 << 20, CPUPercent: 1.0, Command: "saber ps"},
		{PID: 1010, PPID: 1, Name: "node.exe", MemoryBytes: 200 << 20, CPUPercent: 5.5, Command: "node api.js"},
		{PID: 1020, PPID: 1, Name: "node.exe", MemoryBytes: 400 << 20, CPUPercent: 2.0, Command: "node worker.js"},
		{PID: 2050, PPID: 1, Name: "postgres", MemoryBytes: 150 << 20, CPUPercent: 18.4, Command: "postgres -D /data"},
	}

	var killedCalls []struct {
		pid   int
		force bool
	}

	deps := psDeps{
		listProcs: func(_ context.Context) ([]ProcessInfo, error) {
			cp := make([]ProcessInfo, len(mockProcs))
			copy(cp, mockProcs)
			return cp, nil
		},
		killProc: func(_ context.Context, pid int, force bool) (string, error) {
			killedCalls = append(killedCalls, struct {
				pid   int
				force bool
			}{pid: pid, force: force})
			if force {
				return "SIGKILL", nil
			}
			return "SIGTERM", nil
		},
		selfPID: func() int { return 555 },
	}

	// 1. Sort by CPU + regex filter + JSON
	opts := &cli.GlobalOptions{}
	root, outBuf, _ := newMockPsRoot(opts, deps, "")
	root.SetArgs([]string{"ps", "node|postgres", "--regex", "--sort", "cpu", "-n", "2", "--json"})
	if err := root.Execute(); err != nil {
		t.Fatalf("ps regex cpu failed: %v", err)
	}
	var got []ProcessInfo
	if err := json.Unmarshal(outBuf.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal ps json: %v", err)
	}
	if len(got) != 2 || got[0].PID != 2050 || got[1].PID != 1010 {
		t.Fatalf("unexpected sorted regex results: %+v", got)
	}

	// 2. Invalid --sort and invalid --regex -> ExitUsage (2)
	for _, badArgs := range [][]string{
		{"ps", "--sort", "bogus"},
		{"ps", "[unclosed", "--regex"},
		{"ps", "-n", "-5"},
	} {
		o := &cli.GlobalOptions{}
		r, _, _ := newMockPsRoot(o, deps, "")
		r.SetArgs(badArgs)
		if code := cli.ExitCode(r.Execute()); code != cli.ExitUsage {
			t.Fatalf("args %v: ExitCode = %d, want ExitUsage(%d)", badArgs, code, cli.ExitUsage)
		}
	}

	// 3. Refuses PID <= 4 and self PID (numeric and by name) with ExitConflict (3)
	for _, protected := range []string{"0", "1", "4", "-2", "555", "saber", "System"} {
		o := &cli.GlobalOptions{}
		r, _, _ := newMockPsRoot(o, deps, "")
		r.SetArgs([]string{"ps", "kill", "-y", "--", protected})
		err := r.Execute()
		if code := cli.ExitCode(err); code != cli.ExitConflict {
			t.Fatalf("ps kill %s: ExitCode(%v) = %d, want ExitConflict(%d)", protected, err, code, cli.ExitConflict)
		}
	}

	// 4. Multiple matches for "node" without --all -> ExitConflict (3) and stderr lists matches while stdout stays empty
	{
		o := &cli.GlobalOptions{}
		r, outB, errB := newMockPsRoot(o, deps, "")
		r.SetArgs([]string{"ps", "kill", "node", "-y"})
		err := r.Execute()
		if code := cli.ExitCode(err); code != cli.ExitConflict {
			t.Fatalf("ps kill node (no --all): ExitCode(%v) = %d, want ExitConflict(%d)", err, code, cli.ExitConflict)
		}
		if outB.Len() != 0 {
			t.Fatalf("expected empty stdout on conflict, got: %q", outB.String())
		}
		if !strings.Contains(errB.String(), "1010") || !strings.Contains(errB.String(), "1020") {
			t.Fatalf("expected matching PIDs on stderr, got: %q", errB.String())
		}
	}

	// 5. Non-interactive EOF without -y -> ExitCanceled (4)
	{
		o := &cli.GlobalOptions{}
		r, _, _ := newMockPsRoot(o, deps, "")
		r.SetArgs([]string{"ps", "kill", "2050"})
		err := r.Execute()
		if code := cli.ExitCode(err); code != cli.ExitCanceled {
			t.Fatalf("ps kill EOF without -y: ExitCode(%v) = %d, want ExitCanceled(%d)", err, code, cli.ExitCanceled)
		}
	}

	// 6. Interactive decline "n\n" -> ExitCanceled (4)
	{
		o := &cli.GlobalOptions{}
		r, _, _ := newMockPsRoot(o, deps, "n\n")
		r.SetArgs([]string{"ps", "kill", "2050"})
		err := r.Execute()
		if code := cli.ExitCode(err); code != cli.ExitCanceled {
			t.Fatalf("ps kill 'n': ExitCode(%v) = %d, want ExitCanceled(%d)", err, code, cli.ExitCanceled)
		}
	}

	// 7. Interactive "yes\n" with --all and --force -> terminates both node processes
	{
		killedCalls = nil
		o := &cli.GlobalOptions{}
		r, outB, _ := newMockPsRoot(o, deps, "yes\n")
		r.SetArgs([]string{"ps", "kill", "node", "--all", "--force", "--json"})
		if err := r.Execute(); err != nil {
			t.Fatalf("ps kill node --all --force failed: %v", err)
		}
		if len(killedCalls) != 2 || killedCalls[0].pid != 1010 || killedCalls[1].pid != 1020 || !killedCalls[0].force {
			t.Fatalf("unexpected kill calls: %+v", killedCalls)
		}
		var payload struct {
			Count  int             `json:"count"`
			Killed []KilledProcess `json:"killed"`
		}
		if err := json.Unmarshal(outB.Bytes(), &payload); err != nil || payload.Count != 2 {
			t.Fatalf("unexpected kill JSON: %s (%v)", outB.String(), err)
		}
	}
}

func TestPsSleepHelperProcess(_ *testing.T) {
	if os.Getenv("SABER_TEST_PS_SLEEP") != "1" {
		return
	}
	time.Sleep(30 * time.Second)
}

func TestPsLiveListAndKillRealSubprocess(t *testing.T) {
	// Live list
	root := cli.NewRootCmd()
	var outBuf bytes.Buffer
	root.SetOut(&outBuf)
	root.SetErr(&bytes.Buffer{})
	root.SetArgs([]string{"ps", "-n", "5"})
	if err := root.Execute(); err != nil {
		t.Fatalf("live saber ps failed: %v", err)
	}
	if !strings.Contains(outBuf.String(), "PID") || !strings.Contains(outBuf.String(), "MEM") {
		t.Fatalf("unexpected live ps output:\n%s", outBuf.String())
	}

	// Spawn a real sleeping child process and terminate it via `saber ps kill <pid> -y`
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	child := exec.Command(exe, "-test.run=^TestPsSleepHelperProcess$")
	child.Env = append(os.Environ(), "SABER_TEST_PS_SLEEP=1")
	if err := child.Start(); err != nil {
		t.Fatalf("start helper child: %v", err)
	}
	childPID := child.Process.Pid
	t.Cleanup(func() {
		_ = child.Process.Kill()
		_ = child.Wait()
	})

	killRoot := cli.NewRootCmd()
	outBuf.Reset()
	killRoot.SetOut(&outBuf)
	killRoot.SetErr(&bytes.Buffer{})
	killRoot.SetArgs([]string{"ps", "kill", strconv.Itoa(childPID), "-y"})
	if err := killRoot.Execute(); err != nil {
		t.Fatalf("saber ps kill %d -y failed: %v", childPID, err)
	}

	waitDone := make(chan error, 1)
	go func() {
		waitDone <- child.Wait()
	}()
	select {
	case <-waitDone:
	case <-time.After(5 * time.Second):
		t.Fatalf("child process %d did not exit within 5s after saber ps kill", childPID)
	}
}
