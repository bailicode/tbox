package fileops

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/bailicode/saber/internal/cli"
)

func TestPassTypesMixGuaranteeAndNoDefaultFileClutter(t *testing.T) {
	tmp := t.TempDir()
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	if err := os.Chdir(tmp); err != nil {
		t.Fatalf("Chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	// 1. Default run MUST NOT create password.txt or any file in working directory!
	stdout, stderr, code, err := execRoot(t, "", "pass")
	if code != cli.ExitOK || err != nil || stderr != "" {
		t.Fatalf("saber pass failed (code=%d): %v stderr=%q", code, err, stderr)
	}
	tok := strings.TrimSpace(stdout)
	if len(tok) != 16 {
		t.Fatalf("default pass length = %d (%q), want 16", len(tok), tok)
	}
	entries, _ := os.ReadDir(tmp)
	if len(entries) != 0 {
		t.Fatalf("saber pass created unwanted files in cwd: %v", entries)
	}

	// 2. Verify type=mix (len >= 4) ALWAYS includes uppercase, lowercase, digit, symbol,
	// and --no-ambiguous strips 0Oo1lI|.
	stdout, _, code, _ = execRoot(t, "", "pass", "200", "-l", "4", "-t", "mix", "--no-ambiguous")
	if code != cli.ExitOK {
		t.Fatalf("pass 200 mix failed (code=%d)", code)
	}
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	if len(lines) != 200 {
		t.Fatalf("got %d lines, want 200", len(lines))
	}
	for i, p := range lines {
		if len(p) != 4 {
			t.Fatalf("line %d length = %d, want 4", i, len(p))
		}
		if strings.ContainsAny(p, ambiguousSet) {
			t.Fatalf("line %d (%q) contains ambiguous character from %q", i, p, ambiguousSet)
		}
		hasUp := strings.ContainsAny(p, upperChars)
		hasLo := strings.ContainsAny(p, lowerChars)
		hasDi := strings.ContainsAny(p, digitChars)
		hasSy := strings.ContainsAny(p, symbolChars)
		if !hasUp || !hasLo || !hasDi || !hasSy {
			t.Fatalf("line %d (%q) missing required mix category (up=%v lo=%v di=%v sy=%v)",
				i, p, hasUp, hasLo, hasDi, hasSy)
		}
	}

	// 3. Test all character types + aliases + --prefix
	typeChecks := []struct {
		typeArg string
		pattern string
	}{
		{"alnum", `^sk_[A-Za-z0-9]{24}$`},
		{"num-char", `^sk_[A-Za-z0-9]{24}$`},
		{"alpha", `^sk_[A-Za-z]{24}$`},
		{"char", `^sk_[A-Za-z]{24}$`},
		{"digit", `^sk_[0-9]{24}$`},
		{"pin", `^sk_[0-9]{24}$`},
		{"num", `^sk_[0-9]{24}$`},
		{"hex", `^sk_[0-9a-f]{24}$`},
		{"base64url", `^sk_[A-Za-z0-9_-]{24}$`},
	}
	for _, tc := range typeChecks {
		re := regexp.MustCompile(tc.pattern)
		out, _, code, _ := execRoot(t, "", "pass", "3", "-t", tc.typeArg, "-l", "24", "--prefix", "sk_")
		if code != cli.ExitOK {
			t.Fatalf("pass -t %s failed (code=%d)", tc.typeArg, code)
		}
		for _, item := range strings.Split(strings.TrimSpace(out), "\n") {
			if !re.MatchString(item) {
				t.Fatalf("type %s produced %q, did not match %s", tc.typeArg, item, tc.pattern)
			}
		}
	}
}

func TestPassExplicitOutFile0600AndFilenameAlias(t *testing.T) {
	tmp := t.TempDir()
	outPath := filepath.Join(tmp, "secrets", "tokens.txt")

	stdout, _, code, err := execRoot(t, "", "pass", "3", "-l", "20", "-o", outPath, "--json")
	if code != cli.ExitOK || err != nil {
		t.Fatalf("pass -o --json failed: %v", err)
	}
	var res PassResult
	if err := json.Unmarshal([]byte(stdout), &res); err != nil || len(res.Items) != 3 {
		t.Fatalf("invalid pass JSON %q: %v", stdout, err)
	}

	written, rErr := os.ReadFile(outPath)
	if rErr != nil || string(written) != stdout {
		t.Fatalf("output file mismatch: err=%v", rErr)
	}

	if runtime.GOOS != "windows" {
		st, _ := os.Stat(outPath)
		if gotPerm := st.Mode().Perm(); gotPerm != 0o600 {
			t.Fatalf("expected 0600 file permissions, got %o", gotPerm)
		}
	}

	// Also verify legacy -f / --filename alias works when explicitly passed.
	legacyPath := filepath.Join(tmp, "legacy.txt")
	_, _, code, _ = execRoot(t, "", "pass", "2", "-f", legacyPath)
	if code != cli.ExitOK {
		t.Fatalf("pass -f failed (code=%d)", code)
	}
	legacyBytes, lErr := os.ReadFile(legacyPath)
	if lErr != nil || len(strings.Split(strings.TrimSpace(string(legacyBytes)), "\n")) != 2 {
		t.Fatalf("unexpected legacy -f file content: %v", lErr)
	}
}

func TestPassUUIDv4AndUUIDv7(t *testing.T) {
	// 1. Default RFC 4122 UUIDv4
	v4Re := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	stdout, _, code, err := execRoot(t, "", "pass", "uuid", "10")
	if code != cli.ExitOK || err != nil {
		t.Fatalf("pass uuid v4 failed: %v", err)
	}
	ids := strings.Split(strings.TrimSpace(stdout), "\n")
	if len(ids) != 10 {
		t.Fatalf("got %d UUIDs, want 10", len(ids))
	}
	seen := make(map[string]struct{}, 10)
	for _, id := range ids {
		if !v4Re.MatchString(id) {
			t.Fatalf("invalid UUIDv4 %q", id)
		}
		seen[id] = struct{}{}
	}
	if len(seen) != 10 {
		t.Fatal("duplicate UUIDv4 detected")
	}

	// 2. RFC 9562 time-ordered UUIDv7: format + strict monotonic lexical order across batch!
	v7Re := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	stdout, _, code, _ = execRoot(t, "", "pass", "uuid", "50", "--v7", "--json")
	if code != cli.ExitOK {
		t.Fatalf("pass uuid --v7 --json failed (code=%d)", code)
	}
	var uRes UUIDResult
	if err := json.Unmarshal([]byte(stdout), &uRes); err != nil {
		t.Fatalf("invalid uuid JSON %q: %v", stdout, err)
	}
	if uRes.Version != 7 || uRes.Count != 50 || len(uRes.Items) != 50 {
		t.Fatalf("unexpected uuid JSON result: %+v", uRes)
	}
	for i, id := range uRes.Items {
		if !v7Re.MatchString(id) {
			t.Fatalf("invalid UUIDv7 %q", id)
		}
		if i > 0 && !(uRes.Items[i-1] < id) {
			t.Fatalf("UUIDv7 not strictly monotonic at index %d: %q >= %q", i, uRes.Items[i-1], id)
		}
	}

	// 3. --no-hyphen and --upper
	v7UpperNoHyphen := regexp.MustCompile(`^[0-9A-F]{12}7[0-9A-F]{3}[89AB][0-9A-F]{15}$`)
	stdout, _, code, _ = execRoot(t, "", "pass", "uuid", "--v7", "--no-hyphen", "--upper")
	if code != cli.ExitOK || !v7UpperNoHyphen.MatchString(strings.TrimSpace(stdout)) {
		t.Fatalf("unexpected --no-hyphen --upper UUIDv7: %q (code=%d)", stdout, code)
	}
}

func TestPassRejectionSamplingAndUsageErrors(t *testing.T) {
	// Exercise both n <= 256 and n > 256 rejection sampling branches.
	for _, bound := range []int{1, 2, 10, 62, 256, 300, 1000} {
		for i := 0; i < 20; i++ {
			v, err := cryptoRandIndex(bound)
			if err != nil || v < 0 || v >= bound {
				t.Fatalf("cryptoRandIndex(%d) = (%d, %v)", bound, v, err)
			}
		}
	}

	// Also verify long password shuffle (> 256 bytes) works cleanly.
	stdout, _, code, _ := execRoot(t, "", "pass", "-l", "300", "-t", "mix")
	if code != cli.ExitOK || len(strings.TrimSpace(stdout)) != 300 {
		t.Fatalf("long pass -l 300 failed (code=%d, len=%d)", code, len(strings.TrimSpace(stdout)))
	}

	badCases := [][]string{
		{"pass", "0"},
		{"pass", "-5"},
		{"pass", "abc"},
		{"pass", "2", "-n", "3"},
		{"pass", "-l", "0"},
		{"pass", "-t", "unknown"},
		{"pass", "-o", "a.txt", "-f", "b.txt"},
		{"pass", "uuid", "0"},
		{"pass", "uuid", "bad"},
	}
	for _, args := range badCases {
		_, _, code, _ := execRoot(t, "", args...)
		if code != cli.ExitUsage {
			t.Fatalf("args %v: code=%d, want ExitUsage (%d)", args, code, cli.ExitUsage)
		}
	}
}
