package devops

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/bailicode/saber/internal/cli"
)

func buildTestJWT(headerJSON, payloadJSON, sig string) string {
	h := base64.RawURLEncoding.EncodeToString([]byte(headerJSON))
	p := base64.RawURLEncoding.EncodeToString([]byte(payloadJSON))
	if sig == "<omit-dot>" {
		return h + "." + p
	}
	return h + "." + p + "." + sig
}

func TestCodecBase64(t *testing.T) {
	// Standard encode
	out, errOut, code, err := execRoot(t, "", false, "codec", "b64", "hello world")
	if code != cli.ExitOK || err != nil || errOut != "" {
		t.Fatalf("b64 encode failed: code=%d err=%v stderr=%q", code, err, errOut)
	}
	if strings.TrimSpace(out) != "aGVsbG8gd29ybGQ=" {
		t.Fatalf("b64 encode = %q, want aGVsbG8gd29ybGQ=", out)
	}

	// Decode via -d shorthand with surrounding whitespace, newlines, and missing '=' padding
	decOut, errOut, code, err := execRoot(t, "  \n aGVsbG8gd29ybGQ \r\n ", true, "codec", "b64", "-d")
	if code != cli.ExitOK || err != nil || errOut != "" {
		t.Fatalf("b64 -d failed: code=%d err=%v stderr=%q", code, err, errOut)
	}
	if decOut != "hello world" {
		t.Fatalf("b64 -d = %q, want %q", decOut, "hello world")
	}

	// Verify --debug (both before and after subcommand) coexists cleanly with -d shorthand
	decDbg, errDbg, code, err := execRoot(t, "", false, "--debug", "codec", "b64", "-d", "aGVsbG8=")
	if code != cli.ExitOK || err != nil || decDbg != "hello" {
		t.Fatalf("--debug + codec b64 -d failed: code=%d err=%v out=%q", code, err, decDbg)
	}
	if !strings.Contains(errDbg, "[debug] codec b64") {
		t.Fatalf("expected debug trace on stderr, got %q", errDbg)
	}

	// Verify --help on b64 does not panic due to -d shorthand shadowing
	helpOut, _, code, err := execRoot(t, "", false, "codec", "b64", "--help")
	if code != cli.ExitOK || err != nil || !strings.Contains(helpOut, "-d, --decode") {
		t.Fatalf("codec b64 --help failed: code=%d err=%v out=%q", code, err, helpOut)
	}

	// URL-safe & raw encoding/decoding on bytes that produce + and / in std base64 (0xfb, 0xff, 0xfe -> "+//+" vs "-__-")
	rawBinary := []byte{0xfb, 0xff, 0xfe, 0x00, 0x41}
	root := cli.NewRootCmd()
	var b64URLBuf bytes.Buffer
	root.SetOut(&b64URLBuf)
	root.SetIn(bytes.NewReader(rawBinary))
	root.SetArgs([]string{"codec", "b64", "--url", "--raw"})
	if err := root.Execute(); err != nil {
		t.Fatalf("b64 --url --raw binary failed: %v", err)
	}
	urlToken := strings.TrimSpace(b64URLBuf.String())
	if strings.ContainsAny(urlToken, "+/=") {
		t.Fatalf("expected unpadded URL-safe base64 without +/=, got %q", urlToken)
	}

	// Decode binary back and verify byte-for-byte identity (using -- because urlToken starts with '-')
	rootDec := cli.NewRootCmd()
	var rawDecBuf bytes.Buffer
	rootDec.SetOut(&rawDecBuf)
	rootDec.SetArgs([]string{"codec", "b64", "-d", "--url", "--", urlToken})
	if err := rootDec.Execute(); err != nil {
		t.Fatalf("b64 -d --url failed: %v", err)
	}
	if !bytes.Equal(rawDecBuf.Bytes(), rawBinary) {
		t.Fatalf("binary roundtrip mismatch: got %x, want %x", rawDecBuf.Bytes(), rawBinary)
	}

	// JSON mode on non-UTF8 binary decode reports valid_utf8=false and output_hex
	jsonOut, _, code, err := execRoot(t, "", false, "codec", "b64", "-d", "--url", "--json", "--", urlToken)
	if code != cli.ExitOK || err != nil {
		t.Fatalf("b64 -d --json failed: %v", err)
	}
	var parsedJSON codecJSONOutput
	if err := json.Unmarshal([]byte(jsonOut), &parsedJSON); err != nil {
		t.Fatalf("invalid codec JSON: %v", err)
	}
	if parsedJSON.ValidUTF8 || parsedJSON.OutputHex != "fbfffe0041" || parsedJSON.ByteLen != 5 {
		t.Fatalf("unexpected binary decode JSON: %+v", parsedJSON)
	}

	// Bad base64 returns ExitError (1)
	_, _, code, err = execRoot(t, "", false, "codec", "b64", "-d", "!!!not-base64!!!")
	if err == nil || code != cli.ExitError {
		t.Fatalf("expected ExitError(1) on invalid base64, got code=%d err=%v", code, err)
	}
}

