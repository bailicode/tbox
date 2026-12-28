package netops

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/bailicode/saber/internal/cli"
	"github.com/spf13/cobra"
)

// PortEntry represents an active or listening TCP/UDP socket and its owning process.
type PortEntry struct {
	Proto      string `json:"proto"`
	LocalAddr  string `json:"local_addr"`
	Port       uint16 `json:"port"`
	RemoteAddr string `json:"remote_addr,omitempty"`
	State      string `json:"state"`
	PID        int    `json:"pid"`
	Process    string `json:"process"`
}

// KillTarget represents a unique process owning one or more target ports.
type KillTarget struct {
	PID     int      `json:"pid"`
	Process string   `json:"process"`
	Ports   []uint16 `json:"ports"`
}

// KillResult summarizes a completed port termination action.
type KillResult struct {
	PID     int      `json:"pid"`
	Process string   `json:"process"`
	Ports   []uint16 `json:"ports"`
	Forced  bool     `json:"forced"`
	Killed  bool     `json:"killed"`
}

// NewPortCmd constructs the `saber port` command and its `kill` subcommand.
func NewPortCmd(opts *cli.GlobalOptions) *cobra.Command {
	var (
		tcpFlag    bool
		udpFlag    bool
		allFlag    bool
		filterFlag string
		checkFlag  bool
	)

	cmd := &cobra.Command{
		Use:   "port [port[,port...]]",
		Short: "Inspect listening ports and safely terminate owning processes",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var targetPorts []uint16
			if len(args) == 1 {
				var err error
				targetPorts, err = parsePortSpec(args[0])
				if err != nil {
					return err
				}
			} else if checkFlag {
				return cli.NewExitErrorf(cli.ExitUsage, "--check requires a port argument")
			}

			entries, err := collectSockets(opts, cmd.ErrOrStderr())
			if err != nil {
				return cli.NewExitErrorf(cli.ExitError, "failed to inspect sockets: %v", err)
			}

			filtered := filterPortEntries(entries, portFilterOptions{
				TCPOnly:    tcpFlag && !udpFlag,
				UDPOnly:    udpFlag && !tcpFlag,
				IncludeAll: allFlag,
				Substring:  filterFlag,
				Ports:      targetPorts,
			})

			missing := findMissingPorts(targetPorts, filtered)

			out := cmd.OutOrStdout()
			if opts.JSON {
				if filtered == nil {
					filtered = []PortEntry{}
				}
				if err := cli.WriteJSON(out, filtered); err != nil {
					return err
				}
			} else if !opts.Quiet {
				if len(filtered) > 0 {
					tbl := cli.NewTable("PROTO", "LOCAL_ADDR", "PORT", "STATE", "PID", "PROCESS")
					for _, e := range filtered {
						pidStr := "-"
						if e.PID > 0 {
							pidStr = strconv.Itoa(e.PID)
						}
						proc := e.Process
						if proc == "" {
							proc = "-"
						}
						tbl.AddRow(
							e.Proto,
							e.LocalAddr,
							strconv.Itoa(int(e.Port)),
							e.State,
							pidStr,
							proc,
						)
					}
					if err := tbl.Render(out); err != nil {
						return err
					}
				} else if !checkFlag {
					if len(targetPorts) > 0 {
						_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "No matching sockets on port %s\n", formatPortList(targetPorts))
					} else {
						_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "No matching sockets found")
					}
				}
			}

			if checkFlag && len(missing) > 0 {
				return cli.NewExitErrorf(cli.ExitError, "port %s is not in use", formatPortList(missing))
			}
			return nil
		},
	}

	f := cmd.Flags()
	f.BoolVar(&tcpFlag, "tcp", false, "Show TCP sockets only")
	f.BoolVar(&udpFlag, "udp", false, "Show UDP sockets only")
	f.BoolVarP(&allFlag, "all", "a", false, "Include established and non-listening sockets")
	f.StringVar(&filterFlag, "filter", "", "Case-insensitive substring filter")
	f.BoolVar(&checkFlag, "check", false, "Exit with code 1 if specified port is not in use")

	cmd.AddCommand(newPortKillCmd(opts))
	return cmd
}

