package fileops

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/bailicode/saber/internal/cli"
	"github.com/spf13/cobra"
)

const (
	conflictRename    = "rename"
	conflictSkip      = "skip"
	conflictOverwrite = "overwrite"
)

type cpOptions struct {
	srcFlag        string
	dstFlag        string
	descFlag       string
	reg            string
	glob           string
	ext            string
	minSize        string
	maxSize        string
	after          string
	before         string
	flat           bool
	onConflict     string
	followSymlinks bool
	dryRun         bool
}

// CpItemResult records the copy outcome (or dry-run plan) for a single matched file.
type CpItemResult struct {
	Source   string `json:"source"`
	RelPath  string `json:"rel_path"`
	Target   string `json:"target"`
	Bytes    int64  `json:"bytes"`
	Action   string `json:"action"`
	Conflict bool   `json:"conflict,omitempty"`
}

// CpSummary represents the structured JSON and summary report of a saber cp invocation.
type CpSummary struct {
	Source         string         `json:"source"`
	Destination    string         `json:"destination"`
	DryRun         bool           `json:"dry_run"`
	OnConflict     string         `json:"on_conflict"`
	Flat           bool           `json:"flat"`
	ExcludedNested bool           `json:"excluded_nested,omitempty"`
	MatchedFiles   int            `json:"matched_files"`
	CopiedFiles    int            `json:"copied_files"`
	RenamedFiles   int            `json:"renamed_files"`
	Overwritten    int            `json:"overwritten_files"`
	SkippedFiles   int            `json:"skipped_files"`
	TotalBytes     int64          `json:"total_bytes"`
	HumanBytes     string         `json:"human_bytes"`
	Files          []CpItemResult `json:"files"`
}

type cpFilter struct {
	re         *regexp.Regexp
	glob       string
	hasGlob    bool
	globHasSep bool
	exts       map[string]struct{}
	hasMinSize bool
	minSize    int64
	hasMaxSize bool
	maxSize    int64
	hasAfter   bool
	afterTime  time.Time
	hasBefore  bool
	beforeTime time.Time
}

type cpCandidate struct {
	srcPath string
	relPath string
	size    int64
	mode    fs.FileMode
	modTime time.Time
}

// NewCpCmd builds the `saber cp` command bound to the provided GlobalOptions.
func NewCpCmd(opts *cli.GlobalOptions) *cobra.Command {
	if opts == nil {
		opts = &cli.GlobalOptions{}
	}
	cfg := &cpOptions{}

	cmd := &cobra.Command{
		Use:   "cp [src] [dst]",
		Short: "Smart filtered file search and safe batch copy",
		Long: "Search and copy files from source to destination with regex/glob/extension/size/time filters,\n" +
			"preserving relative directory structure by default and protecting against silent overwrites and nested self-recursion.",
		Args: cobra.MaximumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runCp(cmd, opts, cfg, args)
		},
	}

	cmd.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return cli.WithExitCode(cli.ExitUsage, err)
	})

	f := cmd.Flags()
	f.StringVar(&cfg.srcFlag, "src", "", "Source file or directory")
	f.StringVar(&cfg.dstFlag, "dst", "", "Destination directory or file")
	f.StringVar(&cfg.descFlag, "desc", "", "Legacy alias for --dst")
	_ = f.MarkHidden("desc")

	f.StringVar(&cfg.reg, "reg", "", "Regular expression matched against normalized slash relative path")
	f.StringVar(&cfg.glob, "glob", "", "Glob pattern matched against path (supports *, ?, [...], **)")
	f.StringVar(&cfg.ext, "ext", "", "Comma-separated file extensions (e.g. .mp3,.mp4)")
	f.StringVar(&cfg.minSize, "min-size", "", "Minimum file size (e.g. 512B, 10KB, 5MB)")
	f.StringVar(&cfg.maxSize, "max-size", "", "Maximum file size (e.g. 100MB, 2GB)")
	f.StringVar(&cfg.after, "after", "", "Modified at/after duration ago or date (e.g. 24h, 7d, 2026-01-01)")
	f.StringVar(&cfg.before, "before", "", "Modified at/before duration ago or date (e.g. 24h, 7d, 2026-01-01)")
	f.BoolVar(&cfg.flat, "flat", false, "Copy all matched files directly into destination root without subdirectories")
	f.StringVar(&cfg.onConflict, "on-conflict", conflictRename, "Target conflict policy: rename, skip, or overwrite")
	f.BoolVar(&cfg.followSymlinks, "follow-symlinks", false, "Follow symbolic links during traversal")
	f.BoolVar(&cfg.dryRun, "dry-run", false, "Preview matched files, target paths, and byte totals without writing to disk")

	return cmd
}

