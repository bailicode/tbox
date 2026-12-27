package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

func saveAndResetRegistry(t *testing.T) {
	t.Helper()
	registryMu.Lock()
	saved := make([]registeredEntry, len(registry))
	copy(saved, registry)
	registry = nil
	registryMu.Unlock()

	t.Cleanup(func() {
		registryMu.Lock()
		registry = saved
		registryMu.Unlock()
	})
}

func TestExitCodesAndCodedError(t *testing.T) {
	if ExitOK != 0 || ExitError != 1 || ExitUsage != 2 || ExitConflict != 3 || ExitCanceled != 4 {
		t.Fatalf("unexpected exit code constants: %d %d %d %d %d",
			ExitOK, ExitError, ExitUsage, ExitConflict, ExitCanceled)
	}

	if got := ExitCode(nil); got != ExitOK {
		t.Fatalf("ExitCode(nil) = %d, want %d", got, ExitOK)
	}
	if WithExitCode(ExitConflict, nil) != nil {
		t.Fatal("WithExitCode(code, nil) must return nil")
	}

	var nilCE *CodedError
	if nilCE.Error() != "" {
		t.Fatalf("nil CodedError.Error() = %q, want empty", nilCE.Error())
	}
	if nilCE.Unwrap() != nil {
		t.Fatalf("nil CodedError.Unwrap() = %v, want nil", nilCE.Unwrap())
	}

	sentinel := errors.New("address already in use")
	wrapped := WithExitCode(ExitConflict, sentinel)
	if got := ExitCode(wrapped); got != ExitConflict {
		t.Fatalf("ExitCode(wrapped) = %d, want %d", got, ExitConflict)
	}
	if !errors.Is(wrapped, sentinel) {
		t.Fatal("errors.Is failed through CodedError.Unwrap")
	}
	if wrapped.Error() != sentinel.Error() {
		t.Fatalf("wrapped.Error() = %q, want %q", wrapped.Error(), sentinel.Error())
	}

	formatted := fmt.Errorf("context: %w", NewExitErrorf(ExitCanceled, "aborted by %s", "operator"))
	if got := ExitCode(formatted); got != ExitCanceled {
		t.Fatalf("ExitCode(formatted) = %d, want %d", got, ExitCanceled)
	}
	if !strings.Contains(formatted.Error(), "aborted by operator") {
		t.Fatalf("unexpected formatted error: %q", formatted.Error())
	}

	neg := &CodedError{Code: -5, Err: errors.New("neg")}
	if got := ExitCode(neg); got != ExitError {
		t.Fatalf("ExitCode(neg) = %d, want %d", got, ExitError)
	}

	if got := ExitCode(errors.New("plain failure")); got != ExitError {
		t.Fatalf("ExitCode(plain) = %d, want %d", got, ExitError)
	}
}

func TestCobraErrorMappingAndExecute(t *testing.T) {
	saveAndResetRegistry(t)

	Register(GroupNet, func(_ *GlobalOptions) *cobra.Command {
		return &cobra.Command{
			Use:  "dummy <target>",
			Args: cobra.ExactArgs(1),
			RunE: func(_ *cobra.Command, args []string) error {
				if args[0] == "conflict" {
					return NewExitErrorf(ExitConflict, "resource conflict")
				}
				return nil
			},
		}
	})

	cases := []struct {
		name     string
		args     []string
		wantCode int
	}{
		{name: "unknown command", args: []string{"no-such-cmd"}, wantCode: ExitUsage},
		{name: "unknown flag", args: []string{"version", "--no-such-flag"}, wantCode: ExitUsage},
		{name: "unknown short flag", args: []string{"version", "-z"}, wantCode: ExitUsage},
		{name: "missing required arg", args: []string{"dummy"}, wantCode: ExitUsage},
		{name: "extra arg on NoArgs", args: []string{"version", "extra"}, wantCode: ExitUsage},
		{name: "domain conflict", args: []string{"dummy", "conflict"}, wantCode: ExitConflict},
		{name: "valid dummy", args: []string{"dummy", "ok"}, wantCode: ExitOK},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := NewRootCmd()
			root.SetOut(&bytes.Buffer{})
			root.SetErr(&bytes.Buffer{})
			root.SetArgs(tc.args)
			err := root.Execute()
			if got := ExitCode(err); got != tc.wantCode {
				t.Fatalf("args %v: ExitCode(%v) = %d, want %d", tc.args, err, got, tc.wantCode)
			}
		})
	}

	// Test Execute() end-to-end with os.Args and stderr capture.
	origArgs := os.Args
	origStderr := os.Stderr
	rPipe, wPipe, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	os.Stderr = wPipe
	t.Cleanup(func() {
		os.Args = origArgs
		os.Stderr = origStderr
		_ = rPipe.Close()
	})

	os.Args = []string{"saber", "--unknown-global-flag"}
	code := Execute()
	_ = wPipe.Close()
	os.Stderr = origStderr

	var errOut bytes.Buffer
	_, _ = errOut.ReadFrom(rPipe)
	if code != ExitUsage {
		t.Fatalf("Execute() = %d, want %d", code, ExitUsage)
	}
	if !strings.Contains(errOut.String(), "Error:") {
		t.Fatalf("expected stderr Error: prefix, got %q", errOut.String())
	}
}

