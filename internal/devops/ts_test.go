package devops

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/bailicode/saber/internal/cli"
)

func execRoot(t *testing.T, stdin string, hasStdin bool, args ...string) (string, string, int, error) {
	t.Helper()
	root := cli.NewRootCmd()
	var outBuf, errBuf bytes.Buffer
	root.SetOut(&outBuf)
	root.SetErr(&errBuf)
	if hasStdin {
		root.SetIn(strings.NewReader(stdin))
	} else {
		root.SetIn(nil)
	}
	root.SetArgs(args)
	err := root.Execute()
	return outBuf.String(), errBuf.String(), cli.ExitCode(err), err
}

func execCustomTs(t *testing.T, fixedNow time.Time, stdin string, hasStdin bool, args ...string) (string, string, int, error) {
	t.Helper()
	opts := &cli.GlobalOptions{Version: "2.0.0"}
	// Parse persistent-style --json if present for isolated clock tests
	filtered := make([]string, 0, len(args))
	for _, a := range args {
		if a == "--json" {
			opts.JSON = true
			continue
		}
		filtered = append(filtered, a)
	}
	cmd := newTsCmdWithClock(opts, func() time.Time { return fixedNow })
	var outBuf, errBuf bytes.Buffer
	cmd.SetOut(&outBuf)
	cmd.SetErr(&errBuf)
	if hasStdin {
		cmd.SetIn(strings.NewReader(stdin))
	} else {
		cmd.SetIn(nil)
	}
	cmd.SetArgs(filtered)
	err := cmd.Execute()
	return outBuf.String(), errBuf.String(), cli.ExitCode(err), err
}

func TestDevopsRegistrationAndFlagIsolation(t *testing.T) {
	root1 := cli.NewRootCmd()
	for _, name := range []string{"ts", "codec", "json"} {
		sub, _, err := root1.Find([]string{name})
		if err != nil || sub == nil || sub.Name() != name {
			t.Fatalf("command %q not registered on root: err=%v", name, err)
		}
		if sub.GroupID != cli.GroupDev {
			t.Fatalf("command %q GroupID = %q, want %q", name, sub.GroupID, cli.GroupDev)
		}
	}

	// Execute with flags set on root1, then execute without flags on root2 to verify zero global state leakage.
	out1, _, code1, _ := execRoot(t, "", false, "ts", "1735264000", "--tz", "Asia/Shanghai", "--json")
	if code1 != cli.ExitOK || !strings.HasPrefix(strings.TrimSpace(out1), "{") {
		t.Fatalf("first execution failed: code=%d out=%q", code1, out1)
	}

	out2, _, code2, _ := execRoot(t, "", false, "ts", "1735264000", "--sec")
	if code2 != cli.ExitOK || strings.TrimSpace(out2) != "1735264000" {
		t.Fatalf("second execution leaked flags: code=%d out=%q", code2, out2)
	}
}