func resolveCpPaths(cfg *cpOptions, args []string) (string, string, error) {
	if cfg.dstFlag != "" && cfg.descFlag != "" && cfg.dstFlag != cfg.descFlag {
		return "", "", cli.NewExitErrorf(cli.ExitUsage, "conflicting --dst (%q) and --desc (%q) values", cfg.dstFlag, cfg.descFlag)
	}
	src := strings.TrimSpace(cfg.srcFlag)
	dst := strings.TrimSpace(cfg.dstFlag)
	if dst == "" {
		dst = strings.TrimSpace(cfg.descFlag)
	}

	switch len(args) {
	case 2:
		if src != "" || dst != "" {
			return "", "", cli.NewExitErrorf(cli.ExitUsage, "do not combine two positional paths with --src or --dst")
		}
		src = strings.TrimSpace(args[0])
		dst = strings.TrimSpace(args[1])
	case 1:
		arg := strings.TrimSpace(args[0])
		switch {
		case src == "" && dst != "":
			src = arg
		case src != "" && dst == "":
			dst = arg
		case src == "" && dst == "":
			return "", "", cli.NewExitErrorf(cli.ExitUsage, "missing destination path (usage: saber cp <src> <dst>)")
		default:
			return "", "", cli.NewExitErrorf(cli.ExitUsage, "unexpected positional argument %q when --src and --dst are already set", arg)
		}
	case 0:
		if src == "" || dst == "" {
			return "", "", cli.NewExitErrorf(cli.ExitUsage, "source and destination paths are required (usage: saber cp <src> <dst>)")
		}
	}

	if src == "" || dst == "" {
		return "", "", cli.NewExitErrorf(cli.ExitUsage, "source and destination paths cannot be empty")
	}
	return src, dst, nil
}

func buildCpFilter(cfg *cpOptions, now time.Time) (*cpFilter, error) {
	flt := &cpFilter{}

	if cfg.reg != "" {
		re, err := regexp.Compile(cfg.reg)
		if err != nil {
			return nil, cli.NewExitErrorf(cli.ExitUsage, "invalid --reg pattern %q: %v", cfg.reg, err)
		}
		flt.re = re
	}

	if cfg.glob != "" {
		normGlob := filepath.ToSlash(strings.TrimSpace(cfg.glob))
		if normGlob == "" {
			return nil, cli.NewExitErrorf(cli.ExitUsage, "invalid --glob pattern: empty")
		}
		if err := validateSlashGlob(normGlob); err != nil {
			return nil, cli.NewExitErrorf(cli.ExitUsage, "invalid --glob pattern %q: %v", cfg.glob, err)
		}
		flt.glob = normGlob
		flt.hasGlob = true
		flt.globHasSep = strings.ContainsRune(normGlob, '/')
	}

	if cfg.ext != "" {
		exts := make(map[string]struct{})
		for _, part := range strings.Split(cfg.ext, ",") {
			tok := strings.ToLower(strings.TrimSpace(part))
			if tok == "" {
				continue
			}
			if !strings.HasPrefix(tok, ".") {
				tok = "." + tok
			}
			if tok == "." {
				continue
			}
			exts[tok] = struct{}{}
		}
		if len(exts) == 0 {
			return nil, cli.NewExitErrorf(cli.ExitUsage, "invalid --ext value %q: provide at least one extension (e.g. .mp3,.mp4)", cfg.ext)
		}
		flt.exts = exts
	}

	if cfg.minSize != "" {
		sz, err := cli.ParseSize(cfg.minSize)
		if err != nil {
			return nil, cli.NewExitErrorf(cli.ExitUsage, "invalid --min-size: %v", err)
		}
		flt.hasMinSize = true
		flt.minSize = sz
	}

	if cfg.maxSize != "" {
		sz, err := cli.ParseSize(cfg.maxSize)
		if err != nil {
			return nil, cli.NewExitErrorf(cli.ExitUsage, "invalid --max-size: %v", err)
		}
		flt.hasMaxSize = true
		flt.maxSize = sz
	}

	if flt.hasMinSize && flt.hasMaxSize && flt.minSize > flt.maxSize {
		return nil, cli.NewExitErrorf(cli.ExitUsage, "--min-size (%d) cannot be greater than --max-size (%d)", flt.minSize, flt.maxSize)
	}

	if cfg.after != "" {
		ts, err := parseTimeBound(cfg.after, now)
		if err != nil {
			return nil, cli.NewExitErrorf(cli.ExitUsage, "invalid --after value %q: %v", cfg.after, err)
		}
		flt.hasAfter = true
		flt.afterTime = ts
	}

	if cfg.before != "" {
		ts, err := parseTimeBound(cfg.before, now)
		if err != nil {
			return nil, cli.NewExitErrorf(cli.ExitUsage, "invalid --before value %q: %v", cfg.before, err)
		}
		flt.hasBefore = true
		flt.beforeTime = ts
	}

	if flt.hasAfter && flt.hasBefore && flt.afterTime.After(flt.beforeTime) {
		return nil, cli.NewExitErrorf(cli.ExitUsage, "--after (%s) cannot be later than --before (%s)",
			flt.afterTime.Format(time.RFC3339), flt.beforeTime.Format(time.RFC3339))
	}

	return flt, nil
}

