package sysops

import (
	"context"
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/bailicode/saber/internal/cli"
)

// ProcessInfo describes a single OS process entry.
type ProcessInfo struct {
	PID         int     `json:"pid"`
	PPID        int     `json:"ppid"`
	Name        string  `json:"name"`
	MemoryBytes uint64  `json:"memory_bytes"`
	MemoryHuman string  `json:"memory_human"`
	CPUPercent  float64 `json:"cpu_percent"`
	State       string  `json:"state,omitempty"`
	Command     string  `json:"command"`
}

// KilledProcess records a terminated process entry.
type KilledProcess struct {
	PID    int    `json:"pid"`
	Name   string `json:"name"`
	Method string `json:"method"`
	Force  bool   `json:"force"`
}

type psListFunc func(ctx context.Context) ([]ProcessInfo, error)
type psKillFunc func(ctx context.Context, pid int, force bool) (string, error)

type psDeps struct {
	listProcs psListFunc
	killProc  psKillFunc
	selfPID   func() int
}

func defaultPsDeps() psDeps {
	return psDeps{
		listProcs: listProcessesOS,
		killProc:  killProcessOS,
		selfPID:   os.Getpid,
	}
}

// NewPsCmd constructs the `saber ps` command and its `kill` subcommand.
func NewPsCmd(opts *cli.GlobalOptions) *cobra.Command {
	return newPsCmdWithDeps(opts, defaultPsDeps())
}

func newPsCmdWithDeps(opts *cli.GlobalOptions, deps psDeps) *cobra.Command {
	var (
		useRegex bool
		sortBy   string
		limit    int
	)

	cmd := &cobra.Command{
		Use:   "ps [pattern]",
		Short: "Search processes, rank CPU/memory usage, and safely terminate targets",
		Long:  "List and filter running OS processes ranked by memory, CPU, PID, or name. Use 'saber ps kill' to terminate safely.",
		Example: strings.Join([]string{
			"  saber ps",
			"  saber ps node --sort mem -n 10",
			"  saber ps \"python|go\" --regex --sort cpu",
			"  saber ps kill 1234",
			"  saber ps kill node --all -y",
		}, "\n"),
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if limit < 0 {
				return cli.NewExitErrorf(cli.ExitUsage, "--limit must be >= 0, got %d", limit)
			}
			sortMode := strings.ToLower(strings.TrimSpace(sortBy))
			switch sortMode {
			case "mem", "cpu", "pid", "name":
			default:
				return cli.NewExitErrorf(cli.ExitUsage, "invalid --sort %q: must be one of mem, cpu, pid, name", sortBy)
			}

			var pattern string
			if len(args) > 0 {
				pattern = args[0]
			}
			var matcher func(ProcessInfo) bool
			if pattern != "" {
				if useRegex {
					re, err := regexp.Compile(pattern)
					if err != nil {
						return cli.NewExitErrorf(cli.ExitUsage, "invalid --regex %q: %v", pattern, err)
					}
					matcher = func(p ProcessInfo) bool {
						return re.MatchString(p.Name) || re.MatchString(p.Command)
					}
				} else {
					needle := strings.ToLower(pattern)
					matcher = func(p ProcessInfo) bool {
						return strings.Contains(strings.ToLower(p.Name), needle) ||
							strings.Contains(strings.ToLower(p.Command), needle)
					}
				}
			}

			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}

			procs, err := deps.listProcs(ctx)
			if err != nil {
				return err
			}

			filtered := make([]ProcessInfo, 0, len(procs))
			for _, p := range procs {
				p.Name = sanitizeSingleLine(p.Name)
				p.Command = sanitizeSingleLine(nonEmpty(p.Command, p.Name))
				p.MemoryHuman = cli.FormatBytes(p.MemoryBytes)
				p.CPUPercent = round1(p.CPUPercent)
				if p.State == "" {
					p.State = "running"
				}
				if matcher != nil && !matcher(p) {
					continue
				}
				filtered = append(filtered, p)
			}

			sortProcesses(filtered, sortMode)
			if limit > 0 && len(filtered) > limit {
				filtered = filtered[:limit]
			}

			out := cmd.OutOrStdout()
			if opts != nil && opts.JSON {
				return cli.WriteJSON(out, filtered)
			}
			return renderProcessTable(out, filtered)
		},
	}

	cmd.Flags().BoolVar(&useRegex, "regex", false, "Treat search pattern as a regular expression")
	cmd.Flags().StringVar(&sortBy, "sort", "mem", "Sort field: mem, cpu, pid, or name")
	cmd.Flags().IntVarP(&limit, "limit", "n", 25, "Maximum number of processes to display (0 for all)")

	cmd.AddCommand(newPsKillCmd(opts, deps))
	return cmd
}