func TestTsEpochAutoDetectionAndUnits(t *testing.T) {
	fixedNow := time.Date(2024, 12, 27, 2, 0, 0, 0, time.UTC)

	cases := []struct {
		name       string
		args       []string
		wantSec    int64
		wantMilli  int64
		wantNano   int64
		wantUTC    string
		wantDetect string
	}{
		{
			name:       "seconds auto",
			args:       []string{"1735264000", "--json"},
			wantSec:    1735264000,
			wantMilli:  1735264000000,
			wantNano:   1735264000000000000,
			wantUTC:    "2024-12-27T01:46:40Z",
			wantDetect: "unix_s",
		},
		{
			name:       "milliseconds auto",
			args:       []string{"1735264000123", "--json"},
			wantSec:    1735264000,
			wantMilli:  1735264000123,
			wantNano:   1735264000123000000,
			wantUTC:    "2024-12-27T01:46:40.123Z",
			wantDetect: "unix_ms",
		},
		{
			name:       "microseconds auto",
			args:       []string{"1735264000123456", "--json"},
			wantSec:    1735264000,
			wantMilli:  1735264000123,
			wantNano:   1735264000123456000,
			wantUTC:    "2024-12-27T01:46:40.123456Z",
			wantDetect: "unix_us",
		},
		{
			name:       "nanoseconds 19-digit auto",
			args:       []string{"1735264000123456789", "--json"},
			wantSec:    1735264000,
			wantMilli:  1735264000123,
			wantNano:   1735264000123456789,
			wantUTC:    "2024-12-27T01:46:40.123456789Z",
			wantDetect: "unix_ns",
		},
		{
			name:       "float seconds exact decimal",
			args:       []string{"1735264000.123", "--json"},
			wantSec:    1735264000,
			wantMilli:  1735264000123,
			wantNano:   1735264000123000000,
			wantUTC:    "2024-12-27T01:46:40.123Z",
			wantDetect: "unix_float_s",
		},
		{
			name:       "negative epoch without double dash",
			args:       []string{"-86400", "--json"},
			wantSec:    -86400,
			wantMilli:  -86400000,
			wantNano:   -86400000000000,
			wantUTC:    "1969-12-31T00:00:00Z",
			wantDetect: "unix_s",
		},
		{
			name:       "explicit --unit ms override on small integer",
			args:       []string{"2500", "--unit", "ms", "--json"},
			wantSec:    2,
			wantMilli:  2500,
			wantNano:   2500000000,
			wantUTC:    "1970-01-01T00:00:02.5Z",
			wantDetect: "unix_ms",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, errOut, code, err := execCustomTs(t, fixedNow, "", false, tc.args...)
			if code != cli.ExitOK || err != nil {
				t.Fatalf("unexpected error (code=%d): %v stderr=%q", code, err, errOut)
			}
			var got tsJSONOutput
			if uErr := json.Unmarshal([]byte(out), &got); uErr != nil {
				t.Fatalf("invalid JSON %q: %v", out, uErr)
			}
			if got.UnixSec != tc.wantSec || got.UnixMilli != tc.wantMilli || got.UnixNano != tc.wantNano {
				t.Fatalf("epoch mismatch: got (%d, %d, %d), want (%d, %d, %d)",
					got.UnixSec, got.UnixMilli, got.UnixNano, tc.wantSec, tc.wantMilli, tc.wantNano)
			}
			if got.UTC != tc.wantUTC {
				t.Fatalf("UTC = %q, want %q", got.UTC, tc.wantUTC)
			}
			if got.DetectedAs != tc.wantDetect {
				t.Fatalf("DetectedAs = %q, want %q", got.DetectedAs, tc.wantDetect)
			}
		})
	}
}

func TestTsOfflineIANATimezonesAndFixedOffsets(t *testing.T) {
	zones := []struct {
		tz         string
		wantTarget string
	}{
		{"Asia/Shanghai", "2024-12-27T09:46:40+08:00"},
		{"America/New_York", "2024-12-26T20:46:40-05:00"},
		{"Europe/London", "2024-12-27T01:46:40Z"},
		{"UTC", "2024-12-27T01:46:40Z"},
		{"+08:00", "2024-12-27T09:46:40+08:00"},
		{"UTC+8", "2024-12-27T09:46:40+08:00"},
		{"UTC-5", "2024-12-26T20:46:40-05:00"},
		{"+05:30", "2024-12-27T07:16:40+05:30"},
	}

	for _, z := range zones {
		t.Run(z.tz, func(t *testing.T) {
			out, _, code, err := execRoot(t, "", false, "ts", "1735264000", "--tz", z.tz, "--iso")
			if code != cli.ExitOK || err != nil {
				t.Fatalf("ts --tz %s failed (code=%d): %v", z.tz, code, err)
			}
			if got := strings.TrimSpace(out); got != z.wantTarget {
				t.Fatalf("ts --tz %s --iso = %q, want %q", z.tz, got, z.wantTarget)
			}
		})
	}
}