func parseTimeBound(raw string, now time.Time) (time.Time, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, errors.New("empty value")
	}

	// 1. Try human duration (supports standard time.ParseDuration plus d/w units, e.g. "24h", "7d", "2w").
	if d, ok, err := tryParsePositiveDuration(s); err != nil {
		return time.Time{}, err
	} else if ok {
		return now.Add(-d), nil
	}

	// 2. Try RFC3339 first (explicit timezone).
	if ts, err := time.Parse(time.RFC3339, s); err == nil {
		return ts, nil
	}

	// 3. Try local date / datetime layouts.
	localLayouts := []string{
		"2006-01-02",
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05",
		"2006-01-02 15:04",
		"2006-01-02T15:04",
	}
	for _, layout := range localLayouts {
		if ts, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return ts, nil
		}
	}

	return time.Time{}, errors.New("expected positive duration (e.g. 24h, 7d) or date (YYYY-MM-DD / RFC3339)")
}

func tryParsePositiveDuration(s string) (time.Duration, bool, error) {
	if strings.HasPrefix(s, "-") {
		// Distinguish negative duration like "-24h" from invalid date.
		if _, err := time.ParseDuration(s[1:]); err == nil || hasDayWeekSuffix(s[1:]) {
			return 0, false, errors.New("duration must be positive (e.g. 24h)")
		}
		return 0, false, nil
	}
	if hasDayWeekSuffix(s) {
		unit := strings.ToLower(s[len(s)-1:])
		numStr := strings.TrimSpace(s[:len(s)-1])
		val, err := strconv.ParseFloat(numStr, 64)
		if err != nil || val < 0 {
			return 0, false, nil
		}
		mult := 24 * time.Hour
		if unit == "w" {
			mult = 7 * 24 * time.Hour
		}
		return time.Duration(val * float64(mult)), true, nil
	}
	if d, err := time.ParseDuration(s); err == nil {
		if d < 0 {
			return 0, false, errors.New("duration must be positive (e.g. 24h)")
		}
		return d, true, nil
	}
	return 0, false, nil
}

func hasDayWeekSuffix(s string) bool {
	if len(s) < 2 {
		return false
	}
	last := s[len(s)-1]
	if last != 'd' && last != 'D' && last != 'w' && last != 'W' {
		return false
	}
	for i := 0; i < len(s)-1; i++ {
		c := s[i]
		if (c < '0' || c > '9') && c != '.' {
			return false
		}
	}
	return true
}

func (f *cpFilter) matches(relSlash string, size int64, modTime time.Time) bool {
	if f.re != nil && !f.re.MatchString(relSlash) {
		return false
	}
	if f.hasGlob {
		target := relSlash
		if !f.globHasSep {
			target = slashBase(relSlash)
		}
		if !matchSlashGlob(f.glob, target) {
			return false
		}
	}
	if len(f.exts) > 0 {
		ext := strings.ToLower(filepath.Ext(relSlash))
		if _, ok := f.exts[ext]; !ok {
			return false
		}
	}
	if f.hasMinSize && size < f.minSize {
		return false
	}
	if f.hasMaxSize && size > f.maxSize {
		return false
	}
	if f.hasAfter && modTime.Before(f.afterTime) {
		return false
	}
	if f.hasBefore && modTime.After(f.beforeTime) {
		return false
	}
	return true
}

func slashBase(p string) string {
	idx := strings.LastIndexByte(p, '/')
	if idx < 0 {
		return p
	}
	return p[idx+1:]
}

