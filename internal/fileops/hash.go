package fileops

import (
	"bufio"
	"bytes"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"hash"
	"hash/crc32"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf16"

	"github.com/bailicode/saber/internal/cli"
	"github.com/spf13/cobra"
)

type hashOptions struct {
	algo           string
	recursive      bool
	followSymlinks bool
	upper          bool
	short          bool
	checkFile      string
	expect         string
}

// HashEntry holds computed digest(s) for a single file or stdin stream.
type HashEntry struct {
	Path      string            `json:"path"`
	Bytes     int64             `json:"bytes"`
	Algorithm string            `json:"algorithm,omitempty"`
	Digest    string            `json:"digest,omitempty"`
	Digests   map[string]string `json:"digests"`
}

// HashReport is the JSON output schema for checksum calculation mode.
type HashReport struct {
	Algorithms []string    `json:"algorithms"`
	Results    []HashEntry `json:"results"`
}

// HashCheckItem records verification result for a single target in --check or --expect mode.
type HashCheckItem struct {
	Path      string `json:"path"`
	Algorithm string `json:"algorithm"`
	Expected  string `json:"expected"`
	Actual    string `json:"actual,omitempty"`
	Status    string `json:"status"`
	OK        bool   `json:"ok"`
	Error     string `json:"error,omitempty"`
}

// HashCheckReport is the JSON output schema for checksum verification (--check and --expect).
type HashCheckReport struct {
	OK      bool            `json:"ok"`
	Total   int             `json:"total"`
	Passed  int             `json:"passed"`
	Failed  int             `json:"failed"`
	Results []HashCheckItem `json:"results"`
}

type hashInputTarget struct {
	displayPath string
	fsPath      string
	isStdin     bool
}

// NewHashCmd builds the `saber hash` command bound to the provided GlobalOptions.
func NewHashCmd(opts *cli.GlobalOptions) *cobra.Command {
	if opts == nil {
		opts = &cli.GlobalOptions{}
	}
	cfg := &hashOptions{}

	cmd := &cobra.Command{
		Use:   "hash [paths...]",
		Short: "Calculate and verify multi-algorithm file or stdin checksums",
		Long: "Compute MD5, SHA1, SHA256, SHA512, or CRC32 checksums for files, directories, or stdin,\n" +
			"with sha256sum-compatible output, --check verification, and single-target --expect matching.",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runHash(cmd, opts, cfg, args)
		},
	}

	cmd.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return cli.WithExitCode(cli.ExitUsage, err)
	})

	f := cmd.Flags()
	f.StringVarP(&cfg.algo, "algo", "a", "sha256", "Hash algorithm(s), comma-separated: md5, sha1, sha256, sha512, crc32")
	f.BoolVarP(&cfg.recursive, "recursive", "r", false, "Recursively hash files in directories in sorted order")
	f.BoolVar(&cfg.followSymlinks, "follow-symlinks", false, "Follow symbolic links when hashing files or directories")
	f.BoolVar(&cfg.upper, "upper", false, "Format hexadecimal digests in uppercase")
	f.BoolVar(&cfg.short, "short", false, "Print bare digest when hashing a single input")
	f.StringVarP(&cfg.checkFile, "check", "c", "", "Read checksums from file (or '-') and verify them")
	f.StringVar(&cfg.expect, "expect", "", "Verify a single file or stdin against an expected hex digest")

	return cmd
}

func runHash(cmd *cobra.Command, opts *cli.GlobalOptions, cfg *hashOptions, args []string) error {
	checkSet := cmd.Flags().Changed("check")
	expectSet := cmd.Flags().Changed("expect")
	algoForced := cmd.Flags().Changed("algo")

	if checkSet && expectSet {
		return cli.NewExitErrorf(cli.ExitUsage, "cannot combine -c/--check and --expect")
	}

	algos, err := parseHashAlgorithms(cfg.algo)
	if err != nil {
		return err
	}

	if checkSet {
		if strings.TrimSpace(cfg.checkFile) == "" {
			return cli.NewExitErrorf(cli.ExitUsage, "-c/--check requires a checksum file path (or '-')")
		}
		if len(args) > 0 {
			return cli.NewExitErrorf(cli.ExitUsage, "-c/--check does not accept positional target paths")
		}
		if algoForced && len(algos) > 1 {
			return cli.NewExitErrorf(cli.ExitUsage, "-c/--check requires a single algorithm when -a/--algo is explicitly specified")
		}
		forcedAlgo := ""
		if algoForced {
			forcedAlgo = algos[0]
		}
		return runHashCheck(cmd, opts, cfg, forcedAlgo)
	}

	if expectSet {
		return runHashExpect(cmd, opts, cfg, args, algos, algoForced)
	}

	return runHashCompute(cmd, opts, cfg, args, algos)
}