func newPortKillCmd(opts *cli.GlobalOptions) *cobra.Command {
	var (
		yesFlag   bool
		forceFlag bool
		tcpFlag   bool
		udpFlag   bool
		allFlag   bool
	)

	killCmd := &cobra.Command{
		Use:   "kill <port[,port...]>",
		Short: "Terminate processes owning the specified port(s)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			targetPorts, err := parsePortSpec(args[0])
			if err != nil {
				return err
			}

			entries, err := collectSockets(opts, cmd.ErrOrStderr())
			if err != nil {
				return cli.NewExitErrorf(cli.ExitError, "failed to inspect sockets: %v", err)
			}

			matched := filterPortEntries(entries, portFilterOptions{
				TCPOnly:    tcpFlag && !udpFlag,
				UDPOnly:    udpFlag && !tcpFlag,
				IncludeAll: allFlag,
				Ports:      targetPorts,
			})
			if allFlag {
				// Ignore kernel-owned TIME_WAIT sockets (PID 0) when live processes are also present or residual.
				pruned := make([]PortEntry, 0, len(matched))
				for _, e := range matched {
					if e.PID == 0 && (e.State == "TIME_WAIT" || e.State == "FIN_WAIT1" || e.State == "FIN_WAIT2" || e.State == "CLOSING") {
						continue
					}
					pruned = append(pruned, e)
				}
				matched = pruned
			}

			if len(matched) == 0 {
				return cli.NewExitErrorf(cli.ExitError, "no process listening on port %s", formatPortList(targetPorts))
			}

			targets, err := validateKillTargets(matched, os.Getpid())
			if err != nil {
				return err
			}

			prompt := buildKillPrompt(targets, forceFlag)
			confirmed, err := cli.Confirm(cmd.InOrStdin(), cmd.ErrOrStderr(), prompt, yesFlag)
			if err != nil {
				return err
			}
			if !confirmed {
				return cli.NewExitErrorf(cli.ExitCanceled, "operation canceled")
			}

			results := make([]KillResult, 0, len(targets))
			var killErrs []string
			for _, target := range targets {
				tErr := terminatePID(target.PID, forceFlag)
				res := KillResult{
					PID:     target.PID,
					Process: target.Process,
					Ports:   target.Ports,
					Forced:  forceFlag,
					Killed:  tErr == nil,
				}
				results = append(results, res)
				if tErr != nil {
					killErrs = append(killErrs, fmt.Sprintf("PID %d (%s): %v", target.PID, target.Process, tErr))
				}
			}

			out := cmd.OutOrStdout()
			if opts.JSON {
				if err := cli.WriteJSON(out, results); err != nil {
					return err
				}
			} else if !opts.Quiet {
				tbl := cli.NewTable("PID", "PROCESS", "PORTS", "STATUS")
				for _, r := range results {
					status := "terminated"
					if r.Forced {
						status = "killed (force)"
					}
					if !r.Killed {
						status = "failed"
					}
					proc := r.Process
					if proc == "" {
						proc = "-"
					}
					tbl.AddRow(
						strconv.Itoa(r.PID),
						proc,
						formatPortList(r.Ports),
						status,
					)
				}
				if err := tbl.Render(out); err != nil {
					return err
				}
			}

			if len(killErrs) > 0 {
				return cli.NewExitErrorf(cli.ExitError, "failed to terminate: %s", strings.Join(killErrs, "; "))
			}
			return nil
		},
	}

	f := killCmd.Flags()
	f.BoolVarP(&yesFlag, "yes", "y", false, "Skip interactive confirmation")
	f.BoolVarP(&forceFlag, "force", "f", false, "Force immediate process termination")
	f.BoolVar(&tcpFlag, "tcp", false, "Match TCP sockets only")
	f.BoolVar(&udpFlag, "udp", false, "Match UDP sockets only")
	f.BoolVarP(&allFlag, "all", "a", false, "Include established sockets when resolving owning PIDs")

	return killCmd
}

type portFilterOptions struct {
	TCPOnly    bool
	UDPOnly    bool
	IncludeAll bool
	Substring  string
	Ports      []uint16
}

func filterPortEntries(entries []PortEntry, f portFilterOptions) []PortEntry {
	var portSet map[uint16]struct{}
	if len(f.Ports) > 0 {
		portSet = make(map[uint16]struct{}, len(f.Ports))
		for _, p := range f.Ports {
			portSet[p] = struct{}{}
		}
	}
	needle := strings.ToLower(strings.TrimSpace(f.Substring))

	type dedupKey struct {
		proto  string
		local  string
		port   uint16
		remote string
		state  string
		pid    int
	}
	seen := make(map[dedupKey]struct{}, len(entries))
	out := make([]PortEntry, 0, len(entries))

	for _, e := range entries {
		if e.Port == 0 {
			continue
		}
		if f.TCPOnly && e.Proto != "TCP" {
			continue
		}
		if f.UDPOnly && e.Proto != "UDP" {
			continue
		}
		if !f.IncludeAll && !isListeningEntry(e) {
			continue
		}
		if portSet != nil {
			if _, ok := portSet[e.Port]; !ok {
				continue
			}
		}
		if needle != "" && !matchesPortQuery(e, needle) {
			continue
		}

		k := dedupKey{
			proto:  e.Proto,
			local:  e.LocalAddr,
			port:   e.Port,
			remote: e.RemoteAddr,
			state:  e.State,
			pid:    e.PID,
		}
		if _, dup := seen[k]; dup {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, e)
	}

	sortPortEntries(out)
	return out
}