func runCp(cmd *cobra.Command, opts *cli.GlobalOptions, cfg *cpOptions, args []string) error {
	srcRaw, dstRaw, err := resolveCpPaths(cfg, args)
	if err != nil {
		return err
	}

	policy := strings.ToLower(strings.TrimSpace(cfg.onConflict))
	switch policy {
	case conflictRename, conflictSkip, conflictOverwrite:
	default:
		return cli.NewExitErrorf(cli.ExitUsage, "invalid --on-conflict policy %q (expected rename, skip, or overwrite)", cfg.onConflict)
	}

	flt, err := buildCpFilter(cfg, time.Now())
	if err != nil {
		return err
	}

	errW := cmd.ErrOrStderr()
	outW := cmd.OutOrStdout()

	srcInfo, isSymlinkSrc, err := statEntry(srcRaw, cfg.followSymlinks)
	if err != nil {
		return cli.NewExitErrorf(cli.ExitError, "source %q: %v", srcRaw, err)
	}
	if isSymlinkSrc && !cfg.followSymlinks {
		if !opts.Quiet {
			_, _ = fmt.Fprintf(errW, "warning: skipping symlink source %s (pass --follow-symlinks to follow)\n", srcRaw)
		}
		summary := &CpSummary{
			Source:      srcRaw,
			Destination: dstRaw,
			DryRun:      cfg.dryRun,
			OnConflict:  policy,
			Flat:        cfg.flat,
			HumanBytes:  cli.FormatBytes(0),
			Files:       make([]CpItemResult, 0),
		}
		return writeCpOutput(outW, opts, summary)
	}

	srcCanon, err := canonicalizePath(srcRaw)
	if err != nil {
		return cli.NewExitErrorf(cli.ExitError, "resolve source %q: %v", srcRaw, err)
	}
	dstCanon, err := canonicalizePath(dstRaw)
	if err != nil {
		return cli.NewExitErrorf(cli.ExitError, "resolve destination %q: %v", dstRaw, err)
	}

	dstHasTrailingSep := hasTrailingSeparator(dstRaw)
	dstInfo, dstExistsErr := os.Stat(dstRaw)
	dstExists := dstExistsErr == nil

	if srcInfo.IsDir() {
		if dstExists && !dstInfo.IsDir() {
			return cli.NewExitErrorf(cli.ExitConflict, "destination %q exists and is not a directory", dstRaw)
		}
		if dstExists && os.SameFile(srcInfo, dstInfo) {
			return cli.NewExitErrorf(cli.ExitConflict, "destination %q cannot be the same directory as source %q", dstRaw, srcRaw)
		}
		same, dstInsideSrc := compareContainment(srcCanon, dstCanon)
		if same {
			return cli.NewExitErrorf(cli.ExitConflict, "destination %q cannot be the same directory as source %q", dstRaw, srcRaw)
		}
		if dstInsideSrc {
			opts.Debugf(errW, "destination %s is nested inside source %s; excluding destination subtree from traversal", dstCanon, srcCanon)
		}

		candidates, err := collectDirCandidates(srcRaw, srcCanon, dstCanon, dstInsideSrc, cfg.followSymlinks, flt, opts, errW)
		if err != nil {
			return err
		}

		return executeCpBatch(outW, opts, cfg, policy, srcRaw, dstRaw, true, dstHasTrailingSep, dstInsideSrc, candidates)
	}

	// Single-file source mode.
	if !srcInfo.Mode().IsRegular() {
		return cli.NewExitErrorf(cli.ExitError, "source %q is not a regular file or directory", srcRaw)
	}
	baseName := filepath.Base(srcRaw)
	var plannedDstFile string
	dstIsDirMode := cfg.flat || dstHasTrailingSep || (dstExists && dstInfo.IsDir())
	if dstIsDirMode {
		plannedDstFile = filepath.Join(dstRaw, baseName)
	} else {
		plannedDstFile = dstRaw
	}
	plannedDstCanon, err := canonicalizePath(plannedDstFile)
	if err == nil {
		same, _ := compareContainment(srcCanon, plannedDstCanon)
		if same {
			return cli.NewExitErrorf(cli.ExitConflict, "source %q and destination %q refer to the same file", srcRaw, dstRaw)
		}
	}
	if pfInfo, pfErr := os.Stat(plannedDstFile); pfErr == nil && os.SameFile(srcInfo, pfInfo) {
		return cli.NewExitErrorf(cli.ExitConflict, "source %q and destination %q refer to the same file", srcRaw, dstRaw)
	}

	var candidates []cpCandidate
	if flt.matches(filepath.ToSlash(baseName), srcInfo.Size(), srcInfo.ModTime()) {
		candidates = append(candidates, cpCandidate{
			srcPath: srcRaw,
			relPath: baseName,
			size:    srcInfo.Size(),
			mode:    srcInfo.Mode(),
			modTime: srcInfo.ModTime(),
		})
	}

	return executeCpBatch(outW, opts, cfg, policy, srcRaw, dstRaw, dstIsDirMode, dstHasTrailingSep, false, candidates)
}