func parseHashAlgorithms(raw string) ([]string, error) {
	parts := strings.Split(raw, ",")
	var out []string
	seen := make(map[string]struct{})
	for _, part := range parts {
		name := canonicalAlgoName(part)
		if name == "" {
			if strings.TrimSpace(part) == "" {
				continue
			}
			return nil, cli.NewExitErrorf(cli.ExitUsage, "unsupported hash algorithm %q (supported: md5, sha1, sha256, sha512, crc32)", strings.TrimSpace(part))
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	if len(out) == 0 {
		return nil, cli.NewExitErrorf(cli.ExitUsage, "at least one hash algorithm is required")
	}
	return out, nil
}

func canonicalAlgoName(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "md5":
		return "md5"
	case "sha1", "sha-1":
		return "sha1"
	case "sha256", "sha-256", "sha2-256":
		return "sha256"
	case "sha512", "sha-512", "sha2-512":
		return "sha512"
	case "crc32", "crc32-ieee":
		return "crc32"
	default:
		return ""
	}
}

func newHasher(algo string) (hash.Hash, error) {
	switch algo {
	case "md5":
		return md5.New(), nil
	case "sha1":
		return sha1.New(), nil
	case "sha256":
		return sha256.New(), nil
	case "sha512":
		return sha512.New(), nil
	case "crc32":
		return crc32.NewIEEE(), nil
	default:
		return nil, fmt.Errorf("unsupported algorithm %q", algo)
	}
}

func algoHexLength(algo string) int {
	switch algo {
	case "crc32":
		return 8
	case "md5":
		return 32
	case "sha1":
		return 40
	case "sha256":
		return 64
	case "sha512":
		return 128
	default:
		return 0
	}
}

func detectAlgoByHexLength(hexLen int) string {
	switch hexLen {
	case 8:
		return "crc32"
	case 32:
		return "md5"
	case 40:
		return "sha1"
	case 64:
		return "sha256"
	case 128:
		return "sha512"
	default:
		return ""
	}
}

func isHexString(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func formatDigestCase(hexStr string, upper bool) string {
	if upper {
		return strings.ToUpper(hexStr)
	}
	return strings.ToLower(hexStr)
}

func computeStreamDigests(r io.Reader, algos []string, upper bool, copyBuf []byte) (map[string]string, int64, error) {
	hashers := make([]hash.Hash, len(algos))
	writers := make([]io.Writer, len(algos))
	for i, a := range algos {
		h, err := newHasher(a)
		if err != nil {
			return nil, 0, err
		}
		hashers[i] = h
		writers[i] = h
	}

	mw := io.MultiWriter(writers...)
	n, err := io.CopyBuffer(mw, r, copyBuf)
	if err != nil {
		return nil, n, err
	}

	digests := make(map[string]string, len(algos))
	for i, a := range algos {
		rawHex := hex.EncodeToString(hashers[i].Sum(nil))
		digests[a] = formatDigestCase(rawHex, upper)
	}
	return digests, n, nil
}

func computeTargetDigests(target hashInputTarget, stdin io.Reader, algos []string, upper bool, copyBuf []byte) (map[string]string, int64, error) {
	if target.isStdin {
		if stdin == nil {
			return nil, 0, cli.NewExitErrorf(cli.ExitUsage, "missing stdin stream")
		}
		return computeStreamDigests(stdin, algos, upper, copyBuf)
	}
	f, err := os.Open(target.fsPath)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = f.Close() }()
	return computeStreamDigests(f, algos, upper, copyBuf)
}

func collectHashTargets(cmd *cobra.Command, opts *cli.GlobalOptions, cfg *hashOptions, args []string) ([]hashInputTarget, bool, error) {
	in := cmd.InOrStdin()
	errW := cmd.ErrOrStderr()

	if len(args) == 0 {
		if in == nil || cli.IsTerminalInput(in) {
			return nil, false, cli.NewExitErrorf(cli.ExitUsage, "missing input: provide file path(s) or pipe data via stdin")
		}
		return []hashInputTarget{{displayPath: "-", isStdin: true}}, false, nil
	}

	var targets []hashInputTarget
	hadErr := false
	seenStdin := false

	for _, arg := range args {
		if arg == "-" {
			if seenStdin {
				return nil, false, cli.NewExitErrorf(cli.ExitUsage, "stdin ('-') can only be hashed once per invocation")
			}
			seenStdin = true
			targets = append(targets, hashInputTarget{displayPath: "-", isStdin: true})
			continue
		}

		info, isSymlink, err := statEntry(arg, cfg.followSymlinks)
		if err != nil {
			_, _ = fmt.Fprintf(errW, "hash: %s: %v\n", arg, err)
			hadErr = true
			continue
		}
		if isSymlink && !cfg.followSymlinks {
			if !opts.Quiet {
				_, _ = fmt.Fprintf(errW, "warning: skipping symlink %s (pass --follow-symlinks to follow)\n", arg)
			}
			continue
		}
		if info.IsDir() {
			if !cfg.recursive {
				_, _ = fmt.Fprintf(errW, "hash: %s: is a directory (pass -r/--recursive to walk directories)\n", arg)
				hadErr = true
				continue
			}
			dirTargets, dirHadErr := walkHashDirectory(arg, cfg.followSymlinks, opts, errW)
			if dirHadErr {
				hadErr = true
			}
			targets = append(targets, dirTargets...)
			continue
		}
		if !info.Mode().IsRegular() {
			_, _ = fmt.Fprintf(errW, "hash: %s: not a regular file\n", arg)
			hadErr = true
			continue
		}
		targets = append(targets, hashInputTarget{
			displayPath: filepath.ToSlash(arg),
			fsPath:      arg,
		})
	}

	return targets, hadErr, nil
}

func walkHashDirectory(root string, followSymlinks bool, opts *cli.GlobalOptions, errW io.Writer) ([]hashInputTarget, bool) {
	var collected []hashInputTarget
	hadErr := false

	rootCanon, _ := canonicalizePath(root)
	var initialAncestors []string
	if rootCanon != "" {
		initialAncestors = []string{rootCanon}
	}

	var walk func(currDir string, ancestors []string)
	walk = func(currDir string, ancestors []string) {
		entries, err := os.ReadDir(currDir)
		if err != nil {
			_, _ = fmt.Fprintf(errW, "hash: %s: %v\n", currDir, err)
			hadErr = true
			return
		}
		sort.Slice(entries, func(i, j int) bool {
			return entries[i].Name() < entries[j].Name()
		})

		for _, entry := range entries {
			fullPath := filepath.Join(currDir, entry.Name())
			isSymlink := entry.Type()&fs.ModeSymlink != 0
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
					_, _ = fmt.Fprintf(errW, "hash: %s: %v\n", fullPath, stErr)
					hadErr = true
					continue
				}
				info = st
			}

			if info.IsDir() {
				if dirCanon, cErr := canonicalizePath(fullPath); cErr == nil && dirCanon != "" {
					if containsCanonPath(ancestors, dirCanon) {
						if !opts.Quiet {
							_, _ = fmt.Fprintf(errW, "warning: skipping symlink directory cycle at %s\n", fullPath)
						}
						continue
					}
					nextAncestors := append(ancestors[:len(ancestors):len(ancestors)], dirCanon)
					walk(fullPath, nextAncestors)
					continue
				}
				walk(fullPath, ancestors)
				continue
			}

			if info.Mode().IsRegular() {
				collected = append(collected, hashInputTarget{
					displayPath: filepath.ToSlash(fullPath),
					fsPath:      fullPath,
				})
			}
		}
	}

	walk(root, initialAncestors)
	sort.Slice(collected, func(i, j int) bool {
		return collected[i].displayPath < collected[j].displayPath
	})
	return collected, hadErr
}