func TestTsDateTimeStringsAndRelativeOffsets(t *testing.T) {
	fixedNow := time.Date(2025, 1, 10, 12, 0, 0, 0, time.UTC)

	dateCases := []struct {
		name    string
		args    []string
		wantUTC string
	}{
		{
			name:    "RFC3339 with offset",
			args:    []string{"2024-12-27T09:46:40+08:00", "--iso"},
			wantUTC: "2024-12-27T01:46:40Z",
		},
		{
			name:    "YYYY-MM-DD HH:MM:SS in Asia/Shanghai",
			args:    []string{"2024-12-27 09:46:40", "--tz", "Asia/Shanghai", "--format", "2006-01-02 15:04:05 -0700"},
			wantUTC: "2024-12-27 09:46:40 +0800",
		},
		{
			name:    "YYYY-MM-DDTHH:MM:SS in UTC+8 to sec",
			args:    []string{"2024-12-27T09:46:40", "--tz", "UTC+8", "--sec"},
			wantUTC: "1735264000",
		},
		{
			name:    "YYYY-MM-DD date only in UTC",
			args:    []string{"2025-01-01", "--tz", "UTC", "--iso"},
			wantUTC: "2025-01-01T00:00:00Z",
		},
		{
			name:    "YYYY/MM/DD HH:MM:SS in UTC",
			args:    []string{"2024/12/27 01:46:40", "--tz", "UTC", "--sec"},
			wantUTC: "1735264000",
		},
		{
			name:    "YYYY/MM/DD date only in UTC",
			args:    []string{"2025/01/01", "--tz", "UTC", "--iso"},
			wantUTC: "2025-01-01T00:00:00Z",
		},
		{
			name:    "RFC1123",
			args:    []string{"Fri, 27 Dec 2024 01:46:40 GMT", "--sec"},
			wantUTC: "1735264000",
		},
		{
			name:    "relative now",
			args:    []string{"now", "--iso"},
			wantUTC: "2025-01-10T12:00:00Z",
		},
		{
			name:    "relative +2h30m",
			args:    []string{"+2h30m", "--iso"},
			wantUTC: "2025-01-10T14:30:00Z",
		},
		{
			name:    "relative -7d directly without double dash",
			args:    []string{"-7d", "--iso"},
			wantUTC: "2025-01-03T12:00:00Z",
		},
		{
			name:    "relative -7d with negative --tz offset",
			args:    []string{"--tz", "-05:00", "-7d", "--iso"},
			wantUTC: "2025-01-03T07:00:00-05:00",
		},
		{
			name:    "relative +1w",
			args:    []string{"+1w", "--iso"},
			wantUTC: "2025-01-17T12:00:00Z",
		},
	}

	for _, tc := range dateCases {
		t.Run(tc.name, func(t *testing.T) {
			out, errOut, code, err := execCustomTs(t, fixedNow, "", false, tc.args...)
			if code != cli.ExitOK || err != nil {
				t.Fatalf("failed (code=%d): %v stderr=%q", code, err, errOut)
			}
			if got := strings.TrimSpace(out); got != tc.wantUTC {
				t.Fatalf("got %q, want %q", got, tc.wantUTC)
			}
		})
	}
}

func TestTsNoArgsNowStdinPipeAndErrors(t *testing.T) {
	fixedNow := time.Date(2025, 3, 15, 8, 0, 0, 0, time.UTC)

	// No args with nil/empty stdin defaults to now
	out, _, code, err := execCustomTs(t, fixedNow, "", false)
	if code != cli.ExitOK || err != nil {
		t.Fatalf("ts with no args failed: %v", err)
	}
	for _, want := range []string{"Unix (s)", "1742025600", "2025-03-15T08:00:00Z", "Relative", "now"} {
		if !strings.Contains(out, want) {
			t.Fatalf("default table missing %q:\n%s", want, out)
		}
	}

	// Piped stdin
	pipeOut, errOut, code, err := execRoot(t, "1735264000\n", true, "ts", "--ms")
	if code != cli.ExitOK || err != nil || errOut != "" {
		t.Fatalf("piped ts failed: code=%d err=%v stderr=%q", code, err, errOut)
	}
	if strings.TrimSpace(pipeOut) != "1735264000000" {
		t.Fatalf("piped ts --ms = %q, want 1735264000000", pipeOut)
	}

	// Help flag still works cleanly with custom negative-arg parser
	helpOut, _, code, err := execRoot(t, "", false, "ts", "--help")
	if code != cli.ExitOK || err != nil || !strings.Contains(helpOut, "--tz") {
		t.Fatalf("ts --help failed: code=%d err=%v out=%q", code, err, helpOut)
	}

	// Bad inputs & usage errors
	errCases := []struct {
		name     string
		stdin    string
		hasStdin bool
		args     []string
		wantCode int
	}{
		{name: "unparseable timestamp", args: []string{"ts", "not-a-timestamp"}, wantCode: cli.ExitError},
		{name: "bad relative unit", args: []string{"ts", "+5lightyears"}, wantCode: cli.ExitError},
		{name: "invalid timezone", args: []string{"ts", "1735264000", "--tz", "Mars/Olympus"}, wantCode: cli.ExitUsage},
		{name: "invalid unit flag", args: []string{"ts", "1735264000", "--unit", "century"}, wantCode: cli.ExitUsage},
		{name: "mutually exclusive output flags", args: []string{"ts", "1735264000", "--sec", "--ms"}, wantCode: cli.ExitUsage},
		{name: "unknown flag", args: []string{"ts", "--bogus"}, wantCode: cli.ExitUsage},
		{name: "too many positional args", args: []string{"ts", "1735264000", "extra"}, wantCode: cli.ExitUsage},
		{name: "explicit dash with empty stdin", stdin: "   \n", hasStdin: true, args: []string{"ts", "-"}, wantCode: cli.ExitUsage},
	}

	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, code, err := execRoot(t, tc.stdin, tc.hasStdin, tc.args...)
			if err == nil || code != tc.wantCode {
				t.Fatalf("args %v: got (code=%d, err=%v), want code %d", tc.args, code, err, tc.wantCode)
			}
		})
	}
}