func collectDirCandidates(
	srcRoot string,
	srcCanon string,
	dstCanon string,
	excludeDst bool,
	followSymlinks bool,
	flt *cpFilter,
	opts *cli.GlobalOptions,
	errW io.Writer,
) ([]cpCandidate, error) {
	var candidates []cpCandidate

	var walk func(currDir, relDir string, ancestorCanons []string) error
	walk = func(currDir, relDir string, ancestorCanons []string) error {
		entries, err := os.ReadDir(currDir)
		if err != nil {
			return cli.NewExitErrorf(cli.ExitError, "read directory %q: %v", currDir, err)
		}
		sort.Slice(entries, func(i, j int) bool {
			return entries[i].Name() < entries[j].Name()
		})

		for _, entry := range entries {
			name := entry.Name()
			fullPath := filepath.Join(currDir, name)
			relPath := name
			if relDir != "" {
				relPath = filepath.Join(relDir, name)
			}

			if excludeDst {
				if entryCanon, cErr := canonicalizePath(fullPath); cErr == nil {
					sameAsDst, insideDst := compareContainment(dstCanon, entryCanon)
					if sameAsDst || insideDst {
						opts.Debugf(errW, "skipping nested destination path %s", fullPath)
						continue
					}
				}
			}

			typ := entry.Type()
			isSymlink := typ&fs.ModeSymlink != 0
			if isSymlink && !followSymlinks {
				opts.Debugf(errW, "skipping symlink %s", fullPath)
				continue
			}

			var info fs.FileInfo
			if isSymlink {
				st, stErr := os.Stat(fullPath)
				if stErr != nil {
					if !opts.Quiet {
						_, _ = fmt.Fprintf(errW, "warning: skipping broken symlink %s: %v\n", fullPath, stErr)
					}
					continue
				}
				info = st
			} else {
				st, stErr := entry.Info()
				if stErr != nil {
					return cli.NewExitErrorf(cli.ExitError, "stat %q: %v", fullPath, stErr)
				}
				info = st
			}

			if info.IsDir() {
				dirCanon, cErr := canonicalizePath(fullPath)
				if cErr == nil {
					if excludeDst {
						sameAsDst, insideDst := compareContainment(dstCanon, dirCanon)
						if sameAsDst || insideDst {
							opts.Debugf(errW, "skipping symlinked destination subtree %s", fullPath)
							continue
						}
					}
					if containsCanonPath(ancestorCanons, dirCanon) {
						if !opts.Quiet {
							_, _ = fmt.Fprintf(errW, "warning: skipping symlink directory cycle at %s\n", fullPath)
						}
						continue
					}
					nextAncestors := append(ancestorCanons[:len(ancestorCanons):len(ancestorCanons)], dirCanon)
					if err := walk(fullPath, relPath, nextAncestors); err != nil {
						return err
					}
					continue
				}
				if err := walk(fullPath, relPath, ancestorCanons); err != nil {
					return err
				}
				continue
			}

			if !info.Mode().IsRegular() {
				continue
			}

			relSlash := filepath.ToSlash(relPath)
			if flt.matches(relSlash, info.Size(), info.ModTime()) {
				candidates = append(candidates, cpCandidate{
					srcPath: fullPath,
					relPath: relPath,
					size:    info.Size(),
					mode:    info.Mode(),
					modTime: info.ModTime(),
				})
			}
		}
		return nil
	}

	if err := walk(srcRoot, "", []string{srcCanon}); err != nil {
		return nil, err
	}
	return candidates, nil
}