func runHashCompute(cmd *cobra.Command, opts *cli.GlobalOptions, cfg *hashOptions, args []string, algos []string) error {
	targets, hadErr, err := collectHashTargets(cmd, opts, cfg, args)
	if err != nil {
		return err
	}

	outW := cmd.OutOrStdout()
	errW := cmd.ErrOrStderr()
	in := cmd.InOrStdin()
	copyBuf := make([]byte, 64*1024)

	results := make([]HashEntry, 0, len(targets))
	for _, t := range targets {
		digests, n, hErr := computeTargetDigests(t, in, algos, cfg.upper, copyBuf)
		if hErr != nil {
			_, _ = fmt.Fprintf(errW, "hash: %s: %v\n", t.displayPath, hErr)
			hadErr = true
			continue
		}
		entry := HashEntry{
			Path:    t.displayPath,
			Bytes:   n,
			Digests: digests,
		}
		if len(algos) == 1 {
			entry.Algorithm = algos[0]
			entry.Digest = digests[algos[0]]
		}
		results = append(results, entry)
	}

	if opts.JSON {
		if err := cli.WriteJSON(outW, HashReport{
			Algorithms: algos,
			Results:    results,
		}); err != nil {
			return err
		}
		if hadErr {
			return cli.NewExitErrorf(cli.ExitError, "one or more paths failed during hashing")
		}
		return nil
	}

	if len(algos) == 1 {
		algo := algos[0]
		if cfg.short && len(results) == 1 && len(targets) == 1 {
			if _, err := fmt.Fprintf(outW, "%s\n", results[0].Digests[algo]); err != nil {
				return err
			}
		} else {
			for _, r := range results {
				if _, err := fmt.Fprintf(outW, "%s  %s\n", r.Digests[algo], r.Path); err != nil {
					return err
				}
			}
		}
	} else {
		if cfg.short && len(results) == 1 && len(targets) == 1 {
			tbl := cli.NewTable()
			for _, a := range algos {
				tbl.AddRow(a, results[0].Digests[a])
			}
			if err := tbl.Render(outW); err != nil {
				return err
			}
		} else if len(results) > 0 {
			tbl := cli.NewTable("ALGO", "DIGEST", "PATH")
			for _, r := range results {
				for _, a := range algos {
					tbl.AddRow(a, r.Digests[a], r.Path)
				}
			}
			if err := tbl.Render(outW); err != nil {
				return err
			}
		}
	}

	if hadErr {
		return cli.NewExitErrorf(cli.ExitError, "one or more paths failed during hashing")
	}
	return nil
}

