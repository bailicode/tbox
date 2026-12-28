package devops

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bailicode/saber/internal/cli"
)

const snowflakeJSONFixture = `{
  "z_url": "https://bailicode.dev/api?a=1&b=2&tag=<raw>",
  "a_id": 1872509384759283713,
  "max_u64": 18446744073709551615,
  "data": {
    "items": [
      {"id": 9223372036854775806, "name": "alpha", "active": true},
      {"id": 9223372036854775807, "name": "beta", "active": false}
    ],
    "dotted.key": "escaped-ok",
    "null_field": null
  }
}`

func TestJSONFormatCompactSortKeysAndSnowflakePrecision(t *testing.T) {
	// 1. Default pretty-print preserves original key order (z_url before a_id) AND 64-bit snowflake integers
	prettyOut, errOut, code, err := execRoot(t, snowflakeJSONFixture, true, "json")
	if code != cli.ExitOK || err != nil || errOut != "" {
		t.Fatalf("saber json pretty failed: code=%d err=%v stderr=%q", code, err, errOut)
	}
	for _, exact := range []string{
		"1872509384759283713",
		"18446744073709551615",
		"9223372036854775806",
		"9223372036854775807",
		"https://bailicode.dev/api?a=1&b=2&tag=<raw>",
	} {
		if !strings.Contains(prettyOut, exact) {
			t.Fatalf("pretty output lost precision or escaped HTML for %q:\n%s", exact, prettyOut)
		}
	}
	if strings.Index(prettyOut, `"z_url"`) > strings.Index(prettyOut, `"a_id"`) {
		t.Fatalf("default pretty-print reordered keys without --sort-keys:\n%s", prettyOut)
	}

	// 2. --sort-keys sorts keys recursively (a_id -> data -> max_u64 -> z_url) while keeping 64-bit precision
	sortedOut, _, code, err := execRoot(t, snowflakeJSONFixture, true, "json", "--sort-keys", "--indent", "4")
	if code != cli.ExitOK || err != nil {
		t.Fatalf("saber json --sort-keys failed: %v", err)
	}
	posA := strings.Index(sortedOut, `"a_id": 1872509384759283713`)
	posD := strings.Index(sortedOut, `"data": {`)
	posM := strings.Index(sortedOut, `"max_u64": 18446744073709551615`)
	posZ := strings.Index(sortedOut, `"z_url":`)
	if !(posA >= 0 && posA < posD && posD < posM && posM < posZ) {
		t.Fatalf("--sort-keys order incorrect (pos %d, %d, %d, %d):\n%s", posA, posD, posM, posZ, sortedOut)
	}
	if !strings.Contains(sortedOut, "\n    \"a_id\":") {
		t.Fatalf("expected 4-space indentation:\n%s", sortedOut)
	}

	// 3. -c/--compact produces single-line minified JSON without HTML escaping or precision loss
	compactOut, _, code, err := execRoot(t, snowflakeJSONFixture, true, "json", "-c")
	if code != cli.ExitOK || err != nil {
		t.Fatalf("saber json -c failed: %v", err)
	}
	trimmedCompact := strings.TrimSuffix(compactOut, "\n")
	if strings.Contains(trimmedCompact, "\n") {
		t.Fatalf("compact output contains embedded newline: %q", compactOut)
	}
	if strings.Contains(trimmedCompact, `\u0026`) || strings.Contains(trimmedCompact, `\u003c`) {
		t.Fatalf("compact output escaped HTML characters: %s", trimmedCompact)
	}
	if !strings.Contains(trimmedCompact, `"a_id":1872509384759283713`) {
		t.Fatalf("compact output lost snowflake precision: %s", trimmedCompact)
	}
}