func executeCpBatch(
	outW io.Writer,
	opts *cli.GlobalOptions,
	cfg *cpOptions,
	policy string,
	srcRaw string,
	dstRaw string,
	dstIsDir bool,
	_ bool,
	excludedNested bool,
	candidates []cpCandidate,
) error {
	summary := &CpSummary{
		Source:         srcRaw,
		Destination:    dstRaw,
		DryRun:         cfg.dryRun,
		OnConflict:     policy,
		Flat:           cfg.flat,
		ExcludedNested: excludedNested,
		MatchedFiles:   len(candidates),
		Files:          make([]CpItemResult, 0, len(candidates)),
	}

	// Track targets claimed during this batch so --dry-run and --flat model multi-file collisions identically.
	claimed := make(map[string]struct{}, len(candidates))
	copyBuf := make([]byte, 64*1024)

	for _, c := range candidates {
		var desiredTarget string
		if !dstIsDir {
			desiredTarget = dstRaw
		} else if cfg.flat {
			desiredTarget = filepath.Join(dstRaw, filepath.Base(c.relPath))
		} else {
			desiredTarget = filepath.Join(dstRaw, c.relPath)
		}

		finalTarget, action, hadConflict, err := resolveTargetConflict(desiredTarget, policy, claimed, cfg.dryRun)
		if err != nil {
			return err
		}

		item := CpItemResult{
			Source:   c.srcPath,
			RelPath:  filepath.ToSlash(c.relPath),
			Target:   finalTarget,
			Bytes:    c.size,
			Action:   action,
			Conflict: hadConflict,
		}

		if action == "skipped" {
			summary.SkippedFiles++
			summary.Files = append(summary.Files, item)
			continue
		}

		claimed[normalizePathKey(finalTarget)] = struct{}{}

		if !cfg.dryRun {
			if err := copyFileAtomic(c.srcPath, finalTarget, c.mode, c.modTime, copyBuf); err != nil {
				return err
			}
			summary.CopiedFiles++
			switch action {
			case "renamed":
				summary.RenamedFiles++
			case "overwritten":
				summary.Overwritten++
			}
		} else {
			switch action {
			case "renamed":
				item.Action = "dry-run (rename)"
				summary.RenamedFiles++
			case "overwritten":
				item.Action = "dry-run (overwrite)"
				summary.Overwritten++
			default:
				item.Action = "dry-run"
			}
		}

		summary.TotalBytes += c.size
		summary.Files = append(summary.Files, item)
	}

	summary.HumanBytes = cli.FormatBytes(uint64(summary.TotalBytes))
	return writeCpOutput(outW, opts, summary)
}

func resolveTargetConflict(
	desired string,
	policy string,
	claimed map[string]struct{},
	dryRun bool,
) (finalPath string, action string, conflict bool, err error) {
	exists, isDir := targetExistsState(desired, claimed, dryRun)
	if !exists {
		return desired, "copied", false, nil
	}

	switch policy {
	case conflictSkip:
		return desired, "skipped", true, nil
	case conflictOverwrite:
		if isDir {
			return "", "", true, cli.NewExitErrorf(cli.ExitConflict, "cannot overwrite existing directory %q with a file", desired)
		}
		return desired, "overwritten", true, nil
	case conflictRename:
		dir := filepath.Dir(desired)
		base := filepath.Base(desired)
		stem, ext := splitStemAndExt(base)
		for idx := 1; ; idx++ {
			candidate := filepath.Join(dir, fmt.Sprintf("%s (%d)%s", stem, idx, ext))
			cExists, _ := targetExistsState(candidate, claimed, dryRun)
			if !cExists {
				return candidate, "renamed", true, nil
			}
		}
	default:
		return "", "", false, cli.NewExitErrorf(cli.ExitUsage, "unsupported conflict policy %q", policy)
	}
}

func targetExistsState(target string, claimed map[string]struct{}, dryRun bool) (exists bool, isDir bool) {
	if st, err := os.Lstat(target); err == nil {
		return true, st.IsDir()
	}
	if dryRun {
		if _, ok := claimed[normalizePathKey(target)]; ok {
			return true, false
		}
	} else if _, ok := claimed[normalizePathKey(target)]; ok {
		return true, false
	}
	return false, false
}

func splitStemAndExt(base string) (string, string) {
	if strings.HasPrefix(base, ".") && strings.Count(base, ".") == 1 {
		return base, ""
	}
	ext := filepath.Ext(base)
	if ext == "" {
		return base, ""
	}
	return strings.TrimSuffix(base, ext), ext
}