func isListeningEntry(e PortEntry) bool {
	if e.Proto == "TCP" {
		return e.State == "LISTEN"
	}
	if e.Proto == "UDP" {
		return e.State == "UNCONN" || e.State == "LISTEN" || e.State == ""
	}
	return false
}

func matchesPortQuery(e PortEntry, needle string) bool {
	if strings.Contains(strings.ToLower(e.Process), needle) ||
		strings.Contains(strings.ToLower(e.LocalAddr), needle) ||
		strings.Contains(strings.ToLower(e.RemoteAddr), needle) ||
		strings.Contains(strings.ToLower(e.Proto), needle) ||
		strings.Contains(strings.ToLower(e.State), needle) ||
		strings.Contains(strconv.Itoa(int(e.Port)), needle) ||
		strings.Contains(strconv.Itoa(e.PID), needle) {
		return true
	}
	return false
}

func sortPortEntries(entries []PortEntry) {
	sort.Slice(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		if a.Port != b.Port {
			return a.Port < b.Port
		}
		if a.Proto != b.Proto {
			return a.Proto < b.Proto
		}
		if a.LocalAddr != b.LocalAddr {
			return a.LocalAddr < b.LocalAddr
		}
		if a.PID != b.PID {
			return a.PID < b.PID
		}
		return a.State < b.State
	})
}

func parsePortSpec(raw string) ([]uint16, error) {
	trimmed := strings.TrimSpace(raw)
	trimmed = strings.TrimPrefix(trimmed, ":")
	if trimmed == "" {
		return nil, cli.NewExitErrorf(cli.ExitUsage, "invalid port specification %q", raw)
	}

	parts := strings.Split(trimmed, ",")
	seen := make(map[uint16]struct{}, len(parts))
	ports := make([]uint16, 0, len(parts))

	for _, part := range parts {
		s := strings.TrimSpace(part)
		s = strings.TrimPrefix(s, ":")
		if s == "" {
			return nil, cli.NewExitErrorf(cli.ExitUsage, "invalid port specification %q", raw)
		}
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > 65535 {
			return nil, cli.NewExitErrorf(cli.ExitUsage, "invalid port %q (must be 1..65535)", part)
		}
		p := uint16(n)
		if _, exists := seen[p]; !exists {
			seen[p] = struct{}{}
			ports = append(ports, p)
		}
	}
	return ports, nil
}

func findMissingPorts(requested []uint16, matched []PortEntry) []uint16 {
	if len(requested) == 0 {
		return nil
	}
	present := make(map[uint16]struct{}, len(matched))
	for _, e := range matched {
		present[e.Port] = struct{}{}
	}
	var missing []uint16
	for _, p := range requested {
		if _, ok := present[p]; !ok {
			missing = append(missing, p)
		}
	}
	return missing
}

func validateKillTargets(entries []PortEntry, selfPID int) ([]KillTarget, error) {
	byPID := make(map[int]*KillTarget)
	var pids []int

	for _, e := range entries {
		procName := e.Process
		if procName == "" {
			procName = "unknown"
		}
		if e.PID <= 4 {
			return nil, cli.NewExitErrorf(
				cli.ExitConflict,
				"refusing to terminate protected or system PID %d (%s) on port %d",
				e.PID, procName, e.Port,
			)
		}
		if e.PID == selfPID {
			return nil, cli.NewExitErrorf(
				cli.ExitConflict,
				"refusing to terminate current saber process PID %d on port %d",
				e.PID, e.Port,
			)
		}

		target, exists := byPID[e.PID]
		if !exists {
			target = &KillTarget{
				PID:     e.PID,
				Process: e.Process,
			}
			byPID[e.PID] = target
			pids = append(pids, e.PID)
		} else if target.Process == "" && e.Process != "" {
			target.Process = e.Process
		}

		hasPort := false
		for _, p := range target.Ports {
			if p == e.Port {
				hasPort = true
				break
			}
		}
		if !hasPort {
			target.Ports = append(target.Ports, e.Port)
		}
	}

	sort.Ints(pids)
	out := make([]KillTarget, 0, len(pids))
	for _, pid := range pids {
		t := byPID[pid]
		sort.Slice(t.Ports, func(i, j int) bool { return t.Ports[i] < t.Ports[j] })
		out = append(out, *t)
	}
	return out, nil
}

func buildKillPrompt(targets []KillTarget, force bool) string {
	parts := make([]string, 0, len(targets))
	for _, t := range targets {
		name := t.Process
		if name == "" {
			name = "unknown"
		}
		parts = append(parts, fmt.Sprintf("PID %d (%s on port %s)", t.PID, name, formatPortList(t.Ports)))
	}
	action := "Terminate"
	if force {
		action = "Force kill"
	}
	return fmt.Sprintf("%s %s?", action, strings.Join(parts, ", "))
}

func formatPortList(ports []uint16) string {
	strs := make([]string, len(ports))
	for i, p := range ports {
		strs[i] = strconv.Itoa(int(p))
	}
	return strings.Join(strs, ",")
}
