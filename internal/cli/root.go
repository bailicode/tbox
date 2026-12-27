package cli

import (
	"fmt"
	"os"
	"runtime"
	"strings"

	"github.com/spf13/cobra"
)

var (
	Version   = "2.0.0"
	Commit    = "dev"
	BuildDate = "unknown"
)

// NewRootCmd creates a fresh Saber root command with all registered subcommands attached.
func NewRootCmd() *cobra.Command {
	opts := &GlobalOptions{
		Version: Version,
	}

	root := &cobra.Command{
		Use:           "saber",
		Short:         "Saber — Cross-platform daily & ops CLI toolkit",
		SilenceUsage:  true,
		SilenceErrors: true,
	}

	root.AddGroup(
		&cobra.Group{ID: GroupNet, Title: "Network & Service Commands:"},
		&cobra.Group{ID: GroupSys, Title: "System & Process Commands:"},
		&cobra.Group{ID: GroupFile, Title: "File & Security Commands:"},
		&cobra.Group{ID: GroupDev, Title: "Developer Encoding & Data Commands:"},
	)

	pf := root.PersistentFlags()
	pf.BoolVar(&opts.JSON, "json", false, "Output structured JSON")
	pf.BoolVar(&opts.NoColor, "no-color", false, "Disable ANSI color output")
	pf.BoolVarP(&opts.Quiet, "quiet", "q", false, "Suppress non-essential output")
	pf.BoolVarP(&opts.Debug, "debug", "d", false, "Enable verbose debug output to stderr")

	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return WithExitCode(ExitUsage, err)
	})

	for _, entry := range snapshotRegistry() {
		cmd := entry.builder(opts)
		if cmd == nil {
			continue
		}
		cmd.GroupID = entry.groupID
		root.AddCommand(cmd)
	}

	root.AddCommand(newVersionCmd(opts))
	return root
}

func newVersionCmd(opts *GlobalOptions) *cobra.Command {
	return &cobra.Command{
		Use:     "version",
		Aliases: []string{"v"},
		Short:   "Print Saber version and build metadata",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			out := cmd.OutOrStdout()
			if opts.JSON {
				payload := struct {
					Version   string `json:"version"`
					Commit    string `json:"commit"`
					BuildDate string `json:"build_date"`
					GOOS      string `json:"goos"`
					GOARCH    string `json:"goarch"`
					GoVersion string `json:"go_version"`
				}{
					Version:   Version,
					Commit:    Commit,
					BuildDate: BuildDate,
					GOOS:      runtime.GOOS,
					GOARCH:    runtime.GOARCH,
					GoVersion: runtime.Version(),
				}
				return WriteJSON(out, payload)
			}
			_, err := fmt.Fprintf(out, "saber %s (commit: %s, built: %s, %s/%s)\n",
				Version, Commit, BuildDate, runtime.GOOS, runtime.GOARCH)
			return err
		},
	}
}

// Execute runs a fresh root command against CLI arguments, formats any error to stderr,
// and returns the mapped semantic exit code.
func Execute() int {
	root := NewRootCmd()
	err := root.Execute()
	if err == nil {
		return ExitOK
	}
	code := ExitCode(err)
	msg := strings.TrimSpace(err.Error())
	if msg != "" {
		_, _ = fmt.Fprintf(os.Stderr, "Error: %s\n", msg)
	}
	return code
}