func copyFileAtomic(srcPath, dstPath string, mode fs.FileMode, modTime time.Time, buf []byte) error {
	parentDir := filepath.Dir(dstPath)
	if err := os.MkdirAll(parentDir, 0o755); err != nil {
		return cli.NewExitErrorf(cli.ExitError, "create destination directory %q: %v", parentDir, err)
	}

	sf, err := os.Open(srcPath)
	if err != nil {
		return cli.NewExitErrorf(cli.ExitError, "open source %q: %v", srcPath, err)
	}
	defer func() { _ = sf.Close() }()

	tf, err := os.CreateTemp(parentDir, ".saber-cp-*.tmp")
	if err != nil {
		return cli.NewExitErrorf(cli.ExitError, "create temp file in %q: %v", parentDir, err)
	}
	tmpName := tf.Name()
	committed := false
	defer func() {
		if !committed {
			_ = tf.Close()
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := io.CopyBuffer(tf, sf, buf); err != nil {
		return cli.NewExitErrorf(cli.ExitError, "copy %q -> %q: %v", srcPath, dstPath, err)
	}
	if err := tf.Close(); err != nil {
		return cli.NewExitErrorf(cli.ExitError, "flush temp file for %q: %v", dstPath, err)
	}

	perm := mode.Perm()
	if perm == 0 {
		perm = 0o644
	}
	if !modTime.IsZero() {
		_ = os.Chtimes(tmpName, modTime, modTime)
	}

	if err := os.Rename(tmpName, dstPath); err != nil {
		// On Windows, replacing a read-only file may require clearing the read-only bit first.
		if runtime.GOOS == "windows" {
			_ = os.Chmod(dstPath, 0o666)
			err = os.Rename(tmpName, dstPath)
		}
		if err != nil {
			return cli.NewExitErrorf(cli.ExitError, "commit destination %q: %v", dstPath, err)
		}
	}
	committed = true

	if !modTime.IsZero() {
		_ = os.Chtimes(dstPath, modTime, modTime)
	}
	_ = os.Chmod(dstPath, perm)
	return nil
}

func writeCpOutput(w io.Writer, opts *cli.GlobalOptions, s *CpSummary) error {
	if opts != nil && opts.JSON {
		return cli.WriteJSON(w, s)
	}
	if opts != nil && opts.Quiet && !s.DryRun {
		return nil
	}

	if len(s.Files) > 0 {
		tbl := cli.NewTable("ACTION", "SIZE", "SOURCE", "TARGET")
		for _, f := range s.Files {
			tbl.AddRow(
				f.Action,
				cli.FormatBytes(uint64(f.Bytes)),
				f.RelPath,
				filepath.ToSlash(f.Target),
			)
		}
		if err := tbl.Render(w); err != nil {
			return err
		}
	}

	if s.DryRun {
		_, err := fmt.Fprintf(w, "Dry run: %d matched (%d would rename, %d would overwrite, %d skipped), Total: %s (%d bytes)\n",
			s.MatchedFiles, s.RenamedFiles, s.Overwritten, s.SkippedFiles, s.HumanBytes, s.TotalBytes)
		return err
	}
	_, err := fmt.Fprintf(w, "Matched: %d, Copied: %d (%d renamed, %d overwritten, %d skipped), Total: %s (%d bytes)\n",
		s.MatchedFiles, s.CopiedFiles, s.RenamedFiles, s.Overwritten, s.SkippedFiles, s.HumanBytes, s.TotalBytes)
	return err
}

func statEntry(p string, followSymlinks bool) (fs.FileInfo, bool, error) {
	lst, err := os.Lstat(p)
	if err != nil {
		return nil, false, err
	}
	isSymlink := lst.Mode()&fs.ModeSymlink != 0
	if !isSymlink || !followSymlinks {
		return lst, isSymlink, nil
	}
	st, err := os.Stat(p)
	if err != nil {
		return nil, true, err
	}
	return st, true, nil
}

func hasTrailingSeparator(p string) bool {
	if p == "" {
		return false
	}
	last := p[len(p)-1]
	return last == '/' || last == '\\'
}

func canonicalizePath(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	abs = filepath.Clean(abs)

	// Walk upward until an existing path prefix is found so EvalSymlinks resolves OS aliases
	// (such as macOS /var -> /private/var or Windows 8.3 short paths) even when destination does not exist yet.
	cur := abs
	var tail []string
	for {
		if _, err := os.Lstat(cur); err == nil {
			resolved, evalErr := filepath.EvalSymlinks(cur)
			if evalErr == nil {
				cur = resolved
			}
			for i := len(tail) - 1; i >= 0; i-- {
				cur = filepath.Join(cur, tail[i])
			}
			return filepath.Clean(cur), nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return abs, nil
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
}

func compareContainment(baseCanon, targetCanon string) (same bool, targetInsideBase bool) {
	b := filepath.Clean(baseCanon)
	t := filepath.Clean(targetCanon)
	if runtime.GOOS == "windows" {
		b = strings.ToLower(b)
		t = strings.ToLower(t)
	}
	rel, err := filepath.Rel(b, t)
	if err != nil {
		return false, false
	}
	if rel == "." {
		return true, false
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return false, false
	}
	return false, true
}

func containsCanonPath(list []string, target string) bool {
	key := normalizePathKey(target)
	for _, item := range list {
		if normalizePathKey(item) == key {
			return true
		}
	}
	return false
}

func normalizePathKey(p string) string {
	clean := filepath.Clean(p)
	if runtime.GOOS == "windows" {
		return strings.ToLower(clean)
	}
	return clean
}

// validateSlashGlob validates a forward-slash glob pattern supporting *, ?, [...], and **.
func validateSlashGlob(pattern string) error {
	for i := 0; i < len(pattern); i++ {
		if pattern[i] == '[' {
			j := i + 1
			if j < len(pattern) && (pattern[j] == '!' || pattern[j] == '^') {
				j++
			}
			if j < len(pattern) && pattern[j] == ']' {
				j++
			}
			closed := false
			for j < len(pattern) {
				if pattern[j] == '\\' {
					j += 2
					continue
				}
				if pattern[j] == ']' {
					closed = true
					i = j
					break
				}
				j++
			}
			if !closed {
				return errors.New("unclosed character class '['")
			}
		}
	}
	return nil
}

func matchSlashGlob(pattern, name string) bool {
	patSegs := strings.Split(pattern, "/")
	nameSegs := strings.Split(name, "/")
	return matchGlobSegments(patSegs, nameSegs)
}

func matchGlobSegments(patSegs, nameSegs []string) bool {
	for len(patSegs) > 0 {
		seg := patSegs[0]
		if seg == "**" {
			// Collapse consecutive ** segments.
			for len(patSegs) > 1 && patSegs[1] == "**" {
				patSegs = patSegs[1:]
			}
			if len(patSegs) == 1 {
				return true
			}
			for idx := 0; idx <= len(nameSegs); idx++ {
				if matchGlobSegments(patSegs[1:], nameSegs[idx:]) {
					return true
				}
			}
			return false
		}
		if len(nameSegs) == 0 {
			return false
		}
		if !matchSingleSegment(seg, nameSegs[0]) {
			return false
		}
		patSegs = patSegs[1:]
		nameSegs = nameSegs[1:]
	}
	return len(nameSegs) == 0
}

func matchSingleSegment(pattern, s string) bool {
	px, sx := 0, 0
	nextPx, nextSx := 0, 0
	for px < len(pattern) || sx < len(s) {
		if px < len(pattern) {
			c := pattern[px]
			switch c {
			case '*':
				nextPx = px
				nextSx = sx + 1
				px++
				continue
			case '?':
				if sx < len(s) {
					px++
					sx++
					continue
				}
			case '[':
				if sx < len(s) {
					matched, endIdx := matchCharClass(pattern[px:], s[sx])
					if matched {
						px += endIdx
						sx++
						continue
					}
				}
			case '\\':
				if px+1 < len(pattern) {
					px++
				}
				if sx < len(s) && pattern[px] == s[sx] {
					px++
					sx++
					continue
				}
			default:
				if sx < len(s) && c == s[sx] {
					px++
					sx++
					continue
				}
			}
		}
		if nextSx > 0 && nextSx <= len(s) {
			px = nextPx
			sx = nextSx
			continue
		}
		return false
	}
	return true
}

func matchCharClass(classPat string, ch byte) (bool, int) {
	// classPat starts with '[' and was already validated by validateSlashGlob.
	i := 1
	negate := false
	if i < len(classPat) && (classPat[i] == '!' || classPat[i] == '^') {
		negate = true
		i++
	}
	matched := false
	first := true
	var prev byte
	hasPrev := false
	for i < len(classPat) {
		c := classPat[i]
		if c == ']' && !first {
			if negate {
				return !matched, i + 1
			}
			return matched, i + 1
		}
		first = false
		if c == '\\' && i+1 < len(classPat) {
			i++
			c = classPat[i]
		}
		if c == '-' && hasPrev && i+1 < len(classPat) && classPat[i+1] != ']' {
			i++
			hi := classPat[i]
			if hi == '\\' && i+1 < len(classPat) {
				i++
				hi = classPat[i]
			}
			if prev <= ch && ch <= hi {
				matched = true
			}
			hasPrev = false
			i++
			continue
		}
		if c == ch {
			matched = true
		}
		prev = c
		hasPrev = true
		i++
	}
	return false, len(classPat)
}
