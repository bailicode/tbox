package sysops

import (
	"context"
	"fmt"
	"io"
	"math"
	"strings"

	"github.com/spf13/cobra"

	"github.com/bailicode/saber/internal/cli"
)

// LoadAvg holds 1-, 5-, and 15-minute Unix system load averages.
type LoadAvg struct {
	Load1  float64 `json:"load1"`
	Load5  float64 `json:"load5"`
	Load15 float64 `json:"load15"`
}

// MemStats holds physical RAM metrics.
type MemStats struct {
	TotalBytes     uint64  `json:"total_bytes"`
	UsedBytes      uint64  `json:"used_bytes"`
	AvailableBytes uint64  `json:"available_bytes"`
	TotalHuman     string  `json:"total_human"`
	UsedHuman      string  `json:"used_human"`
	AvailableHuman string  `json:"available_human"`
	UsedPercent    float64 `json:"used_percent"`
}

// SwapStats holds swap / pagefile metrics.
type SwapStats struct {
	TotalBytes  uint64  `json:"total_bytes"`
	UsedBytes   uint64  `json:"used_bytes"`
	FreeBytes   uint64  `json:"free_bytes"`
	TotalHuman  string  `json:"total_human"`
	UsedHuman   string  `json:"used_human"`
	FreeHuman   string  `json:"free_human"`
	UsedPercent float64 `json:"used_percent"`
}

// DiskStats holds usage metrics for a mounted filesystem or drive.
type DiskStats struct {
	Mount       string  `json:"mount"`
	Filesystem  string  `json:"filesystem"`
	TotalBytes  uint64  `json:"total_bytes"`
	UsedBytes   uint64  `json:"used_bytes"`
	FreeBytes   uint64  `json:"free_bytes"`
	TotalHuman  string  `json:"total_human"`
	UsedHuman   string  `json:"used_human"`
	FreeHuman   string  `json:"free_human"`
	UsedPercent float64 `json:"used_percent"`
	Warning     bool    `json:"warning"`
}

// HostSnapshot represents a cross-platform host health snapshot.
type HostSnapshot struct {
	Hostname        string      `json:"hostname"`
	OS              string      `json:"os"`
	Arch            string      `json:"arch"`
	OSVersion       string      `json:"os_version"`
	CPUModel        string      `json:"cpu_model"`
	LogicalCores    int         `json:"logical_cores"`
	UptimeSeconds   uint64      `json:"uptime_seconds"`
	UptimeHuman     string      `json:"uptime_human"`
	CPUUsagePercent float64     `json:"cpu_usage_percent"`
	LoadAvg         *LoadAvg    `json:"load_avg,omitempty"`
	Memory          MemStats    `json:"memory"`
	Swap            SwapStats   `json:"swap"`
	DiskWarnPercent float64     `json:"disk_warn_percent"`
	Disks           []DiskStats `json:"disks"`
}

// NewSysCmd constructs the `saber sys` command.
func NewSysCmd(opts *cli.GlobalOptions) *cobra.Command {
	var diskWarn float64

	cmd := &cobra.Command{
		Use:   "sys",
		Short: "Display cross-platform host health snapshot",
		Long:  "Collect a pure-Go snapshot of host identity, OS/kernel version, CPU usage, uptime, memory, swap, and disk partitions.",
		Example: strings.Join([]string{
			"  saber sys",
			"  saber sys --disk-warn 80",
			"  saber sys --json",
		}, "\n"),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if math.IsNaN(diskWarn) || math.IsInf(diskWarn, 0) || diskWarn < 0 || diskWarn > 100 {
				return cli.NewExitErrorf(cli.ExitUsage, "--disk-warn must be between 0 and 100, got %v", diskWarn)
			}

			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}

			snap, err := collectHostSnapshot(ctx, diskWarn, opts, cmd.ErrOrStderr())
			if err != nil {
				return err
			}
			finalizeHostSnapshot(&snap, diskWarn)

			out := cmd.OutOrStdout()
			if opts != nil && opts.JSON {
				return cli.WriteJSON(out, snap)
			}
			return renderHostSnapshot(out, opts, snap)
		},
	}

	cmd.Flags().Float64Var(&diskWarn, "disk-warn", 85, "Disk usage percentage threshold for warning markers (0-100)")
	return cmd
}