func TestGlobalOptionsColorStyleAndDebug(t *testing.T) {
	if IsTerminal(nil) {
		t.Fatal("IsTerminal(nil) must be false")
	}
	if IsTerminal(&bytes.Buffer{}) {
		t.Fatal("IsTerminal(bytes.Buffer) must be false")
	}
	var nilFile *os.File
	if IsTerminal(nilFile) {
		t.Fatal("IsTerminal(typed nil *os.File) must be false")
	}
	if IsTerminalInput(nil) || IsTerminalInput(strings.NewReader("abc")) || IsTerminalInput(nilFile) {
		t.Fatal("IsTerminalInput on non-terminal readers must be false")
	}

	opts := &GlobalOptions{Version: "2.0.0"}
	var buf bytes.Buffer
	if opts.ColorEnabled(&buf) {
		t.Fatal("ColorEnabled on bytes.Buffer must be false")
	}
	if got := opts.Style(&buf, "32", "OK"); got != "OK" {
		t.Fatalf("Style on non-TTY = %q, want %q", got, "OK")
	}

	t.Setenv("NO_COLOR", "1")
	if opts.ColorEnabled(os.Stdout) {
		t.Fatal("ColorEnabled must be false when NO_COLOR is non-empty")
	}

	t.Setenv("NO_COLOR", "")
	t.Setenv("TERM", "dumb")
	if opts.ColorEnabled(os.Stdout) {
		t.Fatal("ColorEnabled must be false when TERM=dumb")
	}

	t.Setenv("TERM", "xterm-256color")
	opts.NoColor = true
	if opts.ColorEnabled(os.Stdout) {
		t.Fatal("ColorEnabled must be false when opts.NoColor is true")
	}

	// Debugf tests
	var dbg bytes.Buffer
	opts.Debug = false
	opts.Debugf(&dbg, "hidden %d", 1)
	if dbg.Len() != 0 {
		t.Fatalf("Debugf wrote output when Debug=false: %q", dbg.String())
	}

	opts.Debug = true
	opts.Debugf(&dbg, "listening on :%d\n", 8080)
	if got := dbg.String(); got != "[debug] listening on :8080\n" {
		t.Fatalf("Debugf output = %q, want %q", got, "[debug] listening on :8080\n")
	}
}

