package fileops

import (
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/bailicode/saber/internal/cli"
)

const (
	// Known test vectors for "123456789"
	vecInput  = "123456789"
	vecCRC32  = "cbf43926"
	vecMD5    = "25f9e794323b453885f5181f1b624d0b"
	vecSHA1   = "f7c3bc1d808e04732adf679965ccc34ca7ae3441"
	vecSHA256 = "15e2b0d3c33891ebb0f1ef609ec419420c20e320ce94c65fbc8c3312448eb225"
	vecSHA512 = "d9e6762dd1c8eaf6d61b3c6192fc408d4d6d5f1176d0c29169bc24e71c3f274ad27fcd5811b313d681f7e55ec02d73d499c95455b6b5bb503acf574fba8ffe85"
)

func TestHashStdinAndSingleMultiAlgo(t *testing.T) {
	// 1. Stdin default sha256sum format: "<hex>  -"
	stdout, stderr, code, err := execRoot(t, vecInput, "hash")
	if code != cli.ExitOK || err != nil || stderr != "" {
		t.Fatalf("hash stdin failed (code=%d): %v stderr=%q", code, err, stderr)
	}
	if want := vecSHA256 + "  -\n"; stdout != want {
		t.Fatalf("hash stdin = %q, want %q", stdout, want)
	}

	// 2. Stdin with --short and --upper
	stdout, _, code, _ = execRoot(t, vecInput, "hash", "--short", "--upper", "-")
	if code != cli.ExitOK || stdout != strings.ToUpper(vecSHA256)+"\n" {
		t.Fatalf("hash --short --upper = %q (code=%d)", stdout, code)
	}

	// 3. Multi-algorithm single-pass streaming over stdin (--json)
	stdout, _, code, _ = execRoot(t, vecInput, "hash", "-a", "md5,sha1,sha256,sha512,crc32", "--json")
	if code != cli.ExitOK {
		t.Fatalf("multi-algo hash failed (code=%d)", code)
	}
	var report HashReport
	if err := json.Unmarshal([]byte(stdout), &report); err != nil {
		t.Fatalf("invalid hash JSON %q: %v", stdout, err)
	}
	if len(report.Results) != 1 || report.Results[0].Bytes != 9 {
		t.Fatalf("unexpected hash report: %+v", report)
	}
	d := report.Results[0].Digests
	if d["crc32"] != vecCRC32 || d["md5"] != vecMD5 || d["sha1"] != vecSHA1 ||
		d["sha256"] != vecSHA256 || d["sha512"] != vecSHA512 {
		t.Fatalf("digest mismatch: %+v", d)
	}

	// 4. Multi-algorithm plain-text table output (standard & --short)
	stdout, _, code, _ = execRoot(t, vecInput, "hash", "-a", "md5,crc32")
	if code != cli.ExitOK || !strings.Contains(stdout, vecMD5) || !strings.Contains(stdout, vecCRC32) {
		t.Fatalf("unexpected multi-algo table output:\n%s", stdout)
	}
	stdout, _, code, _ = execRoot(t, vecInput, "hash", "-a", "md5,crc32", "--short")
	if code != cli.ExitOK || !strings.Contains(stdout, vecMD5) || !strings.Contains(stdout, vecCRC32) {
		t.Fatalf("unexpected multi-algo --short output:\n%s", stdout)
	}
}

