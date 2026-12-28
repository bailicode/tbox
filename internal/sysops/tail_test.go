package sysops

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bailicode/saber/internal/cli"
)

type countingReaderAt struct {
	data  []byte
	reads atomic.Int64
}

func (c *countingReaderAt) ReadAt(p []byte, off int64) (int, error) {
	c.reads.Add(1)
	return bytes.NewReader(c.data).ReadAt(p, off)
}

func TestReadLastLinesChunkedAllChunkBoundaries(t *testing.T) {
	cases := []struct {
		name  string
		input string
		n     int
		want  []string
	}{
		{name: "empty file", input: "", n: 5, want: []string{}},
		{name: "zero requested", input: "a\nb\n", n: 0, want: []string{}},
		{name: "single newline", input: "\n", n: 5, want: []string{""}},
		{name: "LF with trailing newline", input: "l1\nl2\nl3\nl4\n", n: 2, want: []string{"l3", "l4"}},
		{name: "LF without trailing newline", input: "l1\nl2\nl3\nl4", n: 3, want: []string{"l2", "l3", "l4"}},
		{name: "CRLF Windows newlines", input: "alpha\r\nbeta\r\ngamma\r\ndelta\r\n", n: 3, want: []string{"beta", "gamma", "delta"}},
		{name: "more lines requested than exist", input: "only1\nonly2\n", n: 20, want: []string{"only1", "only2"}},
		{name: "long line spanning many small chunks", input: "header\n" + strings.Repeat("Z", 95) + "\ntrailer\n", n: 2, want: []string{strings.Repeat("Z", 95), "trailer"}},
	}

	chunkSizes := []int64{1, 2, 3, 5, 7, 16, 64, 4096}
	for _, tc := range cases {
		for _, cs := range chunkSizes {
			r := strings.NewReader(tc.input)
			got, err := readLastLinesChunked(r, int64(len(tc.input)), tc.n, cs, nil)
			if err != nil {
				t.Fatalf("%s (chunk=%d): unexpected error: %v", tc.name, cs, err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("%s (chunk=%d): got %#v, want %#v", tc.name, cs, got, tc.want)
			}
		}
	}

	// Verify O(chunk) seek efficiency: reading last 10 lines of a ~2MB buffer uses only 1 chunk read!
	var big bytes.Buffer
	for i := 1; i <= 50000; i++ {
		fmt.Fprintf(&big, "2026-12-27T10:00:00Z INFO event=%05d payload=abcdefghijklmnop\n", i)
	}
	cr := &countingReaderAt{data: big.Bytes()}
	got, err := readLastLinesChunked(cr, int64(len(cr.data)), 10, 32*1024, nil)
	if err != nil {
		t.Fatalf("readLastLinesChunked(2MB): %v", err)
	}
	if len(got) != 10 || !strings.Contains(got[9], "event=50000") || !strings.Contains(got[0], "event=49991") {
		t.Fatalf("unexpected last 10 lines: first=%q last=%q", got[0], got[len(got)-1])
	}
	if reads := cr.reads.Load(); reads != 1 {
		t.Fatalf("expected O(chunk) 1 ReadAt call for 10 lines, got %d", reads)
	}
}

func TestTailGrepExcludeIgnoreCaseAndJSON(t *testing.T) {
	dir := t.TempDir()
	logFile := filepath.Join(dir, "service.log")
	content := strings.Join([]string{
		"10:00:01 INFO startup complete",
		"10:00:02 error connection reset by peer",
		"10:00:03 ERROR healthcheck probe noisy",
		"10:00:04 WARN disk at 86%",
		"10:00:05 ERROR database timeout",
		"10:00:06 DEBUG heartbeat ok",
	}, "\n") + "\n"
	if err := os.WriteFile(logFile, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	root := cli.NewRootCmd()
	var outBuf bytes.Buffer
	root.SetOut(&outBuf)
	root.SetErr(&bytes.Buffer{})
	root.SetArgs([]string{"tail", logFile, "-n", "10", "--grep", "error|warn", "-i", "-v", "healthcheck", "--json"})
	if err := root.Execute(); err != nil {
		t.Fatalf("saber tail --grep -v -i --json failed: %v", err)
	}

	var rep TailReport
	if err := json.Unmarshal(outBuf.Bytes(), &rep); err != nil {
		t.Fatalf("unmarshal tail json: %v\n%s", err, outBuf.String())
	}
	want := []string{
		"10:00:02 error connection reset by peer",
		"10:00:04 WARN disk at 86%",
		"10:00:05 ERROR database timeout",
	}
	if !reflect.DeepEqual(rep.Lines, want) {
		t.Fatalf("filtered tail lines = %#v, want %#v", rep.Lines, want)
	}

	// Bad regex -> ExitUsage (2)
	for _, bad := range [][]string{
		{"tail", logFile, "--grep", "[invalid"},
		{"tail", logFile, "-v", "(unclosed"},
		{"tail", logFile, "-n", "-1"},
		{"tail", logFile, "--poll", "0s"},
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

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.String()
}

func waitForSubstring(t *testing.T, sb *syncBuffer, want string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if strings.Contains(sb.String(), want) {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %q in tail output; current output:\n%s", want, sb.String())
}

func TestTailFollowAppendTruncationAndRotation(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "app.log")
	initial := "boot-line-1\nboot-line-2\n"
	if err := os.WriteFile(logPath, []byte(initial), 0o644); err != nil {
		t.Fatalf("WriteFile initial: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	out := &syncBuffer{}
	root := cli.NewRootCmd()
	root.SetOut(out)
	root.SetErr(&syncBuffer{})
	root.SetArgs([]string{"tail", logPath, "-n", "1", "-f", "--poll", "20ms", "--grep", "line"})

	doneCh := make(chan error, 1)
	go func() {
		doneCh <- root.ExecuteContext(ctx)
	}()

	// 1. Initial tail -n 1 emits boot-line-2 (and NOT boot-line-1)
	waitForSubstring(t, out, "boot-line-2", 3*time.Second)
	if strings.Contains(out.String(), "boot-line-1") {
		t.Fatalf("unexpected boot-line-1 with -n 1:\n%s", out.String())
	}

	// 2. Append new line (plus one non-matching line filtered out by --grep)
	wf, err := os.OpenFile(logPath, os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatalf("OpenFile append: %v", err)
	}
	_, _ = wf.WriteString("ignored-noise\nappended-line-3\n")
	_ = wf.Close()
	waitForSubstring(t, out, "appended-line-3", 3*time.Second)

	// 3. Truncate file (size < offset -> seek 0) and write shorter content
	if err := os.Truncate(logPath, 0); err != nil {
		t.Fatalf("Truncate: %v", err)
	}
	if err := os.WriteFile(logPath, []byte("truncated-line-4\n"), 0o644); err != nil {
		t.Fatalf("WriteFile after truncate: %v", err)
	}
	waitForSubstring(t, out, "truncated-line-4", 3*time.Second)

	// 4. Rotate file (rename app.log -> app.log.1 and create fresh app.log)
	rotatedPath := logPath + ".1"
	if err := os.Rename(logPath, rotatedPath); err != nil {
		t.Fatalf("Rename for log rotation failed: %v", err)
	}
	if err := os.WriteFile(logPath, []byte("rotated-line-5\n"), 0o644); err != nil {
		t.Fatalf("WriteFile new rotated log: %v", err)
	}
	waitForSubstring(t, out, "rotated-line-5", 3*time.Second)

	// 5. Stop via context cancellation
	cancel()
	select {
	case err := <-doneCh:
		if err != nil {
			t.Fatalf("tail -f returned unexpected error on cancel: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("tail -f did not stop promptly on context cancel")
	}

	if strings.Contains(out.String(), "ignored-noise") {
		t.Fatalf("--grep failed to exclude ignored-noise:\n%s", out.String())
	}

	// 6. Test --max-time with --json
	maxRoot := cli.NewRootCmd()
	var jsonOut bytes.Buffer
	maxRoot.SetOut(&jsonOut)
	maxRoot.SetErr(&bytes.Buffer{})
	maxRoot.SetArgs([]string{"tail", logPath, "-f", "--poll", "20ms", "--max-time", "80ms", "--json"})
	if err := maxRoot.Execute(); err != nil {
		t.Fatalf("tail -f --max-time --json failed: %v", err)
	}
	var rep TailReport
	if err := json.Unmarshal(jsonOut.Bytes(), &rep); err != nil {
		t.Fatalf("unmarshal tail -f --json: %v", err)
	}
	if rep.Count != 1 || rep.Lines[0] != "rotated-line-5" {
		t.Fatalf("unexpected tail -f --max-time report: %+v", rep)
	}
}