func TestCodecURL(t *testing.T) {
	// Default path/component escaping: spaces -> %20
	out, _, code, err := execRoot(t, "", false, "codec", "url", "hello world/a&b")
	if code != cli.ExitOK || err != nil {
		t.Fatalf("url path encode failed: %v", err)
	}
	if strings.TrimSpace(out) != "hello%20world%2Fa&b" {
		t.Fatalf("url path encode = %q, want hello%%20world%%2Fa&b", strings.TrimSpace(out))
	}

	// Path decode keeps '+' literal while unescaping %20
	decPath, _, code, err := execRoot(t, "hello%20world+1\r\n", true, "codec", "url", "-d")
	if code != cli.ExitOK || err != nil {
		t.Fatalf("url path decode failed: %v", err)
	}
	if strings.TrimSpace(decPath) != "hello world+1" {
		t.Fatalf("url path decode = %q, want 'hello world+1'", strings.TrimSpace(decPath))
	}

	// Query escaping (--query): spaces -> '+', '&' -> '%26'
	qOut, _, code, err := execRoot(t, "", false, "codec", "url", "--query", "hello world&x=1")
	if code != cli.ExitOK || err != nil {
		t.Fatalf("url --query encode failed: %v", err)
	}
	if strings.TrimSpace(qOut) != "hello+world%26x%3D1" {
		t.Fatalf("url --query encode = %q", strings.TrimSpace(qOut))
	}

	// Query decode via --plus alias
	qDec, _, code, err := execRoot(t, "", false, "codec", "url", "-d", "--plus", "hello+world%26x%3D1", "--json")
	if code != cli.ExitOK || err != nil {
		t.Fatalf("url -d --plus --json failed: %v", err)
	}
	var res codecJSONOutput
	if err := json.Unmarshal([]byte(qDec), &res); err != nil {
		t.Fatalf("invalid url JSON: %v", err)
	}
	if res.Output != "hello world&x=1" || res.Variant != "query" {
		t.Fatalf("unexpected url JSON output: %+v", res)
	}

	// Invalid percent escape -> ExitError (1)
	_, _, code, err = execRoot(t, "", false, "codec", "url", "-d", "%ZZ")
	if err == nil || code != cli.ExitError {
		t.Fatalf("expected ExitError(1) on invalid url escape, got code=%d err=%v", code, err)
	}
}

func TestCodecHex(t *testing.T) {
	// Lower & upper encode
	lowOut, _, code, err := execRoot(t, "", false, "codec", "hex", "Saber")
	if code != cli.ExitOK || err != nil || strings.TrimSpace(lowOut) != "5361626572" {
		t.Fatalf("hex encode = %q (code=%d, err=%v)", lowOut, code, err)
	}
	upOut, _, code, err := execRoot(t, "", false, "codec", "hex", "--upper", "Saber?")
	if code != cli.ExitOK || err != nil || strings.TrimSpace(upOut) != "53616265723F" {
		t.Fatalf("hex --upper = %q (code=%d, err=%v)", upOut, code, err)
	}

	// Flexible decode: 0x prefix, colons, spaces, hyphens, newlines
	flexInputs := []string{
		"0x5361626572",
		"53:61:62:65:72",
		"53-61-62-65-72",
		"  0x53 0x61 0x62 0x65 0x72 \n",
	}
	for _, in := range flexInputs {
		dec, _, code, err := execRoot(t, in, true, "codec", "hex", "-d")
		if code != cli.ExitOK || err != nil || dec != "Saber" {
			t.Fatalf("hex -d(%q) = %q (code=%d, err=%v), want 'Saber'", in, dec, code, err)
		}
	}

	// Invalid hex inputs -> ExitError (1)
	for _, bad := range []string{"0x", "536", "zz"} {
		_, _, code, err := execRoot(t, "", false, "codec", "hex", "-d", bad)
		if err == nil || code != cli.ExitError {
			t.Fatalf("hex -d(%q): expected ExitError(1), got code=%d err=%v", bad, code, err)
		}
	}
}