func TestHashRecursiveDeterministicOrder(t *testing.T) {
	tmp := t.TempDir()
	writeTestFile(t, filepath.Join(tmp, "z.txt"), "zzz", time.Time{})
	writeTestFile(t, filepath.Join(tmp, "a", "2.txt"), "222", time.Time{})
	writeTestFile(t, filepath.Join(tmp, "a", "1.txt"), "111", time.Time{})

	// Without -r on a directory -> ExitError
	_, _, code, _ := execRoot(t, "", "hash", tmp)
	if code != cli.ExitError {
		t.Fatalf("hash directory without -r: code=%d, want ExitError (%d)", code, cli.ExitError)
	}

	// With -r -> sorted deterministic output
	stdout, _, code, err := execRoot(t, "", "hash", "-r", tmp)
	if code != cli.ExitOK || err != nil {
		t.Fatalf("hash -r failed: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 lines, got %d:\n%s", len(lines), stdout)
	}
	if !strings.HasSuffix(lines[0], "/a/1.txt") ||
		!strings.HasSuffix(lines[1], "/a/2.txt") ||
		!strings.HasSuffix(lines[2], "/z.txt") {
		t.Fatalf("unexpected recursive sort order:\n%s", stdout)
	}
}

func TestHashCheckGNUAndBSDAndUTF16(t *testing.T) {
	tmp := t.TempDir()
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	if err := os.Chdir(tmp); err != nil {
		t.Fatalf("Chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	writeTestFile(t, filepath.Join(tmp, "one.txt"), vecInput, time.Time{})
	writeTestFile(t, filepath.Join(tmp, "sub", "two.txt"), "hello world", time.Time{})

	// 1. Round-trip: generate sums with `saber hash`, then verify with `saber hash -c`
	sumsOut, _, code, _ := execRoot(t, "", "hash", "one.txt", "sub/two.txt")
	if code != cli.ExitOK {
		t.Fatalf("generate sums failed: %d", code)
	}
	sumsPath := filepath.Join(tmp, "SHA256SUMS")
	if err := os.WriteFile(sumsPath, []byte(sumsOut), 0o644); err != nil {
		t.Fatalf("WriteFile SHA256SUMS: %v", err)
	}

	chkOut, chkErr, code, _ := execRoot(t, "", "hash", "-c", sumsPath)
	if code != cli.ExitOK || chkErr != "" {
		t.Fatalf("hash -c failed (code=%d, stderr=%q):\n%s", code, chkErr, chkOut)
	}
	if !strings.Contains(chkOut, "one.txt: OK\n") || !strings.Contains(chkOut, "sub/two.txt: OK\n") {
		t.Fatalf("unexpected check output:\n%s", chkOut)
	}

	// 2. Mixed GNU text, GNU binary (*), BSD tagged, and auto-detected multi-length algorithms in one file!
	mixedSums := strings.Join([]string{
		"# Comment header",
		"",
		vecMD5 + "  one.txt",
		vecSHA1 + " *one.txt",
		"SHA256 (one.txt) = " + strings.ToUpper(vecSHA256),
		vecSHA512 + "  one.txt",
		vecCRC32 + "  one.txt",
	}, "\n") + "\n"
	mixedPath := filepath.Join(tmp, "MIXEDSUMS")
	_ = os.WriteFile(mixedPath, []byte(mixedSums), 0o644)

	chkOut, _, code, _ = execRoot(t, "", "hash", "-c", mixedPath, "--json")
	if code != cli.ExitOK {
		t.Fatalf("mixed sums check failed (code=%d): %s", code, chkOut)
	}
	var chkReport HashCheckReport
	_ = json.Unmarshal([]byte(chkOut), &chkReport)
	if !chkReport.OK || chkReport.Total != 5 || chkReport.Passed != 5 {
		t.Fatalf("unexpected mixed check report: %+v", chkReport)
	}

	// 3. UTF-16LE BOM checksum file (Windows PowerShell 5.1 '>' redirection compatibility)
	u16 := utf16.Encode([]rune(sumsOut))
	u16Bytes := make([]byte, 2+len(u16)*2)
	u16Bytes[0], u16Bytes[1] = 0xFF, 0xFE
	for i, v := range u16 {
		binary.LittleEndian.PutUint16(u16Bytes[2+i*2:], v)
	}
	u16Path := filepath.Join(tmp, "UTF16SUMS")
	_ = os.WriteFile(u16Path, u16Bytes, 0o644)
	_, _, code, _ = execRoot(t, "", "hash", "-c", u16Path)
	if code != cli.ExitOK {
		t.Fatalf("UTF-16LE sums check failed with code=%d", code)
	}

	// 4. Tampered file & missing file -> prints FAILED and exits ExitError (1)
	badSums := vecSHA256 + "  sub/two.txt\n" + vecSHA256 + "  missing.bin\n"
	badPath := filepath.Join(tmp, "BADSUMS")
	_ = os.WriteFile(badPath, []byte(badSums), 0o644)
	chkOut, _, code, _ = execRoot(t, "", "hash", "-c", badPath)
	if code != cli.ExitError {
		t.Fatalf("expected ExitError (1) on failed check, got %d", code)
	}
	if !strings.Contains(chkOut, "sub/two.txt: FAILED\n") || !strings.Contains(chkOut, "missing.bin: FAILED\n") {
		t.Fatalf("expected FAILED lines in stdout, got:\n%s", chkOut)
	}

	// 5. GNU escaped line + reading checksums via stdin (-c -) + forced algorithm mismatch
	gnuEscaped := `\` + vecSHA256 + "  sub\\\\two_nonexist.txt\n"
	_, _, code, _ = execRoot(t, gnuEscaped, "hash", "-c", "-")
	if code != cli.ExitError {
		t.Fatalf("expected ExitError on missing escaped path via -c -, got %d", code)
	}
	_, _, code, _ = execRoot(t, vecMD5+"  one.txt\n", "hash", "-a", "sha256", "-c", "-")
	if code != cli.ExitError {
		t.Fatalf("expected ExitError when forced -a sha256 sees MD5 digest, got %d", code)
	}
}

func TestHashExpectAndUsageErrors(t *testing.T) {
	tmp := t.TempDir()
	f := filepath.Join(tmp, "payload.bin")
	writeTestFile(t, f, vecInput, time.Time{})

	// Match with uppercase, 0x prefix, and sha256: prefix
	for _, exp := range []string{
		vecSHA256,
		strings.ToUpper(vecSHA256),
		"0x" + vecSHA256,
		"sha256:" + vecSHA256,
		"md5:" + vecMD5,
	} {
		_, _, code, err := execRoot(t, "", "hash", "--expect", exp, f)
		if code != cli.ExitOK || err != nil {
			t.Fatalf("--expect %q failed (code=%d): %v", exp, code, err)
		}
	}

	// Match over stdin
	_, _, code, _ := execRoot(t, vecInput, "hash", "--expect", "sha256:"+vecSHA256)
	if code != cli.ExitOK {
		t.Fatalf("stdin --expect failed (code=%d)", code)
	}

	// Mismatch exits ExitError (1) and still emits structured JSON when --json is active
	jOut, _, code, _ := execRoot(t, "", "hash", "--expect", "deadbeef", f, "--json")
	if code != cli.ExitError {
		t.Fatalf("mismatch --expect code = %d, want ExitError (%d)", code, cli.ExitError)
	}
	var rep HashCheckReport
	if err := json.Unmarshal([]byte(jOut), &rep); err != nil || rep.OK || rep.Failed != 1 {
		t.Fatalf("expected valid failed JSON report on mismatch, got %q (err=%v)", jOut, err)
	}

	// Usage error cases -> ExitUsage (2)
	usageCases := [][]string{
		{"hash", "-a", "unknown-algo", f},
		{"hash", "-c", "sums.txt", "--expect", vecSHA256},
		{"hash", "-c", "sums.txt", "extra-arg.txt"},
		{"hash", "--expect", "not_hex_at_all!", f},
		{"hash", "--expect", "unknown:" + vecSHA256, f},
		{"hash", "-", "-"},
	}
	for _, args := range usageCases {
		_, _, code, _ := execRoot(t, "abc", args...)
		if code != cli.ExitUsage {
			t.Fatalf("args %v: code=%d, want ExitUsage (%d)", args, code, cli.ExitUsage)
		}
	}
}
