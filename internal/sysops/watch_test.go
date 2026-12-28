package sysops

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bailicode/saber/internal/cli"
)

// TestWatchHelperProcess acts as a deterministic cross-platform target command for `saber watch` tests.
func TestWatchHelperProcess(_ *testing.T) {
	mode := os.Getenv("SABER_WATCH_HELPER_MODE")
	if mode == "" {
		return
	}
	stateFile := os.Getenv("SABER_WATCH_STATE_FILE")
	runIdx := bumpHelperCounter(stateFile)

	switch mode {
	case "echo":
		fmt.Printf("tick-%d\n", runIdx)
		os.Exit(0)

	case "on-change":
		// Runs 1 & 2 print "SAME-A", Runs 3 & 4 print "SAME-B"
		if runIdx <= 2 {
			fmt.Println("SAME-A")
		} else {
			fmt.Println("SAME-B")
		}
		os.Exit(0)

	case "until-ok":
		// Fails on runs 1 & 2 with exit 3, succeeds on run 3 with exit 0
		fmt.Printf("attempt-%d\n", runIdx)
		if runIdx < 3 {
			os.Exit(3)
		}
		os.Exit(0)

	case "until-fail":
		// Succeeds on run 1, fails on run 2 with exit 7
		fmt.Printf("check-%d\n", runIdx)
		if runIdx >= 2 {
			os.Exit(7)
		}
		os.Exit(0)

	case "slow":
		time.Sleep(3 * time.Second)
		os.Exit(0)

	case "args":
		fmt.Println(strings.Join(os.Args[1:], " "))
		os.Exit(0)

	case "grandchild-sleep":
		if pidFile := os.Getenv("SABER_WATCH_PID_FILE"); pidFile != "" {
			_ = os.WriteFile(pidFile, []byte(strconv.Itoa(os.Getpid())), 0o644)
		}
		time.Sleep(8 * time.Second)
		os.Exit(0)
	}
}

func bumpHelperCounter(path string) int {
	if path == "" {
		return 1
	}
	raw, _ := os.ReadFile(path)
	n, _ := strconv.Atoi(strings.TrimSpace(string(raw)))
	n++
	_ = os.WriteFile(path, []byte(strconv.Itoa(n)), 0o644)
	return n
}

func TestWatchCountQuietShellAndStdoutPurity(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	stateFile := filepath.Join(t.TempDir(), "counter.txt")
	t.Setenv("SABER_WATCH_HELPER_MODE", "echo")
	t.Setenv("SABER_WATCH_STATE_FILE", stateFile)

	// 1. Direct multi-arg exec: headers go to stderr, stdout is pure command output
	root := cli.NewRootCmd()
	var outBuf, errBuf bytes.Buffer
	root.SetOut(&outBuf)
	root.SetErr(&errBuf)
	root.SetArgs([]string{"watch", "-n", "15ms", "-c", "3", "--", exe, "-test.run=^TestWatchHelperProcess$"})
	if err := root.Execute(); err != nil {
		t.Fatalf("saber watch -c 3 failed: %v", err)
	}
	if got := outBuf.String(); got != "tick-1\ntick-2\ntick-3\n" {
		t.Fatalf("unexpected watch stdout: %q", got)
	}
	for _, wantHdr := range []string{"[run #1 |", "[run #2 |", "[run #3 |", "exit 0]"} {
		if !strings.Contains(errBuf.String(), wantHdr) {
			t.Fatalf("watch stderr missing %q:\n%s", wantHdr, errBuf.String())
		}
	}

	// 2. Quiet mode (-q) suppresses stderr headers completely
	qRoot := cli.NewRootCmd()
	outBuf.Reset()
	errBuf.Reset()
	qRoot.SetOut(&outBuf)
	qRoot.SetErr(&errBuf)
	qRoot.SetArgs([]string{"-q", "watch", "-n", "10ms", "-c", "2", "--", exe, "-test.run=^TestWatchHelperProcess$"})
	if err := qRoot.Execute(); err != nil {
		t.Fatalf("saber -q watch failed: %v", err)
	}
	if errBuf.Len() != 0 {
		t.Fatalf("expected empty stderr in -q mode, got: %q", errBuf.String())
	}
	if outBuf.String() != "tick-4\ntick-5\n" {
		t.Fatalf("unexpected quiet stdout: %q", outBuf.String())
	}

	// 3. Single-string shell syntax execution ("echo hello-shell")
	shRoot := cli.NewRootCmd()
	outBuf.Reset()
	errBuf.Reset()
	shRoot.SetOut(&outBuf)
	shRoot.SetErr(&errBuf)
	shRoot.SetArgs([]string{"watch", "-c", "1", "-n", "10ms", "echo hello-watch-shell"})
	if err := shRoot.Execute(); err != nil {
		t.Fatalf("saber watch shell failed: %v", err)
	}
	if !strings.Contains(outBuf.String(), "hello-watch-shell") {
		t.Fatalf("unexpected shell stdout: %q", outBuf.String())
	}
}