func runHashExpect(cmd *cobra.Command, opts *cli.GlobalOptions, cfg *hashOptions, args []string, algos []string, algoForced bool) error {
	if len(args) > 1 {
		return cli.NewExitErrorf(cli.ExitUsage, "--expect accepts at most one target file or '-'")
	}
	if algoForced && len(algos) > 1 {
		return cli.NewExitErrorf(cli.ExitUsage, "--expect requires a single algorithm")
	}

	prefixAlgo, expectedHex, err := normalizeExpectedDigest(cfg.expect)
	if err != nil {
		return err
	}

	algo := algos[0]
	if !algoForced {
		if prefixAlgo != "" {
			algo = prefixAlgo
		} else if detected := detectAlgoByHexLength(len(expectedHex)); detected != "" && detected != "crc32" {
			// Auto-detect 32/40/64/128-char hex digests when -a wasn't forced;
			// keep short 8-char dummy values like "deadbeef" against default sha256 unless crc32: or -a crc32 was given.
			algo = detected
		}
	}

	var target hashInputTarget
	in := cmd.InOrStdin()
	if len(args) == 0 || args[0] == "-" {
		if len(args) == 0 && (in == nil || cli.IsTerminalInput(in)) {
			return cli.NewExitErrorf(cli.ExitUsage, "missing input for --expect: provide a file path or pipe data via stdin")
		}
		target = hashInputTarget{displayPath: "-", isStdin: true}
	} else {
		target = hashInputTarget{
			displayPath: filepath.ToSlash(args[0]),
			fsPath:      args[0],
		}
	}

	outW := cmd.OutOrStdout()
	copyBuf := make([]byte, 64*1024)
	digests, _, hErr := computeTargetDigests(target, in, []string{algo}, cfg.upper, copyBuf)
	if hErr != nil {
		item := HashCheckItem{
			Path:      target.displayPath,
			Algorithm: algo,
			Expected:  formatDigestCase(expectedHex, cfg.upper),
			Status:    "MISSING",
			OK:        false,
			Error:     hErr.Error(),
		}
		if opts.JSON {
			_ = cli.WriteJSON(outW, HashCheckReport{
				OK:      false,
				Total:   1,
				Passed:  0,
				Failed:  1,
				Results: []HashCheckItem{item},
			})
		} else if !opts.Quiet {
			_, _ = fmt.Fprintf(outW, "%s: FAILED\n", target.displayPath)
		}
		return cli.NewExitErrorf(cli.ExitError, "verify %s: %v", target.displayPath, hErr)
	}

	actual := digests[algo]
	formattedExpected := formatDigestCase(expectedHex, cfg.upper)
	matched := strings.EqualFold(actual, expectedHex)

	status := "OK"
	if !matched {
		status = "FAILED"
	}
	item := HashCheckItem{
		Path:      target.displayPath,
		Algorithm: algo,
		Expected:  formattedExpected,
		Actual:    actual,
		Status:    status,
		OK:        matched,
	}

	if opts.JSON {
		passed, failed := 0, 1
		if matched {
			passed, failed = 1, 0
		}
		if err := cli.WriteJSON(outW, HashCheckReport{
			OK:      matched,
			Total:   1,
			Passed:  passed,
			Failed:  failed,
			Results: []HashCheckItem{item},
		}); err != nil {
			return err
		}
	} else if !opts.Quiet || !matched {
		if _, err := fmt.Fprintf(outW, "%s: %s\n", target.displayPath, status); err != nil {
			return err
		}
	}

	if !matched {
		return cli.NewExitErrorf(cli.ExitError, "checksum mismatch for %s (expected %s, got %s)", target.displayPath, formattedExpected, actual)
	}
	return nil
}

