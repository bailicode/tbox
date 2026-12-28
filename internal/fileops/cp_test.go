package fileops

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bailicode/saber/internal/cli"
)

func execRoot(t *testing.T, stdin string, args ...string) (string, string, int, error) {
	t.Helper()
	root := cli.NewRootCmd()
	var outBuf, errBuf bytes.Buffer
	root.SetOut(&outBuf)
	root.SetErr(&errBuf)
	if stdin != "" {
		root.SetIn(strings.NewReader(stdin))
	} else {
		root.SetIn(strings.NewReader(""))
	}
	root.SetArgs(args)
	err := root.Execute()
	return outBuf.String(), errBuf.String(), cli.ExitCode(err), err
}

func writeTestFile(t *testing.T, path, content string, modTime time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll(%s): %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile(%s): %v", path, err)
	}
	if !modTime.IsZero() {
		if err := os.Chtimes(path, modTime, modTime); err != nil {
			t.Fatalf("Chtimes(%s): %v", path, err)
		}
	}
}

func TestCpHierarchyFiltersAndFlags(t *testing.T) {
	tmp := t.TempDir()
	src := filepath.Join(tmp, "src")
	dst := filepath.Join(tmp, "dst")

	oldTime := time.Date(2025, 6, 15, 10, 0, 0, 0, time.Local)
	midTime := time.Date(2026, 3, 10, 12, 30, 0, 0, time.Local)
	newTime := time.Now().Add(-2 * time.Hour).Truncate(time.Second)

	writeTestFile(t, filepath.Join(src, "root.mp3"), strings.Repeat("A", 2048), midTime)
	writeTestFile(t, filepath.Join(src, "sub", "deep", "clip.mp4"), strings.Repeat("B", 4096), newTime)
	writeTestFile(t, filepath.Join(src, "sub", "tiny.mp3"), "tiny", midTime)
	writeTestFile(t, filepath.Join(src, "sub", "old.mp3"), strings.Repeat("C", 2048), oldTime)
	writeTestFile(t, filepath.Join(src, "notes.txt"), strings.Repeat("D", 2048), newTime)

	// Filter by --ext .mp3,.mp4, --min-size 1KB, --after 2026-01-01, using --src and legacy hidden --desc.
	stdout, stderr, code, err := execRoot(t, "",
		"cp", "--src", src, "--desc", dst,
		"--ext", ".mp3,mp4",
		"--min-size", "1KB",
		"--max-size", "10KB",
		"--after", "2026-01-01",
		"--json",
	)
	if code != cli.ExitOK || err != nil {
		t.Fatalf("cp failed (code=%d): %v\nstderr: %s", code, err, stderr)
	}

	var summary CpSummary
	if uErr := json.Unmarshal([]byte(stdout), &summary); uErr != nil {
		t.Fatalf("invalid cp JSON %q: %v", stdout, uErr)
	}
	if summary.MatchedFiles != 2 || summary.CopiedFiles != 2 || summary.TotalBytes != 6144 {
		t.Fatalf("unexpected cp summary: %+v", summary)
	}

	// Verify directory hierarchy and ModTime preservation.
	gotRoot, rErr := os.ReadFile(filepath.Join(dst, "root.mp3"))
	if rErr != nil || len(gotRoot) != 2048 {
		t.Fatalf("missing or wrong dst/root.mp3: %v (len=%d)", rErr, len(gotRoot))
	}
	gotClipPath := filepath.Join(dst, "sub", "deep", "clip.mp4")
	stClip, sErr := os.Stat(gotClipPath)
	if sErr != nil || stClip.Size() != 4096 {
		t.Fatalf("missing or wrong dst/sub/deep/clip.mp4: %v", sErr)
	}
	if diff := stClip.ModTime().Sub(newTime); diff < -2*time.Second || diff > 2*time.Second {
		t.Fatalf("ModTime not preserved: got %v, want ~%v", stClip.ModTime(), newTime)
	}

	// Ensure excluded files were not copied.
	for _, excluded := range []string{
		filepath.Join(dst, "sub", "tiny.mp3"),
		filepath.Join(dst, "sub", "old.mp3"),
		filepath.Join(dst, "notes.txt"),
	} {
		if _, err := os.Stat(excluded); !os.IsNotExist(err) {
			t.Fatalf("excluded file unexpectedly copied: %s", excluded)
		}
	}
}

