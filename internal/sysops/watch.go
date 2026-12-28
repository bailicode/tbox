package sysops

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/bailicode/saber/internal/cli"
)

// WatchRunRecord captures a single execution iteration of `saber watch`.
type WatchRunRecord struct {
	Run        int    `json:"run"`
	StartedAt  string `json:"started_at"`
	DurationMs int64  `json:"duration_ms"`
	ExitCode   int    `json:"exit_code"`
	TimedOut   bool   `json:"timed_out,omitempty"`
	Changed    bool   `json:"changed"`
	Stdout     string `json:"stdout"`
	Stderr     string `json:"stderr,omitempty"`
}

// WatchReport represents the structured `--json` payload for `saber watch`.
type WatchReport struct {
	Command   []string         `json:"command"`
	Shell     bool             `json:"shell"`
	Interval  string           `json:"interval"`
	TotalRuns int              `json:"total_runs"`
	Runs      []WatchRunRecord `json:"runs"`
}

// NewWatchCmd constructs the `saber watch` command.
func NewWatchCmd(opts *cli.GlobalOptions) *cobra.Command {
	var (
		interval  time.Duration
		count     int
		timeout   time.Duration
		untilOK   bool
		untilFail bool
		onChange  bool
		forceSh   bool
	)

	cmd := &cobra.Command{
		Use:   "watch [flags] <cmd> [args...]",
		Short: "Execute a command periodically with change detection and exit conditions",
		Long:  "Run a command on a fixed interval, printing run metadata headers to stderr and command output to stdout.\nWatch flags must come before <cmd>; everything after <cmd> is passed to the child unchanged.\nOn timeout or interrupt the whole child process tree is terminated.",
		Example: strings.Join([]string{
			"  saber watch -n 1s -c 5 \"echo hello\"",
			"  saber watch --until-ok -n 500ms curl -fsS http://127.0.0.1:8080/health",
			"  saber watch --on-change -n 2s git status -s",
		}, "\n"),
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if interval <= 0 {
				return cli.NewExitErrorf(cli.ExitUsage, "--interval must be > 0, got %s", interval)
			}
			if count < 0 {
				return cli.NewExitErrorf(cli.ExitUsage, "--count must be >= 0, got %d", count)
			}
			if timeout < 0 {
				return cli.NewExitErrorf(cli.ExitUsage, "--timeout must be >= 0, got %s", timeout)
			}
			if untilOK && untilFail {
				return cli.NewExitErrorf(cli.ExitUsage, "--until-ok and --until-fail cannot be used together")
			}

			baseCtx := cmd.Context()
			if baseCtx == nil {
				baseCtx = context.Background()
			}
			sigCtx, stopSig := signal.NotifyContext(baseCtx, os.Interrupt, syscall.SIGTERM)
			defer stopSig()

			useShell := shouldUseShell(args, forceSh)
			outW := cmd.OutOrStdout()
			errW := cmd.ErrOrStderr()
			isJSON := opts != nil && opts.JSON
			isQuiet := opts != nil && opts.Quiet

			report := WatchReport{
				Command:  append([]string(nil), args...),
				Shell:    useShell,
				Interval: interval.String(),
				Runs:     []WatchRunRecord{},
			}

			var (
				prevOut      string
				prevErr      string
				runNum       int
				lastExitCode int
				finalErr     error
			)

			for {
				if sigCtx.Err() != nil {
					break
				}
				runNum++
				rec := executeWatchIteration(sigCtx, runNum, args, useShell, timeout)

				// If interrupted by SIGINT/SIGTERM mid-command, stop cleanly without recording a bogus failure.
				if sigCtx.Err() != nil && !rec.TimedOut && rec.ExitCode != 0 && rec.Stdout == "" && rec.Stderr == "" {
					runNum--
					break
				}

				changed := runNum == 1 || rec.Stdout != prevOut || rec.Stderr != prevErr
				rec.Changed = changed
				prevOut = rec.Stdout
				prevErr = rec.Stderr
				lastExitCode = rec.ExitCode
				report.TotalRuns = runNum

				emit := !onChange || changed
				if emit {
					if isJSON {
						report.Runs = append(report.Runs, rec)
					} else {
						if !isQuiet {
							writeWatchHeader(errW, opts, rec)
						}
						if rec.Stdout != "" {
							if _, wErr := io.WriteString(outW, rec.Stdout); wErr != nil {
								return wErr
							}
						}
						if rec.Stderr != "" && !isQuiet {
							_, _ = io.WriteString(errW, rec.Stderr)
						}
					}
				}

				if untilOK && rec.ExitCode == 0 {
					break
				}
				if untilFail && rec.ExitCode != 0 {
					propCode := rec.ExitCode
					if propCode <= 0 {
						propCode = cli.ExitError
					}
					finalErr = cli.NewExitErrorf(propCode, "watched command failed on run #%d with exit code %d", runNum, propCode)
					break
				}
				if count > 0 && runNum >= count {
					if untilOK && lastExitCode != 0 {
						propCode := lastExitCode
						if propCode <= 0 {
							propCode = cli.ExitError
						}
						finalErr = cli.NewExitErrorf(propCode, "watched command did not exit 0 within %d run(s) (last exit code %d)", count, propCode)
					}
					break
				}

				timer := time.NewTimer(interval)
				select {
				case <-sigCtx.Done():
					timer.Stop()
				case <-timer.C:
				}
				if sigCtx.Err() != nil {
					break
				}
			}

			if isJSON {
				if wErr := cli.WriteJSON(outW, report); wErr != nil {
					return wErr
				}
			}
			return finalErr
		},
	}

	cmd.Flags().DurationVarP(&interval, "interval", "n", 2*time.Second, "Interval between command executions")
	cmd.Flags().IntVarP(&count, "count", "c", 0, "Maximum number of executions (0 for infinite)")
	cmd.Flags().DurationVarP(&timeout, "timeout", "t", 0, "Per-execution timeout (0 for no timeout)")
	cmd.Flags().BoolVar(&untilOK, "until-ok", false, "Stop and exit 0 as soon as the command exits 0")
	cmd.Flags().BoolVar(&untilFail, "until-fail", false, "Stop and propagate non-zero exit code when the command fails")
	cmd.Flags().BoolVar(&onChange, "on-change", false, "Only emit output when stdout or stderr changes from the previous run")
	cmd.Flags().BoolVar(&forceSh, "shell", false, "Force executing command via system shell (cmd.exe /C or sh -c)")
	// Everything after the first positional (<cmd>) belongs to the child command,
	// so `saber watch git status -s` passes `-s` to git instead of parsing it here.
	cmd.Flags().SetInterspersed(false)

	return cmd
}