func TestWatchPassesChildFlagsThroughWithoutDoubleDash(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	t.Setenv("SABER_WATCH_HELPER_MODE", "args")
	t.Setenv("SABER_WATCH_STATE_FILE", filepath.Join(t.TempDir(), "args.txt"))

	// No `--` before <cmd>: `-test.run`, `-s`, `--flag` must all reach the child untouched.
	root := cli.NewRootCmd()
	var outBuf, errBuf bytes.Buffer
	root.SetOut(&outBuf)
	root.SetErr(&errBuf)
	root.SetArgs([]string{"watch", "-c", "1", "-n", "10ms", exe, "-test.run=^TestWatchHelperProcess$", "--", "-s", "--flag", "-c", "9"})
	if err := root.Execute(); err != nil {
		t.Fatalf("watch with child flags failed: %v (stderr=%q)", err, errBuf.String())
	}
	got := strings.TrimSpace(outBuf.String())
	if !strings.HasSuffix(got, "-- -s --flag -c 9") || !strings.Contains(got, "-test.run=^TestWatchHelperProcess$") {
		t.Fatalf("child did not receive its flags verbatim: %q", got)
	}
	if strings.Count(errBuf.String(), "[run #") != 1 {
		t.Fatalf("watch's own -c 1 was not honored: %q", errBuf.String())
	}
}