func finalizeHostSnapshot(snap *HostSnapshot, diskWarn float64) {
	snap.DiskWarnPercent = round1(diskWarn)
	snap.UptimeHuman = formatUptime(snap.UptimeSeconds)
	snap.CPUUsagePercent = clampPercent(snap.CPUUsagePercent)

	snap.Memory.TotalHuman = cli.FormatBytes(snap.Memory.TotalBytes)
	snap.Memory.UsedHuman = cli.FormatBytes(snap.Memory.UsedBytes)
	snap.Memory.AvailableHuman = cli.FormatBytes(snap.Memory.AvailableBytes)
	if snap.Memory.TotalBytes > 0 {
		snap.Memory.UsedPercent = clampPercent(float64(snap.Memory.UsedBytes) * 100 / float64(snap.Memory.TotalBytes))
	}

	snap.Swap.TotalHuman = cli.FormatBytes(snap.Swap.TotalBytes)
	snap.Swap.UsedHuman = cli.FormatBytes(snap.Swap.UsedBytes)
	snap.Swap.FreeHuman = cli.FormatBytes(snap.Swap.FreeBytes)
	if snap.Swap.TotalBytes > 0 {
		snap.Swap.UsedPercent = clampPercent(float64(snap.Swap.UsedBytes) * 100 / float64(snap.Swap.TotalBytes))
	}

	if snap.Disks == nil {
		snap.Disks = []DiskStats{}
	}
	for i := range snap.Disks {
		d := &snap.Disks[i]
		d.TotalHuman = cli.FormatBytes(d.TotalBytes)
		d.UsedHuman = cli.FormatBytes(d.UsedBytes)
		d.FreeHuman = cli.FormatBytes(d.FreeBytes)
		if d.TotalBytes > 0 {
			d.UsedPercent = clampPercent(float64(d.UsedBytes) * 100 / float64(d.TotalBytes))
		}
		d.Warning = d.UsedPercent >= diskWarn
	}
}

func renderHostSnapshot(out io.Writer, opts *cli.GlobalOptions, snap HostSnapshot) error {
	info := cli.NewTable()
	info.AddRow("Hostname", nonEmpty(snap.Hostname, "unknown"))
	info.AddRow("OS / Arch", fmt.Sprintf("%s/%s", snap.OS, snap.Arch))
	info.AddRow("Version", nonEmpty(snap.OSVersion, "unknown"))
	cpuDesc := nonEmpty(snap.CPUModel, "unknown")
	info.AddRow("CPU", fmt.Sprintf("%s (%d logical cores)", cpuDesc, snap.LogicalCores))
	info.AddRow("Uptime", snap.UptimeHuman)
	info.AddRow("CPU Usage", fmt.Sprintf("%.1f%%", snap.CPUUsagePercent))
	if snap.LoadAvg != nil {
		info.AddRow("Load Avg", fmt.Sprintf("%.2f, %.2f, %.2f", snap.LoadAvg.Load1, snap.LoadAvg.Load5, snap.LoadAvg.Load15))
	}
	info.AddRow("Memory", fmt.Sprintf("%s / %s (%.1f%%)", snap.Memory.UsedHuman, snap.Memory.TotalHuman, snap.Memory.UsedPercent))
	if snap.Swap.TotalBytes > 0 {
		info.AddRow("Swap", fmt.Sprintf("%s / %s (%.1f%%)", snap.Swap.UsedHuman, snap.Swap.TotalHuman, snap.Swap.UsedPercent))
	}
	if err := info.Render(out); err != nil {
		return err
	}

	if len(snap.Disks) == 0 {
		return nil
	}
	if _, err := io.WriteString(out, "\n"); err != nil {
		return err
	}

	dt := cli.NewTable("MOUNT", "FS", "USED", "TOTAL", "USE%", "STATUS")
	for _, d := range snap.Disks {
		pct := fmt.Sprintf("%.1f%%", d.UsedPercent)
		status := "OK"
		if d.Warning {
			status = "WARN"
			if opts != nil {
				pct = opts.Style(out, "33", pct)
				status = opts.Style(out, "1;33", status)
			}
		} else if opts != nil {
			status = opts.Style(out, "32", status)
		}
		dt.AddRow(d.Mount, nonEmpty(d.Filesystem, "-"), d.UsedHuman, d.TotalHuman, pct, status)
	}
	return dt.Render(out)
}

func formatUptime(sec uint64) string {
	days := sec / 86400
	rem := sec % 86400
	hours := rem / 3600
	rem %= 3600
	mins := rem / 60
	secs := rem % 60

	var parts []string
	if days > 0 {
		parts = append(parts, fmt.Sprintf("%dd", days))
	}
	if hours > 0 || days > 0 {
		parts = append(parts, fmt.Sprintf("%dh", hours))
	}
	if mins > 0 || hours > 0 || days > 0 {
		parts = append(parts, fmt.Sprintf("%dm", mins))
	}
	parts = append(parts, fmt.Sprintf("%ds", secs))
	return strings.Join(parts, " ")
}

func clampPercent(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return round1(v)
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}

func nonEmpty(s, fallback string) string {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return fallback
	}
	return trimmed
}