func newPsKillCmd(opts *cli.GlobalOptions, deps psDeps) *cobra.Command {
	var (
		killAll  bool
		forceYes bool
		force    bool
	)

	cmd := &cobra.Command{
		Use:   "kill <pid-or-name>",
		Short: "Safely terminate a process by exact PID or process name",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			target := strings.TrimSpace(args[0])
			if target == "" {
				return cli.NewExitErrorf(cli.ExitUsage, "target PID or process name cannot be empty")
			}

			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}
			selfPID := deps.selfPID()

			// Numeric target -> exact PID match.
			if pid, err := strconv.Atoi(target); err == nil {
				if pid <= 4 {
					return cli.NewExitErrorf(cli.ExitConflict, "refusing to terminate protected system PID %d", pid)
				}
				if pid == selfPID {
					return cli.NewExitErrorf(cli.ExitConflict, "refusing to terminate current saber process (PID %d)", pid)
				}

				procs, listErr := deps.listProcs(ctx)
				if listErr != nil {
					return listErr
				}
				var matched *ProcessInfo
				for i := range procs {
					if procs[i].PID == pid {
						p := procs[i]
						matched = &p
						break
					}
				}
				if matched == nil {
					return cli.NewExitErrorf(cli.ExitError, "process with PID %d not found", pid)
				}
				return confirmAndKill(cmd, opts, deps, []ProcessInfo{*matched}, forceYes, force)
			}

			// String target -> match by process name.
			procs, err := deps.listProcs(ctx)
			if err != nil {
				return err
			}

			var rawMatches []ProcessInfo
			for _, p := range procs {
				if matchProcessName(p.Name, target) {
					p.MemoryHuman = cli.FormatBytes(p.MemoryBytes)
					p.Command = sanitizeSingleLine(nonEmpty(p.Command, p.Name))
					rawMatches = append(rawMatches, p)
				}
			}
			if len(rawMatches) == 0 {
				return cli.NewExitErrorf(cli.ExitError, "no running process found with name %q", target)
			}

			var matches []ProcessInfo
			sawSelf := false
			for _, p := range rawMatches {
				if p.PID <= 4 {
					return cli.NewExitErrorf(cli.ExitConflict, "refusing to terminate protected system process %s (PID %d)", p.Name, p.PID)
				}
				if p.PID == selfPID {
					sawSelf = true
					continue
				}
				matches = append(matches, p)
			}
			if len(matches) == 0 && sawSelf {
				return cli.NewExitErrorf(cli.ExitConflict, "refusing to terminate current saber process (PID %d)", selfPID)
			}

			sortProcesses(matches, "pid")

			if len(matches) > 1 && !killAll {
				errW := cmd.ErrOrStderr()
				_, _ = fmt.Fprintf(errW, "Multiple processes match %q:\n", target)
				_ = renderProcessTable(errW, matches)
				var pids []string
				for _, m := range matches {
					pids = append(pids, strconv.Itoa(m.PID))
				}
				return cli.NewExitErrorf(cli.ExitConflict,
					"matched %d processes for %q (PIDs: %s); pass --all to terminate all or specify an exact PID",
					len(matches), target, strings.Join(pids, ", "))
			}

			return confirmAndKill(cmd, opts, deps, matches, forceYes, force)
		},
	}

	cmd.Flags().BoolVar(&killAll, "all", false, "Allow terminating all processes matching the given name")
	cmd.Flags().BoolVarP(&forceYes, "yes", "y", false, "Skip interactive confirmation prompt")
	cmd.Flags().BoolVarP(&force, "force", "f", false, "Force immediate termination (SIGKILL / TerminateProcess)")
	return cmd
}