func shouldUseShell(args []string, forceShell bool) bool {
	if forceShell {
		return true
	}
	if len(args) == 1 {
		s := strings.TrimSpace(args[0])
		if strings.ContainsAny(s, " \t\n|&;<>()$`\"'*?%") {
			if fi, err := os.Stat(s); err == nil && !fi.IsDir() {
				return false
			}
			return true
		}
	}
	if runtime.GOOS == "windows" && len(args) >= 1 && isWindowsShellBuiltin(args[0]) {
		if _, err := exec.LookPath(args[0]); err != nil {
			return true
		}
	}
	return false
}

func isWindowsShellBuiltin(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "echo", "dir", "type", "ver", "set", "cd", "cls", "copy", "del", "erase", "md", "mkdir", "rd", "rmdir", "ren", "rename":
		return true
	default:
		return false
	}
}

func executeWatchIteration(parentCtx context.Context, runNum int, args []string, useShell bool, timeout time.Duration) WatchRunRecord {
	runCtx := parentCtx
	var cancel context.CancelFunc
	if timeout > 0 {
		runCtx, cancel = context.WithTimeout(parentCtx, timeout)
		defer cancel()
	}

	var c *exec.Cmd
	if useShell {
		cmdline := args[0]
		if len(args) > 1 {
			cmdline = strings.Join(args, " ")
		}
		c = buildShellCommand(runCtx, cmdline)
	} else {
		c = exec.CommandContext(runCtx, args[0], args[1:]...)
	}
	c.WaitDelay = 150 * time.Millisecond

	var stdoutBuf, stderrBuf bytes.Buffer
	c.Stdout = &stdoutBuf
	c.Stderr = &stderrBuf

	tree := setupProcTree(c)
	start := time.Now()
	err := c.Start()
	if err == nil {
		tree.attach(c)
		err = c.Wait()
	}
	tree.release()
	dur := time.Since(start)

	exitCode := 0
	timedOut := false

	if timeout > 0 && errors.Is(runCtx.Err(), context.DeadlineExceeded) && parentCtx.Err() == nil {
		timedOut = true
		exitCode = 124
	} else if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
			if exitCode <= 0 {
				exitCode = cli.ExitError
			}
		} else {
			exitCode = cli.ExitError
			if stderrBuf.Len() == 0 {
				stderrBuf.WriteString(err.Error())
				stderrBuf.WriteByte('\n')
			}
		}
	}

	return WatchRunRecord{
		Run:        runNum,
		StartedAt:  start.Format("15:04:05"),
		DurationMs: dur.Milliseconds(),
		ExitCode:   exitCode,
		TimedOut:   timedOut,
		Stdout:     stdoutBuf.String(),
		Stderr:     stderrBuf.String(),
	}
}

func writeWatchHeader(errW io.Writer, opts *cli.GlobalOptions, rec WatchRunRecord) {
	statusPart := fmt.Sprintf("exit %d", rec.ExitCode)
	if rec.TimedOut {
		statusPart = fmt.Sprintf("timeout | exit %d", rec.ExitCode)
	}
	header := fmt.Sprintf("[run #%d | %s | %dms | %s]", rec.Run, rec.StartedAt, rec.DurationMs, statusPart)
	if opts != nil {
		if rec.ExitCode == 0 {
			header = opts.Style(errW, "32", header)
		} else {
			header = opts.Style(errW, "31", header)
		}
	}
	_, _ = fmt.Fprintln(errW, header)
}