func TestJSONPathQueryAndRawOutput(t *testing.T) {
	queryCases := []struct {
		name string
		args []string
		want string
	}{
		{
			name: "bracket index snowflake raw",
			args: []string{"json", "-g", "data.items[0].id", "-r"},
			want: "9223372036854775806",
		},
		{
			name: "dot numeric index string quoted vs raw",
			args: []string{"json", "-g", "data.items.1.name"},
			want: `"beta"`,
		},
		{
			name: "dot numeric index string raw (-r)",
			args: []string{"json", "-g", "data.items.1.name", "-r"},
			want: "beta",
		},
		{
			name: "negative bracket index",
			args: []string{"json", "-g", "data.items[-1].id", "-r"},
			want: "9223372036854775807",
		},
		{
			name: "array length via items.#",
			args: []string{"json", "-g", "data.items.#", "-r"},
			want: "2",
		},
		{
			name: "array length via items[#]",
			args: []string{"json", "-g", "data.items[#]", "-r"},
			want: "2",
		},
		{
			name: "boolean scalar raw",
			args: []string{"json", "-g", "data.items[0].active", "-r"},
			want: "true",
		},
		{
			name: "escaped dot in key",
			args: []string{"json", "-g", `data.dotted\.key`, "-r"},
			want: "escaped-ok",
		},
		{
			name: "bracket double-quoted key with dot",
			args: []string{"json", "-g", `data["dotted.key"]`, "-r"},
			want: "escaped-ok",
		},
		{
			name: "bracket single-quoted key with dot",
			args: []string{"json", "-g", `data['dotted.key']`, "-r"},
			want: "escaped-ok",
		},
		{
			name: "jq leading dot compatibility",
			args: []string{"json", "-g", ".a_id", "-r"},
			want: "1872509384759283713",
		},
		{
			name: "existing null field succeeds",
			args: []string{"json", "-g", "data.null_field", "-r"},
			want: "null",
		},
	}

	for _, tc := range queryCases {
		t.Run(tc.name, func(t *testing.T) {
			out, errOut, code, err := execRoot(t, snowflakeJSONFixture, true, tc.args...)
			if code != cli.ExitOK || err != nil || errOut != "" {
				t.Fatalf("args %v failed: code=%d err=%v stderr=%q", tc.args, code, err, errOut)
			}
			if got := strings.TrimSpace(out); got != tc.want {
				t.Fatalf("args %v: got %q, want %q", tc.args, got, tc.want)
			}
		})
	}

	// Missing keys / out-of-bounds indices must return ExitError (1)
	missingPaths := []string{
		"data.no_such_key",
		"data.items[99].id",
		"data.items[-5]",
		"a_id.nested",
		"a_id.#",
	}
	for _, mp := range missingPaths {
		_, _, code, err := execRoot(t, snowflakeJSONFixture, true, "json", "-g", mp)
		if err == nil || code != cli.ExitError {
			t.Fatalf("missing path %q: expected ExitError(1), got code=%d err=%v", mp, code, err)
		}
	}
}

func TestJSONToYAMLAndFromYAMLLosslessRoundtrip(t *testing.T) {
	inputJSON := `{"service":"saber","snowflake":1872509384759283713,"str_num":"12345","ports":[8080,8443]}`

	// 1. JSON -> YAML preserves 64-bit integer as unquoted YAML int (not float, not quoted string)
	yamlOut, errOut, code, err := execRoot(t, "", false, "json", inputJSON, "--to-yaml")
	if code != cli.ExitOK || err != nil || errOut != "" {
		t.Fatalf("--to-yaml failed: code=%d err=%v stderr=%q", code, err, errOut)
	}
	if !strings.Contains(yamlOut, "snowflake: 1872509384759283713\n") {
		t.Fatalf("expected unquoted 64-bit YAML integer in output:\n%s", yamlOut)
	}
	if !strings.Contains(yamlOut, "  - 8080\n") {
		t.Fatalf("expected 2-space YAML list indentation:\n%s", yamlOut)
	}

	// 2. YAML -> JSON (--from-yaml / -y) preserves 64-bit snowflake integer AND stringified non-string keys + YAML anchors
	complexYAML := `defaults: &def
  timeout: 30
  snowflake: 1872509384759283713
server:
  <<: *def
  hex_mask: 0xff
  100: numeric-key-ok
  true: bool-key-ok
`
	fromYAMLOut, errOut, code, err := execRoot(t, complexYAML, true, "json", "-y", "--compact")
	if code != cli.ExitOK || err != nil || errOut != "" {
		t.Fatalf("-y --compact failed: code=%d err=%v stderr=%q", code, err, errOut)
	}
	for _, want := range []string{
		`"snowflake":1872509384759283713`,
		`"hex_mask":255`,
		`"100":"numeric-key-ok"`,
		`"true":"bool-key-ok"`,
	} {
		if !strings.Contains(fromYAMLOut, want) {
			t.Fatalf("YAML -> JSON missing %s:\n%s", want, fromYAMLOut)
		}
	}

	// 3. Querying YAML directly via -y -g -r
	qVal, _, code, err := execRoot(t, complexYAML, true, "json", "-y", "-g", "server.snowflake", "-r")
	if code != cli.ExitOK || err != nil || strings.TrimSpace(qVal) != "1872509384759283713" {
		t.Fatalf("YAML query failed: code=%d err=%v out=%q", code, err, qVal)
	}
}