func confirmAndKill(
	cmd *cobra.Command,
	opts *cli.GlobalOptions,
	deps psDeps,
	targets []ProcessInfo,
	forceYes bool,
	force bool,
) error {
	modeLabel := ""
	if force {
		modeLabel = " forcefully"
	}
	var prompt string
	if len(targets) == 1 {
		t := targets[0]
		prompt = fmt.Sprintf("Terminate%s process PID %d (%s)?", modeLabel, t.PID, nonEmpty(t.Name, "unknown"))
	} else {
		prompt = fmt.Sprintf("Terminate%s %d processes (%s)?", modeLabel, len(targets), nonEmpty(targets[0].Name, "matched"))
	}

	ok, err := cli.Confirm(cmd.InOrStdin(), cmd.ErrOrStderr(), prompt, forceYes)
	if err != nil {
		return err
	}
	if !ok {
		return cli.NewExitErrorf(cli.ExitCanceled, "operation canceled by user")
	}

	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}

	killed := make([]KilledProcess, 0, len(targets))
	var killErrs []string
	for _, t := range targets {
		method, kErr := deps.killProc(ctx, t.PID, force)
		if kErr != nil {
			killErrs = append(killErrs, fmt.Sprintf("PID %d (%s): %v", t.PID, t.Name, kErr))
			continue
		}
		killed = append(killed, KilledProcess{
			PID:    t.PID,
			Name:   t.Name,
			Method: method,
			Force:  force,
		})
	}

	if len(killErrs) > 0 {
		return cli.NewExitErrorf(cli.ExitError, "failed to terminate process(es): %s", strings.Join(killErrs, "; "))
	}

	out := cmd.OutOrStdout()
	if opts != nil && opts.JSON {
		payload := struct {
			Killed []KilledProcess `json:"killed"`
			Count  int             `json:"count"`
		}{
			Killed: killed,
			Count:  len(killed),
		}
		return cli.WriteJSON(out, payload)
	}

	tbl := cli.NewTable("PID", "NAME", "METHOD", "STATUS")
	for _, k := range killed {
		status := "TERMINATED"
		if opts != nil {
			status = opts.Style(out, "32", status)
		}
		tbl.AddRow(strconv.Itoa(k.PID), nonEmpty(k.Name, "-"), k.Method, status)
	}
	return tbl.Render(out)
}

func matchProcessName(procName, target string) bool {
	p := strings.TrimSpace(procName)
	t := strings.TrimSpace(target)
	if p == "" || t == "" {
		return false
	}
	if strings.EqualFold(p, t) {
		return true
	}
	pBase := strings.TrimSuffix(strings.ToLower(p), ".exe")
	tBase := strings.TrimSuffix(strings.ToLower(t), ".exe")
	return pBase != "" && pBase == tBase
}

func sortProcesses(procs []ProcessInfo, sortMode string) {
	sort.Slice(procs, func(i, j int) bool {
		a, b := procs[i], procs[j]
		switch sortMode {
		case "cpu":
			if a.CPUPercent != b.CPUPercent {
				return a.CPUPercent > b.CPUPercent
			}
			if a.MemoryBytes != b.MemoryBytes {
				return a.MemoryBytes > b.MemoryBytes
			}
			return a.PID < b.PID
		case "pid":
			return a.PID < b.PID
		case "name":
			la, lb := strings.ToLower(a.Name), strings.ToLower(b.Name)
			if la != lb {
				return la < lb
			}
			return a.PID < b.PID
		default: // "mem"
			if a.MemoryBytes != b.MemoryBytes {
				return a.MemoryBytes > b.MemoryBytes
			}
			if a.CPUPercent != b.CPUPercent {
				return a.CPUPercent > b.CPUPercent
			}
			return a.PID < b.PID
		}
	})
}

func renderProcessTable(out io.Writer, procs []ProcessInfo) error {
	tbl := cli.NewTable("PID", "PPID", "NAME", "MEM", "CPU%", "STATE", "COMMAND")
	for _, p := range procs {
		tbl.AddRow(
			strconv.Itoa(p.PID),
			strconv.Itoa(p.PPID),
			nonEmpty(p.Name, "-"),
			nonEmpty(p.MemoryHuman, cli.FormatBytes(p.MemoryBytes)),
			fmt.Sprintf("%.1f%%", p.CPUPercent),
			nonEmpty(p.State, "running"),
			nonEmpty(p.Command, p.Name),
		)
	}
	return tbl.Render(out)
}

func sanitizeSingleLine(s string) string {
	if s == "" {
		return ""
	}
	var sb strings.Builder
	sb.Grow(len(s))
	lastSpace := false
	for _, r := range s {
		if r == '\r' || r == '\n' || r == '\t' {
			if !lastSpace {
				sb.WriteByte(' ')
				lastSpace = true
			}
			continue
		}
		lastSpace = r == ' '
		sb.WriteRune(r)
	}
	return strings.TrimSpace(sb.String())
}