func TestRegistryConcurrencyAndGroups(t *testing.T) {
	saveAndResetRegistry(t)

	if GroupNet != "net" || GroupSys != "sys" || GroupFile != "file" || GroupDev != "dev" {
		t.Fatal("unexpected group ID constants")
	}

	groups := []string{GroupNet, GroupSys, GroupFile, GroupDev}
	var wg sync.WaitGroup
	for i, g := range groups {
		wg.Add(1)
		idx := i
		grp := g
		go func() {
			defer wg.Done()
			cmdName := fmt.Sprintf("cmd-%s-%d", grp, idx)
			Register(grp, func(opts *GlobalOptions) *cobra.Command {
				return &cobra.Command{
					Use: cmdName,
					RunE: func(cmd *cobra.Command, _ []string) error {
						opts.Debugf(cmd.ErrOrStderr(), "ran %s", cmdName)
						_, err := fmt.Fprintf(cmd.OutOrStdout(), "json=%v quiet=%v", opts.JSON, opts.Quiet)
						return err
					},
				}
			})
		}()
	}
	wg.Wait()

	if got := RegisteredEntries(); got != 4 {
		t.Fatalf("RegisteredEntries() = %d, want 4", got)
	}

	root := NewRootCmd()
	var outBuf, errBuf bytes.Buffer
	root.SetOut(&outBuf)
	root.SetErr(&errBuf)
	root.SetArgs([]string{"--json", "-q", "-d", "cmd-net-0"})
	if err := root.Execute(); err != nil {
		t.Fatalf("Execute registered command: %v", err)
	}
	if outBuf.String() != "json=true quiet=true" {
		t.Fatalf("unexpected stdout: %q", outBuf.String())
	}
	if !strings.Contains(errBuf.String(), "[debug] ran cmd-net-0") {
		t.Fatalf("unexpected stderr: %q", errBuf.String())
	}

	// Verify panic on invalid group and nil builder
	assertPanics(t, "invalid group", func() {
		Register("invalid-group", func(_ *GlobalOptions) *cobra.Command { return nil })
	})
	assertPanics(t, "nil builder", func() {
		Register(GroupNet, nil)
	})
}

func assertPanics(t *testing.T, label string, fn func()) {
	t.Helper()
	defer func() {
		if r := recover(); r == nil {
			t.Fatalf("expected panic for %s", label)
		}
	}()
	fn()
}

func TestVersionAndCompletionCommands(t *testing.T) {
	saveAndResetRegistry(t)

	// Text version via full command name
	root := NewRootCmd()
	var textOut bytes.Buffer
	root.SetOut(&textOut)
	root.SetArgs([]string{"version"})
	if err := root.Execute(); err != nil {
		t.Fatalf("saber version failed: %v", err)
	}
	gotText := textOut.String()
	for _, want := range []string{Version, Commit, runtime.GOOS, runtime.GOARCH} {
		if !strings.Contains(gotText, want) {
			t.Fatalf("version text %q missing %q", gotText, want)
		}
	}

	// JSON version via alias "v"
	rootJSON := NewRootCmd()
	var jsonOut bytes.Buffer
	rootJSON.SetOut(&jsonOut)
	rootJSON.SetArgs([]string{"v", "--json"})
	if err := rootJSON.Execute(); err != nil {
		t.Fatalf("saber v --json failed: %v", err)
	}
	var parsed map[string]string
	if err := json.Unmarshal(jsonOut.Bytes(), &parsed); err != nil {
		t.Fatalf("invalid version JSON %q: %v", jsonOut.String(), err)
	}
	if parsed["version"] != Version || parsed["commit"] != Commit ||
		parsed["goos"] != runtime.GOOS || parsed["goarch"] != runtime.GOARCH {
		t.Fatalf("unexpected version JSON payload: %+v", parsed)
	}

	// Built-in completion subcommand must remain enabled
	rootComp := NewRootCmd()
	var compOut bytes.Buffer
	rootComp.SetOut(&compOut)
	rootComp.SetArgs([]string{"completion", "powershell"})
	if err := rootComp.Execute(); err != nil {
		t.Fatalf("saber completion powershell failed: %v", err)
	}
	if compOut.Len() == 0 {
		t.Fatal("completion powershell produced empty output")
	}
}

func TestWriteJSONAndWriteYAML(t *testing.T) {
	sample := struct {
		URL   string   `json:"url" yaml:"url"`
		Items []string `json:"items" yaml:"items"`
	}{
		URL:   "https://bailicode.dev/api?a=1&b=2&tag=<raw>",
		Items: []string{"alpha", "beta"},
	}

	var jBuf bytes.Buffer
	if err := WriteJSON(&jBuf, sample); err != nil {
		t.Fatalf("WriteJSON: %v", err)
	}
	jStr := jBuf.String()
	if strings.Contains(jStr, `\u0026`) || strings.Contains(jStr, `\u003c`) {
		t.Fatalf("WriteJSON escaped HTML characters: %s", jStr)
	}
	if !strings.Contains(jStr, "\n  \"url\": ") {
		t.Fatalf("WriteJSON missing 2-space indent:\n%s", jStr)
	}

	var yBuf bytes.Buffer
	if err := WriteYAML(&yBuf, sample); err != nil {
		t.Fatalf("WriteYAML: %v", err)
	}
	yStr := yBuf.String()
	if !strings.Contains(yStr, "\n  - alpha\n") {
		t.Fatalf("WriteYAML missing 2-space indent:\n%s", yStr)
	}
	var roundTrip struct {
		URL   string   `yaml:"url"`
		Items []string `yaml:"items"`
	}
	if err := yaml.Unmarshal(yBuf.Bytes(), &roundTrip); err != nil {
		t.Fatalf("yaml.Unmarshal: %v", err)
	}
	if roundTrip.URL != sample.URL || len(roundTrip.Items) != 2 {
		t.Fatalf("YAML roundtrip mismatch: %+v", roundTrip)
	}
}