func TestCodecJWTSnowflakeExpiryBearerAndAlgNone(t *testing.T) {
	fixedNow := time.Date(2025, 1, 10, 12, 0, 0, 0, time.UTC)

	header := `{"alg":"HS256","typ":"JWT","kid":9223372036854775806}`
	// Snowflake ID 1872509384759283713 exceeds float64 53-bit integer precision (2^53 = 9007199254740992):
	// float64 would corrupt it into 1872509384759283712!
	payloadValid := `{"sub":"baili","user_id":1872509384759283713,"iat":1736506800,"nbf":1736506800,"exp":1736517600}`
	sig := base64.RawURLEncoding.EncodeToString([]byte("hmac-sha256-signature"))
	bearerToken := "  Bearer " + buildTestJWT(header, payloadValid, sig) + "\r\n"

	runJWT := func(opts *cli.GlobalOptions, stdin string, hasStdin bool, args ...string) (string, string, int, error) {
		t.Helper()
		cmd := newCodecCmdWithClock(opts, func() time.Time { return fixedNow })
		var outBuf, errBuf bytes.Buffer
		cmd.SetOut(&outBuf)
		cmd.SetErr(&errBuf)
		if hasStdin {
			cmd.SetIn(strings.NewReader(stdin))
		}
		cmd.SetArgs(append([]string{"jwt"}, args...))
		err := cmd.Execute()
		return outBuf.String(), errBuf.String(), cli.ExitCode(err), err
	}

	// 1. Valid non-expired token via Bearer stdin with --json
	jsonOut, errOut, code, err := runJWT(&cli.GlobalOptions{JSON: true}, bearerToken, true)
	if code != cli.ExitOK || err != nil || errOut != "" {
		t.Fatalf("jwt --json failed: code=%d err=%v stderr=%q", code, err, errOut)
	}
	if !strings.Contains(jsonOut, "1872509384759283713") || !strings.Contains(jsonOut, "9223372036854775806") {
		t.Fatalf("64-bit snowflake integer precision lost in jwt --json:\n%s", jsonOut)
	}
	if !strings.Contains(jsonOut, `"expired": false`) || !strings.Contains(jsonOut, `"expires in 2h"`) {
		t.Fatalf("unexpected expiry status in jwt --json:\n%s", jsonOut)
	}

	// 2. --payload raw JSON output for piping into `saber json`
	payOut, errOut, code, err := runJWT(&cli.GlobalOptions{}, "", false, "--payload", bearerToken)
	if code != cli.ExitOK || err != nil || errOut != "" {
		t.Fatalf("jwt --payload failed: code=%d err=%v stderr=%q", code, err, errOut)
	}
	if !strings.Contains(payOut, `"user_id": 1872509384759283713`) {
		t.Fatalf("64-bit snowflake integer lost in jwt --payload:\n%s", payOut)
	}

	// 3. --header output
	hdrOut, _, code, err := runJWT(&cli.GlobalOptions{}, "", false, "--header", bearerToken)
	if code != cli.ExitOK || err != nil || !strings.Contains(hdrOut, `"kid": 9223372036854775806`) {
		t.Fatalf("jwt --header failed: code=%d err=%v out=%q", code, err, hdrOut)
	}

	// 4. Expired + unsecured 2-part alg="none" token warns on stderr while keeping stdout pure JSON
	unsecuredToken := buildTestJWT(`{"alg":"none","typ":"JWT"}`, `{"sub":"anon","exp":1736503200}`, "<omit-dot>")
	unsecOut, unsecErr, code, err := runJWT(&cli.GlobalOptions{JSON: true}, "", false, unsecuredToken)
	if code != cli.ExitOK || err != nil {
		t.Fatalf("unsecured 2-part jwt failed: code=%d err=%v", code, err)
	}
	if !strings.Contains(unsecErr, `alg="none"`) {
		t.Fatalf("expected stderr warning for alg=none, got %q", unsecErr)
	}
	var parsedUnsec map[string]any
	if err := json.Unmarshal([]byte(unsecOut), &parsedUnsec); err != nil {
		t.Fatalf("stdout polluted on alg=none --json: %v\nout=%q", err, unsecOut)
	}
	if parsedUnsec["expired"] != true {
		t.Fatalf("expected expired=true, got %v", parsedUnsec["expired"])
	}

	// 5. Default human text view contains formatted timestamps and payload
	txtOut, _, code, err := runJWT(&cli.GlobalOptions{}, "", false, bearerToken)
	if code != cli.ExitOK || err != nil {
		t.Fatalf("jwt text output failed: %v", err)
	}
	for _, want := range []string{"HS256", "2025-01-10T14:00:00Z", "false (expires in 2h)", "1872509384759283713"} {
		if !strings.Contains(txtOut, want) {
			t.Fatalf("jwt text view missing %q:\n%s", want, txtOut)
		}
	}

	// 6. Malformed JWT tokens return ExitError (1)
	badTokens := []string{
		"onlyonepart",
		"a.b.c.d",
		".payload.sig",
		"!!!.!!!.sig",
		buildTestJWT(`["not-an-object"]`, `{"sub":"x"}`, sig),
	}
	for _, bad := range badTokens {
		_, _, code, err := execRoot(t, "", false, "codec", "jwt", bad)
		if err == nil || code != cli.ExitError {
			t.Fatalf("bad JWT %q: expected ExitError(1), got code=%d err=%v", bad, code, err)
		}
	}
}