func normalizeExpectedDigest(raw string) (prefixAlgo string, cleanHex string, err error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", "", cli.NewExitErrorf(cli.ExitUsage, "--expect requires a non-empty hex digest")
	}

	if idx := strings.IndexByte(s, ':'); idx > 0 {
		maybeAlgo := canonicalAlgoName(s[:idx])
		if maybeAlgo == "" {
			return "", "", cli.NewExitErrorf(cli.ExitUsage, "unsupported algorithm prefix %q in --expect", s[:idx])
		}
		prefixAlgo = maybeAlgo
		s = strings.TrimSpace(s[idx+1:])
	}

	if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X") {
		s = s[2:]
	}

	if !isHexString(s) {
		return "", "", cli.NewExitErrorf(cli.ExitUsage, "invalid --expect hex digest %q", raw)
	}
	return prefixAlgo, s, nil
}

type parsedSumLine struct {
	lineNum  int
	algoHint string
	hexSum   string
	filePath string
}

func runHashCheck(cmd *cobra.Command, opts *cli.GlobalOptions, cfg *hashOptions, forcedAlgo string) error {
	var sumReader io.Reader
	if cfg.checkFile == "-" {
		in := cmd.InOrStdin()
		if in == nil || cli.IsTerminalInput(in) {
			return cli.NewExitErrorf(cli.ExitUsage, "missing stdin stream for -c -")
		}
		sumReader = in
	} else {
		f, err := os.Open(cfg.checkFile)
		if err != nil {
			return cli.NewExitErrorf(cli.ExitError, "open checksum file %q: %v", cfg.checkFile, err)
		}
		defer func() { _ = f.Close() }()
		sumReader = f
	}

	entries, malformedCount, err := parseChecksumStream(sumReader)
	if err != nil {
		return cli.NewExitErrorf(cli.ExitError, "read checksum file %q: %v", cfg.checkFile, err)
	}
	if len(entries) == 0 {
		return cli.NewExitErrorf(cli.ExitError, "%s: no properly formatted checksum lines found", cfg.checkFile)
	}

	outW := cmd.OutOrStdout()
	errW := cmd.ErrOrStderr()
	if malformedCount > 0 && !opts.Quiet {
		_, _ = fmt.Fprintf(errW, "warning: %d line(s) in %s are improperly formatted\n", malformedCount, cfg.checkFile)
	}

	report := HashCheckReport{
		OK:      true,
		Total:   len(entries),
		Results: make([]HashCheckItem, 0, len(entries)),
	}
	copyBuf := make([]byte, 64*1024)

	for _, e := range entries {
		algo := forcedAlgo
		if algo == "" {
			if e.algoHint != "" {
				algo = e.algoHint
			} else {
				algo = detectAlgoByHexLength(len(e.hexSum))
			}
		}

		expectedFmt := formatDigestCase(e.hexSum, cfg.upper)

		if algo == "" || algoHexLength(algo) != len(e.hexSum) || (forcedAlgo != "" && e.algoHint != "" && e.algoHint != forcedAlgo) {
			report.OK = false
			report.Failed++
			errMsg := fmt.Sprintf("digest length %d does not match algorithm %s", len(e.hexSum), nonEmptyOr(algo, "unknown"))
			report.Results = append(report.Results, HashCheckItem{
				Path:      e.filePath,
				Algorithm: nonEmptyOr(algo, "unknown"),
				Expected:  expectedFmt,
				Status:    "INVALID",
				OK:        false,
				Error:     errMsg,
			})
			if !opts.JSON {
				_, _ = fmt.Fprintf(outW, "%s: FAILED\n", e.filePath)
				if !opts.Quiet {
					_, _ = fmt.Fprintf(errW, "hash: %s: %s\n", e.filePath, errMsg)
				}
			}
			continue
		}

		var digests map[string]string
		var hErr error
		if e.filePath == "-" && cfg.checkFile != "-" {
			digests, _, hErr = computeTargetDigests(hashInputTarget{displayPath: "-", isStdin: true}, cmd.InOrStdin(), []string{algo}, cfg.upper, copyBuf)
		} else {
			digests, _, hErr = computeTargetDigests(hashInputTarget{displayPath: e.filePath, fsPath: filepath.FromSlash(e.filePath)}, nil, []string{algo}, cfg.upper, copyBuf)
		}

		if hErr != nil {
			report.OK = false
			report.Failed++
			report.Results = append(report.Results, HashCheckItem{
				Path:      e.filePath,
				Algorithm: algo,
				Expected:  expectedFmt,
				Status:    "MISSING",
				OK:        false,
				Error:     hErr.Error(),
			})
			if !opts.JSON {
				_, _ = fmt.Fprintf(outW, "%s: FAILED\n", e.filePath)
				if !opts.Quiet {
					_, _ = fmt.Fprintf(errW, "hash: %s: %v\n", e.filePath, hErr)
				}
			}
			continue
		}

		actual := digests[algo]
		matched := strings.EqualFold(actual, e.hexSum)
		status := "OK"
		if matched {
			report.Passed++
		} else {
			status = "FAILED"
			report.OK = false
			report.Failed++
		}

		report.Results = append(report.Results, HashCheckItem{
			Path:      e.filePath,
			Algorithm: algo,
			Expected:  expectedFmt,
			Actual:    actual,
			Status:    status,
			OK:        matched,
		})

		if !opts.JSON && (!opts.Quiet || !matched) {
			if _, err := fmt.Fprintf(outW, "%s: %s\n", e.filePath, status); err != nil {
				return err
			}
		}
	}

	if opts.JSON {
		if err := cli.WriteJSON(outW, report); err != nil {
			return err
		}
	} else if !report.OK && !opts.Quiet {
		_, _ = fmt.Fprintf(errW, "WARNING: %d of %d computed checksum(s) did NOT match\n", report.Failed, report.Total)
	}

	if !report.OK {
		return cli.NewExitErrorf(cli.ExitError, "%d of %d checksum verification(s) failed", report.Failed, report.Total)
	}
	return nil
}