func TestJSONFileBOMValidateAndErrorCodes(t *testing.T) {
	tmpDir := t.TempDir()
	bomFile := filepath.Join(tmpDir, "bom.json")
	// Write UTF-8 BOM + valid JSON
	content := "\xef\xbb\xbf{\n  \"id\": 1872509384759283713,\n  \"ok\": true\n}\n"
	if err := os.WriteFile(bomFile, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	// --validate silent exit 0 on valid file
	valOut, errOut, code, err := execRoot(t, "", false, "json", "--validate", "-f", bomFile)
	if code != cli.ExitOK || err != nil || valOut != "" || errOut != "" {
		t.Fatalf("--validate text should exit 0 silently: code=%d err=%v out=%q stderr=%q", code, err, valOut, errOut)
	}

	// --validate --json emits {"valid":true}
	valJSON, _, code, err := execRoot(t, "", false, "json", "--validate", "--json", "-f", bomFile)
	if code != cli.ExitOK || err != nil {
		t.Fatalf("--validate --json failed: %v", err)
	}
	var vr jsonValidateResult
	if uErr := json.Unmarshal([]byte(valJSON), &vr); uErr != nil || !vr.Valid {
		t.Fatalf("unexpected --validate --json output %q: %v", valJSON, uErr)
	}

	// --validate on invalid multiline JSON reports line & column and exits ExitError (1)
	badMultiline := "{\n  \"a\": 1,\n  \"b\": [1, 2, ]\n}"
	badJSONOut, _, code, err := execRoot(t, badMultiline, true, "json", "--validate", "--json")
	if err == nil || code != cli.ExitError {
		t.Fatalf("expected ExitError(1) on invalid JSON, got code=%d err=%v", code, err)
	}
	if !strings.Contains(err.Error(), "line 3") {
		t.Fatalf("expected error message with line 3 position, got %q", err.Error())
	}
	var badVR jsonValidateResult
	if uErr := json.Unmarshal([]byte(badJSONOut), &badVR); uErr != nil || badVR.Valid || badVR.Line != 3 {
		t.Fatalf("unexpected failed --validate --json payload %q: %+v (%v)", badJSONOut, badVR, uErr)
	}

	// Usage vs runtime error codes
	errCases := []struct {
		name     string
		args     []string
		wantCode int
	}{
		{name: "empty piped stdin", args: []string{"json"}, wantCode: cli.ExitError},
		{name: "both --file and positional arg", args: []string{"json", "-f", bomFile, `{}`}, wantCode: cli.ExitUsage},
		{name: "negative --indent", args: []string{"json", "--indent", "-1", `{}`}, wantCode: cli.ExitUsage},
		{name: "mutually exclusive --compact and --to-yaml", args: []string{"json", "-c", "--to-yaml", `{}`}, wantCode: cli.ExitUsage},
		{name: "nonexistent file", args: []string{"json", "-f", filepath.Join(tmpDir, "missing.json")}, wantCode: cli.ExitError},
		{name: "trailing garbage after JSON value", args: []string{"json", `{"a":1} {"b":2}`}, wantCode: cli.ExitError},
	}

	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, code, err := execRoot(t, "", false, tc.args...)
			if err == nil || code != tc.wantCode {
				t.Fatalf("args %v: got (code=%d, err=%v), want code %d", tc.args, code, err, tc.wantCode)
			}
		})
	}

	if _, err := readJSONCommandInput("", nil, nil); cli.ExitCode(err) != cli.ExitUsage {
		t.Fatalf("readJSONCommandInput(nil stdin) ExitCode = %d, want %d", cli.ExitCode(err), cli.ExitUsage)
	}

	// Positional file path fallback (`saber json bom.json`) when argument is not a JSON literal
	posOut, _, code, err := execRoot(t, "", false, "json", bomFile, "-g", "id", "-r")
	if code != cli.ExitOK || err != nil || strings.TrimSpace(posOut) != "1872509384759283713" {
		t.Fatalf("positional file fallback failed: code=%d err=%v out=%q", code, err, posOut)
	}

	// YAML positional file fallback
	yamlFile := filepath.Join(tmpDir, "cfg.yaml")
	if err := os.WriteFile(yamlFile, []byte("name: saber\nid: 1872509384759283713\n"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	yOut, _, code, err := execRoot(t, "", false, "json", "-y", yamlFile, "-c")
	if code != cli.ExitOK || err != nil || strings.TrimSpace(yOut) != `{"name":"saber","id":1872509384759283713}` {
		t.Fatalf("YAML positional file fallback failed: code=%d err=%v out=%q", code, err, yOut)
	}

	// `-f -` reads stdin explicitly
	dashOut, _, code, err := execRoot(t, `{"k":[1,2,3]}`, true, "json", "-f", "-", "-g", "k.#", "-r")
	if code != cli.ExitOK || err != nil || strings.TrimSpace(dashOut) != "3" {
		t.Fatalf("-f - stdin failed: code=%d err=%v out=%q", code, err, dashOut)
	}
}