func TestWatchTimeoutKillsShellGrandchildTree(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	pidFile := filepath.Join(t.TempDir(), "grandchild.pid")
	t.Setenv("SABER_WATCH_HELPER_MODE", "grandchild-sleep")
	t.Setenv("SABER_WATCH_STATE_FILE", filepath.Join(t.TempDir(), "gc.txt"))
	t.Setenv("SABER_WATCH_PID_FILE", pidFile)

	// Forced shell mode: the helper runs as a grandchild under cmd.exe / sh.
	// No regex anchors: `^` is cmd.exe's escape character.
	shellLine := `"` + exe + `" -test.run=TestWatchHelperProcess`
	root := cli.NewRootCmd()
	var outBuf bytes.Buffer
	root.SetOut(&outBuf)
	root.SetErr(&bytes.Buffer{})
	root.SetArgs([]string{"watch", "--shell", "-c", "1", "-t", "1500ms", "--json", shellLine})
	start := time.Now()
	if err := root.Execute(); err != nil {
		t.Fatalf("watch --shell -t failed: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("watch shell timeout took too long: %s", elapsed)
	}
	var rep WatchReport
	if err := json.Unmarshal(outBuf.Bytes(), &rep); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(rep.Runs) != 1 || !rep.Runs[0].TimedOut || rep.Runs[0].ExitCode != 124 {
		t.Fatalf("expected timeout record, got %+v", rep.Runs)
	}

	raw, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("grandchild never started (no pid file): %v", err)
	}
	gcPID, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || gcPID <= 0 {
		t.Fatalf("bad grandchild pid %q", string(raw))
	}

	deadline := time.Now().Add(3 * time.Second)
	for {
		procs, err := listProcessesOS(context.Background())
		if err != nil {
			t.Fatalf("listProcessesOS: %v", err)
		}
		alive := false
		for _, p := range procs {
			if p.PID == gcPID {
				alive = true
				break
			}
		}
		if !alive {
			return
		}
		if time.Now().After(deadline) {
			if proc, findErr := os.FindProcess(gcPID); findErr == nil {
				_ = proc.Kill()
			}
			t.Fatalf("grandchild PID %d survived watch timeout (orphaned process tree)", gcPID)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func TestWatchOnChangeUntilOKUntilFailAndTimeout(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}

	// 1. --on-change (text & --json)
	{
		stateFile := filepath.Join(t.TempDir(), "chg.txt")
		t.Setenv("SABER_WATCH_HELPER_MODE", "on-change")
		t.Setenv("SABER_WATCH_STATE_FILE", stateFile)

		root := cli.NewRootCmd()
		var outBuf bytes.Buffer
		root.SetOut(&outBuf)
		root.SetErr(&bytes.Buffer{})
		root.SetArgs([]string{"watch", "--on-change", "-n", "10ms", "-c", "4", "--", exe, "-test.run=^TestWatchHelperProcess$"})
		if err := root.Execute(); err != nil {
			t.Fatalf("watch --on-change failed: %v", err)
		}
		if got := outBuf.String(); got != "SAME-A\nSAME-B\n" {
			t.Fatalf("watch --on-change stdout = %q, want %q", got, "SAME-A\nSAME-B\n")
		}

		// Reset counter and verify --json records TotalRuns=4, len(Runs)=2
		_ = os.Remove(stateFile)
		jRoot := cli.NewRootCmd()
		outBuf.Reset()
		jRoot.SetOut(&outBuf)
		jRoot.SetErr(&bytes.Buffer{})
		jRoot.SetArgs([]string{"watch", "--on-change", "-n", "10ms", "-c", "4", "--json", "--", exe, "-test.run=^TestWatchHelperProcess$"})
		if err := jRoot.Execute(); err != nil {
			t.Fatalf("watch --on-change --json failed: %v", err)
		}
		var rep WatchReport
		if err := json.Unmarshal(outBuf.Bytes(), &rep); err != nil {
			t.Fatalf("unmarshal watch json: %v", err)
		}
		if rep.TotalRuns != 4 || len(rep.Runs) != 2 || rep.Runs[0].Run != 1 || rep.Runs[1].Run != 3 {
			t.Fatalf("unexpected --on-change report: %+v", rep)
		}
	}

	// 2. --until-ok stops as soon as command exits 0 (run #3) and exits 0
	{
		stateFile := filepath.Join(t.TempDir(), "ok.txt")
		t.Setenv("SABER_WATCH_HELPER_MODE", "until-ok")
		t.Setenv("SABER_WATCH_STATE_FILE", stateFile)

		root := cli.NewRootCmd()
		var outBuf bytes.Buffer
		root.SetOut(&outBuf)
		root.SetErr(&bytes.Buffer{})
		root.SetArgs([]string{"watch", "--until-ok", "-n", "10ms", "-c", "10", "--", exe, "-test.run=^TestWatchHelperProcess$"})
		if err := root.Execute(); err != nil {
			t.Fatalf("watch --until-ok failed: %v", err)
		}
		if got := outBuf.String(); got != "attempt-1\nattempt-2\nattempt-3\n" {
			t.Fatalf("watch --until-ok stdout = %q", got)
		}
	}

	// 3. --until-fail stops on run #2 and propagates exact non-zero exit code (7)
	{
		stateFile := filepath.Join(t.TempDir(), "fail.txt")
		t.Setenv("SABER_WATCH_HELPER_MODE", "until-fail")
		t.Setenv("SABER_WATCH_STATE_FILE", stateFile)

		root := cli.NewRootCmd()
		var outBuf bytes.Buffer
		root.SetOut(&outBuf)
		root.SetErr(&bytes.Buffer{})
		root.SetArgs([]string{"watch", "--until-fail", "-n", "10ms", "-c", "10", "--", exe, "-test.run=^TestWatchHelperProcess$"})
		runErr := root.Execute()
		if got := cli.ExitCode(runErr); got != 7 {
			t.Fatalf("watch --until-fail ExitCode(%v) = %d, want 7", runErr, got)
		}
		if got := outBuf.String(); got != "check-1\ncheck-2\n" {
			t.Fatalf("watch --until-fail stdout = %q", got)
		}
	}

	// 4. -t/--timeout kills slow command promptly without hanging
	{
		t.Setenv("SABER_WATCH_HELPER_MODE", "slow")
		t.Setenv("SABER_WATCH_STATE_FILE", filepath.Join(t.TempDir(), "slow.txt"))

		start := time.Now()
		root := cli.NewRootCmd()
		var outBuf bytes.Buffer
		root.SetOut(&outBuf)
		root.SetErr(&bytes.Buffer{})
		root.SetArgs([]string{"watch", "-c", "1", "-t", "80ms", "--json", "--", exe, "-test.run=^TestWatchHelperProcess$"})
		if err := root.Execute(); err != nil {
			t.Fatalf("watch -t 80ms failed: %v", err)
		}
		if elapsed := time.Since(start); elapsed > 2*time.Second {
			t.Fatalf("watch timeout took too long: %s", elapsed)
		}
		var rep WatchReport
		if err := json.Unmarshal(outBuf.Bytes(), &rep); err != nil {
			t.Fatalf("unmarshal timeout json: %v", err)
		}
		if len(rep.Runs) != 1 || !rep.Runs[0].TimedOut || rep.Runs[0].ExitCode != 124 {
			t.Fatalf("expected TimedOut=true ExitCode=124, got %+v", rep.Runs)
		}
	}

	// 5. Validation errors -> ExitUsage (2)
	for _, bad := range [][]string{
		{"watch", "--until-ok", "--until-fail", "echo hi"},
		{"watch", "-n", "0s", "echo hi"},
		{"watch", "-c", "-1", "echo hi"},
		{"watch", "-t", "-1s", "echo hi"},
	} {
		r := cli.NewRootCmd()
		r.SetOut(&bytes.Buffer{})
		r.SetErr(&bytes.Buffer{})
		r.SetArgs(bad)
		if got := cli.ExitCode(r.Execute()); got != cli.ExitUsage {
			t.Fatalf("args %v: ExitCode = %d, want %d", bad, got, cli.ExitUsage)
		}
	}
}