func TestCpRegexGlobDurationFilters(t *testing.T) {
	tmp := t.TempDir()
	src := filepath.Join(tmp, "src")
	dst := filepath.Join(tmp, "dst")

	recent := time.Now().Add(-1 * time.Hour)
	stale := time.Now().Add(-72 * time.Hour)

	writeTestFile(t, filepath.Join(src, "logs", "2026", "app-01.log"), "recent-1", recent)
	writeTestFile(t, filepath.Join(src, "logs", "2026", "app-02.log"), "stale-2", stale)
	writeTestFile(t, filepath.Join(src, "logs", "2026", "debug.txt"), "recent-txt", recent)

	stdout, _, code, _ := execRoot(t, "",
		"cp", src, dst,
		"--reg", `^logs/2026/app-\d+\.log$`,
		"--glob", "**/*.log",
		"--after", "24h",
	)
	if code != cli.ExitOK {
		t.Fatalf("cp regex/glob/after failed (code=%d): %s", code, stdout)
	}
	if _, err := os.Stat(filepath.Join(dst, "logs", "2026", "app-01.log")); err != nil {
		t.Fatalf("expected app-01.log copied: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dst, "logs", "2026", "app-02.log")); !os.IsNotExist(err) {
		t.Fatal("stale app-02.log should have been filtered out by --after 24h")
	}

	// Test --before duration filter + glob character class [0-9]
	dstBefore := filepath.Join(tmp, "dst-before")
	_, _, code, _ = execRoot(t, "", "cp", src, dstBefore, "--glob", "app-0[1-9].log", "--before", "24h")
	if code != cli.ExitOK {
		t.Fatalf("cp --before 24h failed (code=%d)", code)
	}
	if _, err := os.Stat(filepath.Join(dstBefore, "logs", "2026", "app-02.log")); err != nil {
		t.Fatalf("expected stale app-02.log copied by --before 24h: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dstBefore, "logs", "2026", "app-01.log")); !os.IsNotExist(err) {
		t.Fatal("recent app-01.log should have been excluded by --before 24h")
	}

	// Single-file copy mode + same-file conflict detection
	singleSrc := filepath.Join(src, "logs", "2026", "app-01.log")
	singleDst := filepath.Join(tmp, "single-copied.log")
	_, _, code, _ = execRoot(t, "", "cp", singleSrc, singleDst)
	if code != cli.ExitOK {
		t.Fatalf("single-file cp failed (code=%d)", code)
	}
	if b, err := os.ReadFile(singleDst); err != nil || string(b) != "recent-1" {
		t.Fatalf("single-file cp content mismatch: %v", err)
	}
	_, _, code, _ = execRoot(t, "", "cp", singleSrc, singleSrc)
	if code != cli.ExitConflict {
		t.Fatalf("single-file self-copy code=%d, want ExitConflict (%d)", code, cli.ExitConflict)
	}
}

func TestCpFlatAndConflictPolicies(t *testing.T) {
	tmp := t.TempDir()
	src := filepath.Join(tmp, "src")
	writeTestFile(t, filepath.Join(src, "a", "report.txt"), "from-a", time.Time{})
	writeTestFile(t, filepath.Join(src, "b", "report.txt"), "from-b", time.Time{})
	writeTestFile(t, filepath.Join(src, "c", ".env"), "env-c", time.Time{})
	writeTestFile(t, filepath.Join(src, "d", ".env"), "env-d", time.Time{})

	// 1. Default --on-conflict rename with --flat
	dstRename := filepath.Join(tmp, "dst-rename")
	writeTestFile(t, filepath.Join(dstRename, "report.txt"), "preexisting", time.Time{})

	_, _, code, err := execRoot(t, "", "cp", src, dstRename, "--flat")
	if code != cli.ExitOK || err != nil {
		t.Fatalf("cp --flat rename failed: %v", err)
	}
	checkContent := func(p, want string) {
		t.Helper()
		b, rErr := os.ReadFile(p)
		if rErr != nil {
			t.Fatalf("ReadFile(%s): %v", p, rErr)
		}
		if string(b) != want {
			t.Fatalf("%s = %q, want %q", p, string(b), want)
		}
	}
	checkContent(filepath.Join(dstRename, "report.txt"), "preexisting")
	checkContent(filepath.Join(dstRename, "report (1).txt"), "from-a")
	checkContent(filepath.Join(dstRename, "report (2).txt"), "from-b")
	checkContent(filepath.Join(dstRename, ".env"), "env-c")
	checkContent(filepath.Join(dstRename, ".env (1)"), "env-d")

	// 2. --on-conflict skip
	dstSkip := filepath.Join(tmp, "dst-skip")
	writeTestFile(t, filepath.Join(dstSkip, "report.txt"), "keep-me", time.Time{})
	stdoutSkip, _, code, _ := execRoot(t, "", "cp", src, dstSkip, "--flat", "--on-conflict", "skip", "--json")
	if code != cli.ExitOK {
		t.Fatalf("cp skip failed (code=%d)", code)
	}
	checkContent(filepath.Join(dstSkip, "report.txt"), "keep-me")
	var skipSummary CpSummary
	_ = json.Unmarshal([]byte(stdoutSkip), &skipSummary)
	if skipSummary.SkippedFiles != 3 { // both report.txt files + second .env
		t.Fatalf("expected 3 skipped files, got %+v", skipSummary)
	}

	// 3. --on-conflict overwrite
	dstOverwrite := filepath.Join(tmp, "dst-overwrite")
	writeTestFile(t, filepath.Join(dstOverwrite, "report.txt"), "old", time.Time{})
	_, _, code, _ = execRoot(t, "", "cp", filepath.Join(src, "a"), dstOverwrite, "--on-conflict", "overwrite")
	if code != cli.ExitOK {
		t.Fatalf("cp overwrite failed (code=%d)", code)
	}
	checkContent(filepath.Join(dstOverwrite, "report.txt"), "from-a")
}

func TestCpSelfRecursionAndNestedDst(t *testing.T) {
	tmp := t.TempDir()
	src := filepath.Join(tmp, "workspace")
	writeTestFile(t, filepath.Join(src, "main.go"), "package main", time.Time{})
	writeTestFile(t, filepath.Join(src, "pkg", "util.go"), "package pkg", time.Time{})

	// 1. dst == src MUST fail with ExitConflict (3)
	_, _, code, _ := execRoot(t, "", "cp", src, src)
	if code != cli.ExitConflict {
		t.Fatalf("cp src src: exit code = %d, want ExitConflict (%d)", code, cli.ExitConflict)
	}

	// 2. dst nested inside src MUST exclude dst subtree and never infinite-loop, even across repeated runs!
	nestedDst := filepath.Join(src, "backup", "snapshot")
	for run := 1; run <= 2; run++ {
		stdout, _, code, err := execRoot(t, "", "cp", src, nestedDst, "--on-conflict", "overwrite", "--json")
		if code != cli.ExitOK || err != nil {
			t.Fatalf("nested cp run %d failed (code=%d): %v", run, code, err)
		}
		var sum CpSummary
		_ = json.Unmarshal([]byte(stdout), &sum)
		if !sum.ExcludedNested || sum.MatchedFiles != 2 || sum.CopiedFiles != 2 {
			t.Fatalf("nested cp run %d unexpected summary: %+v", run, sum)
		}
	}
	// Ensure backup/snapshot/backup was NEVER created!
	if _, err := os.Stat(filepath.Join(nestedDst, "backup")); !os.IsNotExist(err) {
		t.Fatal("nested destination copied its own backup subtree!")
	}
}

func TestCpDryRunAndSymlinkSafety(t *testing.T) {
	tmp := t.TempDir()
	src := filepath.Join(tmp, "src")
	dst := filepath.Join(tmp, "dry-dst")
	writeTestFile(t, filepath.Join(src, "alpha.txt"), "12345", time.Time{})
	writeTestFile(t, filepath.Join(src, "sub", "alpha.txt"), "67890", time.Time{})

	// Dry run must NOT create dst directory or write any files.
	stdout, _, code, err := execRoot(t, "", "cp", src, dst, "--flat", "--dry-run")
	if code != cli.ExitOK || err != nil {
		t.Fatalf("cp --dry-run failed: %v", err)
	}
	if _, statErr := os.Stat(dst); !os.IsNotExist(statErr) {
		t.Fatalf("--dry-run touched disk at %s", dst)
	}
	if !strings.Contains(stdout, "alpha (1).txt") || !strings.Contains(stdout, "10 B") {
		t.Fatalf("--dry-run output missing planned rename or total bytes:\n%s", stdout)
	}

	// Optional symlink test (skipped cleanly if OS denies symlink privilege on Windows without Developer Mode).
	outside := filepath.Join(tmp, "outside.txt")
	writeTestFile(t, outside, "secret-link", time.Time{})
	linkPath := filepath.Join(src, "linked.txt")
	if symErr := os.Symlink(outside, linkPath); symErr == nil {
		realDst := filepath.Join(tmp, "real-dst")
		_, _, code, _ = execRoot(t, "", "cp", src, realDst)
		if code != cli.ExitOK {
			t.Fatalf("cp skipping symlinks failed (code=%d)", code)
		}
		if _, err := os.Stat(filepath.Join(realDst, "linked.txt")); !os.IsNotExist(err) {
			t.Fatal("symlink was copied without --follow-symlinks")
		}

		followDst := filepath.Join(tmp, "follow-dst")
		_, _, code, _ = execRoot(t, "", "cp", src, followDst, "--follow-symlinks")
		if code != cli.ExitOK {
			t.Fatalf("cp --follow-symlinks failed (code=%d)", code)
		}
		if b, err := os.ReadFile(filepath.Join(followDst, "linked.txt")); err != nil || string(b) != "secret-link" {
			t.Fatalf("expected symlink target copied with --follow-symlinks: %v", err)
		}
	}
}

func TestCpUsageErrorsAndConcurrentRootIsolation(t *testing.T) {
	badCases := [][]string{
		{"cp"},
		{"cp", "only-one"},
		{"cp", "a", "b", "--src", "c"},
		{"cp", "--src", "a", "--dst", "b", "--desc", "c"},
		{"cp", "a", "b", "--on-conflict", "bogus"},
		{"cp", "a", "b", "--reg", "[unclosed"},
		{"cp", "a", "b", "--glob", "[unclosed"},
		{"cp", "a", "b", "--min-size", "invalid"},
		{"cp", "a", "b", "--min-size", "10MB", "--max-size", "1MB"},
		{"cp", "a", "b", "--after", "-24h"},
		{"cp", "a", "b", "--after", "2026-05-01", "--before", "2026-01-01"},
	}
	for _, args := range badCases {
		_, _, code, _ := execRoot(t, "", args...)
		if code != cli.ExitUsage {
			t.Fatalf("args %v: exit code = %d, want ExitUsage (%d)", args, code, cli.ExitUsage)
		}
	}

	// Verify zero global flag mutation across concurrent cli.NewRootCmd() executions.
	tmp := t.TempDir()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		idx := i
		go func() {
			defer wg.Done()
			s := filepath.Join(tmp, "s", string(rune('a'+idx)))
			d := filepath.Join(tmp, "d", string(rune('a'+idx)))
			_ = os.MkdirAll(s, 0o755)
			_ = os.WriteFile(filepath.Join(s, "f.txt"), []byte("ok"), 0o644)
			root := cli.NewRootCmd()
			root.SetOut(&bytes.Buffer{})
			root.SetErr(&bytes.Buffer{})
			if idx%2 == 0 {
				root.SetArgs([]string{"cp", s, d, "--dry-run"})
			} else {
				root.SetArgs([]string{"cp", s, d, "--flat", "--json"})
			}
			if err := root.Execute(); err != nil {
				t.Errorf("concurrent cp %d failed: %v", idx, err)
			}
		}()
	}
	wg.Wait()
}