func TestTableCJKAndANSIAlignment(t *testing.T) {
	tbl := NewTable("端口", "状态", "进程名称")
	tbl.AddRow("8080", "\x1b[32mLISTEN\x1b[0m", "node服务")
	tbl.AddRow("5432", "ESTABLISHED", "数据库实例")
	tbl.AddRow("80", "LISTEN", "nginx")

	var buf bytes.Buffer
	if err := tbl.Render(&buf); err != nil {
		t.Fatalf("Table.Render: %v", err)
	}

	out := buf.String()
	for _, noisy := range []string{"|", "+--", "─", "│"} {
		if strings.Contains(out, noisy) {
			t.Fatalf("Table output contains box-drawing noise %q:\n%s", noisy, out)
		}
	}

	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) != 4 {
		t.Fatalf("got %d lines, want 4:\n%s", len(lines), out)
	}

	// Verify no trailing spaces and identical column start display offsets on every line.
	// Col 0 max width: max("端口"=4, "8080"=4, "5432"=4, "80"=2) = 4 -> Col 1 starts at 4 + 2 = 6.
	// Col 1 max width: max("状态"=4, "LISTEN"=6, "ESTABLISHED"=11, "LISTEN"=6) = 11 -> Col 2 starts at 6 + 11 + 2 = 19.
	wantCol2Targets := []string{"进程名称", "node服务", "数据库实例", "nginx"}
	for idx, line := range lines {
		if strings.HasSuffix(line, " ") {
			t.Fatalf("line %d has trailing whitespace: %q", idx, line)
		}
		clean := stripANSI(line)
		target := wantCol2Targets[idx]
		pos := strings.Index(clean, target)
		if pos < 0 {
			t.Fatalf("line %d missing %q: %q", idx, target, clean)
		}
		offset := displayWidth(clean[:pos])
		if offset != 19 {
			t.Fatalf("line %d (%q): col 2 display offset = %d, want 19", idx, clean, offset)
		}
	}
}