func nonEmptyOr(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

func parseChecksumStream(r io.Reader) ([]parsedSumLine, int, error) {
	rawBytes, err := io.ReadAll(r)
	if err != nil {
		return nil, 0, err
	}
	decodedReader := decodeChecksumText(rawBytes)

	scanner := bufio.NewScanner(decodedReader)
	buf := make([]byte, 0, 64*1024)
	scanner.Buffer(buf, 2*1024*1024)

	var out []parsedSumLine
	malformed := 0
	lineNum := 0

	for scanner.Scan() {
		lineNum++
		line := strings.TrimRight(scanner.Text(), "\r\n")
		if lineNum == 1 {
			line = strings.TrimPrefix(line, "\ufeff")
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		parsed, ok := parseSingleChecksumLine(line)
		if !ok {
			malformed++
			continue
		}
		parsed.lineNum = lineNum
		out = append(out, parsed)
	}
	if err := scanner.Err(); err != nil {
		return nil, malformed, err
	}
	return out, malformed, nil
}

// decodeChecksumText transparently decodes UTF-16LE / UTF-16BE BOM files (e.g. PowerShell '>' output) to UTF-8.
func decodeChecksumText(raw []byte) io.Reader {
	if len(raw) >= 2 && ((raw[0] == 0xFF && raw[1] == 0xFE) || (raw[0] == 0xFE && raw[1] == 0xFF)) {
		le := raw[0] == 0xFF
		body := raw[2:]
		u16 := make([]uint16, len(body)/2)
		for i := 0; i < len(u16); i++ {
			if le {
				u16[i] = binary.LittleEndian.Uint16(body[i*2 : i*2+2])
			} else {
				u16[i] = binary.BigEndian.Uint16(body[i*2 : i*2+2])
			}
		}
		return strings.NewReader(string(utf16.Decode(u16)))
	}
	return bytes.NewReader(raw)
}

func parseSingleChecksumLine(rawLine string) (parsedSumLine, bool) {
	line := rawLine
	escaped := false
	if strings.HasPrefix(line, `\`) {
		escaped = true
		line = line[1:]
	}

	// 1. BSD tagged format: ALGO (filename) = <hex>
	if eqIdx := strings.LastIndex(line, ") = "); eqIdx > 0 {
		openIdx := strings.Index(line[:eqIdx], " (")
		if openIdx > 0 {
			tag := strings.TrimSpace(line[:openIdx])
			algo := canonicalAlgoName(tag)
			filePart := line[openIdx+2 : eqIdx]
			hexPart := strings.TrimSpace(line[eqIdx+4:])
			if algo != "" && filePart != "" && isHexString(hexPart) {
				if escaped {
					filePart = unescapeGNUFilename(filePart)
				}
				return parsedSumLine{
					algoHint: algo,
					hexSum:   hexPart,
					filePath: filePart,
				}, true
			}
		}
	}

	// 2. GNU format: <hex>  <file>, <hex> *<file>, or relaxed <hex> <file> / <hex>\t<file>.
	lineTrimLeft := strings.TrimLeft(line, " \t")
	sepIdx := strings.IndexAny(lineTrimLeft, " \t")
	if sepIdx <= 0 {
		return parsedSumLine{}, false
	}
	hexPart := lineTrimLeft[:sepIdx]
	if !isHexString(hexPart) || detectAlgoByHexLength(len(hexPart)) == "" {
		return parsedSumLine{}, false
	}

	rest := lineTrimLeft[sepIdx:]
	var filePart string
	switch {
	case strings.HasPrefix(rest, "  ") || strings.HasPrefix(rest, " *"):
		filePart = rest[2:]
	case strings.HasPrefix(rest, "\t"):
		filePart = strings.TrimPrefix(rest, "\t")
	default:
		filePart = strings.TrimLeft(rest, " ")
	}
	if filePart == "" {
		return parsedSumLine{}, false
	}
	if escaped {
		filePart = unescapeGNUFilename(filePart)
	}
	return parsedSumLine{
		hexSum:   hexPart,
		filePath: filePart,
	}, true
}

func unescapeGNUFilename(s string) string {
	var sb strings.Builder
	sb.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			switch s[i] {
			case 'n':
				sb.WriteByte('\n')
			case 'r':
				sb.WriteByte('\r')
			case '\\':
				sb.WriteByte('\\')
			default:
				sb.WriteByte('\\')
				sb.WriteByte(s[i])
			}
			continue
		}
		sb.WriteByte(s[i])
	}
	return sb.String()
}