func TestFormatBytesAndParseSize(t *testing.T) {
	fmtCases := []struct {
		in   uint64
		want string
	}{
		{0, "0 B"},
		{512, "512 B"},
		{1023, "1023 B"},
		{1024, "1.0 KB"},
		{1536, "1.5 KB"},
		{1048576, "1.0 MB"},
		{1073741824, "1.0 GB"},
		{1099511627776, "1.0 TB"},
	}
	for _, tc := range fmtCases {
		if got := FormatBytes(tc.in); got != tc.want {
			t.Fatalf("FormatBytes(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}

	parseCases := []struct {
		in   string
		want int64
	}{
		{"0", 0},
		{"512", 512},
		{"512B", 512},
		{"512 b", 512},
		{"1k", 1024},
		{"1KB", 1024},
		{"1KiB", 1024},
		{"1.5K", 1536},
		{"2m", 2 << 20},
		{"2MB", 2 << 20},
		{"2MiB", 2 << 20},
		{"3g", 3 << 30},
		{"3GB", 3 << 30},
		{"3gib", 3 << 30},
		{"1t", 1 << 40},
		{"1TB", 1 << 40},
		{"1TiB", 1 << 40},
		{"  0.5 GiB ", 512 << 20},
	}
	for _, tc := range parseCases {
		got, err := ParseSize(tc.in)
		if err != nil {
			t.Fatalf("ParseSize(%q) unexpected error: %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("ParseSize(%q) = %d, want %d", tc.in, got, tc.want)
		}
	}

	badInputs := []string{"", "   ", "-5MB", "abc", "10XB", "1.2.3MB", ".", "+", "99999999TB"}
	for _, bad := range badInputs {
		if got, err := ParseSize(bad); err == nil {
			t.Fatalf("ParseSize(%q) = %d, expected error", bad, got)
		}
	}
}

func TestConfirm(t *testing.T) {
	// forceYes bypasses prompt and input
	var errBuf bytes.Buffer
	ok, err := Confirm(nil, &errBuf, "Kill PID 100?", true)
	if err != nil || !ok {
		t.Fatalf("Confirm(forceYes=true) = (%v, %v), want (true, nil)", ok, err)
	}
	if errBuf.Len() != 0 {
		t.Fatalf("Confirm(forceYes=true) wrote unexpected prompt: %q", errBuf.String())
	}

	// Interactive yes variants
	for _, input := range []string{"y\n", "Y\r\n", "yes\n", " YES ", "y"} {
		errBuf.Reset()
		ok, err := Confirm(strings.NewReader(input), &errBuf, "Delete file?", false)
		if err != nil || !ok {
			t.Fatalf("Confirm(%q) = (%v, %v), want (true, nil)", input, ok, err)
		}
		if !strings.Contains(errBuf.String(), "Delete file?") {
			t.Fatalf("Confirm(%q) missing prompt in errW: %q", input, errBuf.String())
		}
	}

	// Interactive decline variants
	for _, input := range []string{"n\n", "no\n", "\n", "cancel\n"} {
		errBuf.Reset()
		ok, err := Confirm(strings.NewReader(input), &errBuf, "Delete file?", false)
		if err != nil || ok {
			t.Fatalf("Confirm(%q) = (%v, %v), want (false, nil)", input, ok, err)
		}
	}

	// EOF without forceYes -> ExitCanceled
	ok, err = Confirm(strings.NewReader(""), &errBuf, "Delete file?", false)
	if ok || ExitCode(err) != ExitCanceled {
		t.Fatalf("Confirm(EOF) = (%v, %v [code=%d]), want (false, ExitCanceled)", ok, err, ExitCode(err))
	}

	// nil reader without forceYes -> ExitCanceled
	ok, err = Confirm(nil, &errBuf, "Delete file?", false)
	if ok || ExitCode(err) != ExitCanceled {
		t.Fatalf("Confirm(nil) = (%v, %v [code=%d]), want (false, ExitCanceled)", ok, err, ExitCode(err))
	}

	// Non-TTY *os.File (pipe) without forceYes -> ExitCanceled immediately without blocking
	rPipe, wPipe, pipeErr := os.Pipe()
	if pipeErr != nil {
		t.Fatalf("os.Pipe: %v", pipeErr)
	}
	defer func() {
		_ = rPipe.Close()
		_ = wPipe.Close()
	}()
	ok, err = Confirm(rPipe, &errBuf, "Delete file?", false)
	if ok || ExitCode(err) != ExitCanceled {
		t.Fatalf("Confirm(non-TTY pipe) = (%v, %v [code=%d]), want (false, ExitCanceled)", ok, err, ExitCode(err))
	}
}

func TestReadInputArgOrStdin(t *testing.T) {
	// Direct argument takes precedence over stdin
	data, err := ReadInputArgOrStdin([]string{"hello-arg"}, strings.NewReader("ignored"))
	if err != nil || string(data) != "hello-arg" {
		t.Fatalf("ReadInputArgOrStdin(arg) = (%q, %v), want (\"hello-arg\", nil)", string(data), err)
	}

	// "-" reads from stdin
	data, err = ReadInputArgOrStdin([]string{"-"}, strings.NewReader("from-dash"))
	if err != nil || string(data) != "from-dash" {
		t.Fatalf("ReadInputArgOrStdin('-') = (%q, %v), want (\"from-dash\", nil)", string(data), err)
	}

	// Empty args reads from piped/non-TTY reader
	data, err = ReadInputArgOrStdin(nil, strings.NewReader("piped-payload"))
	if err != nil || string(data) != "piped-payload" {
		t.Fatalf("ReadInputArgOrStdin(stdin) = (%q, %v), want (\"piped-payload\", nil)", string(data), err)
	}

	// Nil reader returns ExitUsage
	_, err = ReadInputArgOrStdin(nil, nil)
	if ExitCode(err) != ExitUsage {
		t.Fatalf("ReadInputArgOrStdin(nil, nil) ExitCode = %d, want %d", ExitCode(err), ExitUsage)
	}
}
