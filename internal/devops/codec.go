package devops

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/bailicode/saber/internal/cli"
)

type codecJSONOutput struct {
	Codec     string `json:"codec"`
	Operation string `json:"operation"`
	Variant   string `json:"variant,omitempty"`
	Output    string `json:"output"`
	ByteLen   int    `json:"byte_len"`
	ValidUTF8 bool   `json:"valid_utf8"`
	OutputHex string `json:"output_hex,omitempty"`
}

type jwtJSONOutput struct {
	Header           *orderedObject `json:"header"`
	Payload          *orderedObject `json:"payload"`
	Signature        string         `json:"signature"`
	HasSignature     bool           `json:"has_signature"`
	Algorithm        string         `json:"algorithm"`
	IssuedAt         string         `json:"iat_utc,omitempty"`
	NotBefore        string         `json:"nbf_utc,omitempty"`
	ExpiresAt        string         `json:"exp_utc,omitempty"`
	HasExp           bool           `json:"has_exp"`
	Expired          bool           `json:"expired"`
	NotYetValid      bool           `json:"not_yet_valid,omitempty"`
	TimeStatus       string         `json:"time_status"`
	RemainingSeconds *int64         `json:"remaining_seconds,omitempty"`
	Warnings         []string       `json:"warnings,omitempty"`
}

// NewCodecCmd builds the `saber codec` encoding/decoding and offline JWT inspection suite.
func NewCodecCmd(opts *cli.GlobalOptions) *cobra.Command {
	return newCodecCmdWithClock(opts, time.Now)
}

func newCodecCmdWithClock(opts *cli.GlobalOptions, nowFn func() time.Time) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "codec",
		Short: "Encode/decode Base64, URL, Hex, and inspect JWT tokens offline",
		Long:  "Stdin-composable Base64, URL, and Hex encoder/decoder plus offline JWT header/payload/expiry inspector.",
	}

	cmd.AddCommand(
		newCodecB64Cmd(opts),
		newCodecURLCmd(opts),
		newCodecHexCmd(opts),
		newCodecJWTCmd(opts, nowFn),
	)
	return cmd
}

// bindDecodeFlag registers -d/--decode on a leaf subcommand while shadowing the root
// persistent --debug flag without its -d shorthand so Cobra flag merging never collides.
func bindDecodeFlag(cmd *cobra.Command, opts *cli.GlobalOptions, decode *bool, usage string) {
	cmd.Flags().BoolVarP(decode, "decode", "d", false, usage)
	if opts != nil {
		cmd.Flags().BoolVar(&opts.Debug, "debug", opts.Debug, "Enable verbose debug output to stderr (long form only here; -d means --decode)")
	}
}

func newCodecB64Cmd(opts *cli.GlobalOptions) *cobra.Command {
	var (
		decode  bool
		urlSafe bool
		rawMode bool
	)

	cmd := &cobra.Command{
		Use:     "b64 [input|-]",
		Aliases: []string{"base64"},
		Short:   "Base64 encode or decode data (standard, URL-safe, padded or raw)",
		Example: "  saber codec b64 \"hello world\"\n" +
			"  echo aGVsbG8= | saber codec b64 -d\n" +
			"  saber codec b64 --url --raw \"token-payload\"\n" +
			"  saber codec b64 -d --url aGVsbG8",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			inBytes, err := cli.ReadInputArgOrStdin(args, cmd.InOrStdin())
			if err != nil {
				return err
			}

			variant := "std"
			switch {
			case urlSafe && rawMode:
				variant = "raw_url"
			case urlSafe:
				variant = "url"
			case rawMode:
				variant = "raw_std"
			}

			opts.Debugf(cmd.ErrOrStderr(), "codec b64 decode=%v variant=%s in_bytes=%d", decode, variant, len(inBytes))

			out := cmd.OutOrStdout()
			if !decode {
				var enc *base64.Encoding
				switch {
				case urlSafe && rawMode:
					enc = base64.RawURLEncoding
				case urlSafe:
					enc = base64.URLEncoding
				case rawMode:
					enc = base64.RawStdEncoding
				default:
					enc = base64.StdEncoding
				}
				encoded := enc.EncodeToString(inBytes)
				if opts != nil && opts.JSON {
					return cli.WriteJSON(out, codecJSONOutput{
						Codec:     "base64",
						Operation: "encode",
						Variant:   variant,
						Output:    encoded,
						ByteLen:   len(encoded),
						ValidUTF8: true,
					})
				}
				_, err = fmt.Fprintln(out, encoded)
				return err
			}

			decoded, err := decodeBase64Flexible(string(inBytes), urlSafe)
			if err != nil {
				return cli.NewExitErrorf(cli.ExitError, "invalid base64 input: %v", err)
			}
			if opts != nil && opts.JSON {
				return writeDecodedCodecJSON(out, "base64", variant, decoded)
			}
			_, err = out.Write(decoded)
			return err
		},
	}

	bindDecodeFlag(cmd, opts, &decode, "Decode Base64 input instead of encoding")
	cmd.Flags().BoolVar(&urlSafe, "url", false, "Use URL-safe Base64 alphabet (- and _)")
	cmd.Flags().BoolVar(&rawMode, "raw", false, "Omit '=' padding characters when encoding")
	return cmd
}

func decodeBase64Flexible(raw string, urlSafe bool) ([]byte, error) {
	var sb strings.Builder
	sb.Grow(len(raw))
	for i := 0; i < len(raw); i++ {
		switch raw[i] {
		case ' ', '\t', '\r', '\n':
			continue
		default:
			sb.WriteByte(raw[i])
		}
	}
	cleaned := sb.String()
	if cleaned == "" {
		return []byte{}, nil
	}

	unpadded := strings.TrimRight(cleaned, "=")
	padCount := len(cleaned) - len(unpadded)
	if unpadded == "" || padCount > 2 {
		return nil, fmt.Errorf("unexpected padding")
	}
	if strings.ContainsRune(unpadded, '=') {
		return nil, fmt.Errorf("unexpected '=' inside payload")
	}

	if urlSafe {
		return base64.RawURLEncoding.DecodeString(unpadded)
	}
	return base64.RawStdEncoding.DecodeString(unpadded)
}

func newCodecURLCmd(opts *cli.GlobalOptions) *cobra.Command {
	var (
		decode    bool
		queryMode bool
		plusMode  bool
	)

	cmd := &cobra.Command{
		Use:   "url [input|-]",
		Short: "Percent-encode or decode URL path segments and query strings",
		Long: "Encode or decode URL components. Defaults to RFC 3986 path/component escaping " +
			"(spaces become %20 via url.PathEscape/PathUnescape). Pass --query (or --plus) " +
			"for application/x-www-form-urlencoded query escaping (spaces <-> '+' via url.QueryEscape/QueryUnescape).",
		Example: "  saber codec url \"hello world/a+b\"\n" +
			"  saber codec url --query \"hello world&x=1\"\n" +
			"  saber codec url -d \"hello%20world\"\n" +
			"  saber codec url -d --query \"hello+world\"",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			fromStdin := len(args) == 0 || args[0] == "-"
			inBytes, err := cli.ReadInputArgOrStdin(args, cmd.InOrStdin())
			if err != nil {
				return err
			}
			input := string(inBytes)
			if fromStdin {
				input = strings.TrimRight(input, "\r\n")
			}

			useQuery := queryMode || plusMode
			variant := "path"
			if useQuery {
				variant = "query"
			}

			opts.Debugf(cmd.ErrOrStderr(), "codec url decode=%v variant=%s", decode, variant)

			out := cmd.OutOrStdout()
			if !decode {
				var encoded string
				if useQuery {
					encoded = url.QueryEscape(input)
				} else {
					encoded = url.PathEscape(input)
				}
				if opts != nil && opts.JSON {
					return cli.WriteJSON(out, codecJSONOutput{
						Codec:     "url",
						Operation: "encode",
						Variant:   variant,
						Output:    encoded,
						ByteLen:   len(encoded),
						ValidUTF8: true,
					})
				}
				_, err = fmt.Fprintln(out, encoded)
				return err
			}

			var decoded string
			if useQuery {
				decoded, err = url.QueryUnescape(input)
			} else {
				decoded, err = url.PathUnescape(input)
			}
			if err != nil {
				return cli.NewExitErrorf(cli.ExitError, "invalid URL-encoded input: %v", err)
			}
			if opts != nil && opts.JSON {
				return writeDecodedCodecJSON(out, "url", variant, []byte(decoded))
			}
			_, err = fmt.Fprintln(out, decoded)
			return err
		},
	}

	bindDecodeFlag(cmd, opts, &decode, "Decode percent-encoded URL input instead of encoding")
	cmd.Flags().BoolVar(&queryMode, "query", false, "Use query-string escaping (QueryEscape/QueryUnescape: spaces <-> '+')")
	cmd.Flags().BoolVar(&plusMode, "plus", false, "Alias for --query (treat '+' as space)")
	return cmd
}

func newCodecHexCmd(opts *cli.GlobalOptions) *cobra.Command {
	var (
		decode bool
		upper  bool
	)

	cmd := &cobra.Command{
		Use:   "hex [input|-]",
		Short: "Hexadecimal encode or decode data (tolerates 0x, spaces, and colons on decode)",
		Example: "  saber codec hex \"hello\"\n" +
			"  saber codec hex --upper \"hello\"\n" +
			"  saber codec hex -d \"0x68656c6c6f\"\n" +
			"  saber codec hex -d \"68:65:6c:6c:6f\"",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			inBytes, err := cli.ReadInputArgOrStdin(args, cmd.InOrStdin())
			if err != nil {
				return err
			}

			variant := "lower"
			if upper {
				variant = "upper"
			}

			opts.Debugf(cmd.ErrOrStderr(), "codec hex decode=%v variant=%s in_bytes=%d", decode, variant, len(inBytes))

			out := cmd.OutOrStdout()
			if !decode {
				encoded := hex.EncodeToString(inBytes)
				if upper {
					encoded = strings.ToUpper(encoded)
				}
				if opts != nil && opts.JSON {
					return cli.WriteJSON(out, codecJSONOutput{
						Codec:     "hex",
						Operation: "encode",
						Variant:   variant,
						Output:    encoded,
						ByteLen:   len(encoded),
						ValidUTF8: true,
					})
				}
				_, err = fmt.Fprintln(out, encoded)
				return err
			}

			decoded, err := decodeHexFlexible(string(inBytes))
			if err != nil {
				return cli.NewExitErrorf(cli.ExitError, "invalid hex input: %v", err)
			}
			if opts != nil && opts.JSON {
				return writeDecodedCodecJSON(out, "hex", variant, decoded)
			}
			_, err = out.Write(decoded)
			return err
		},
	}

	bindDecodeFlag(cmd, opts, &decode, "Decode hexadecimal input to raw bytes")
	cmd.Flags().BoolVarP(&upper, "upper", "u", false, "Emit uppercase hexadecimal characters when encoding")
	return cmd
}

func decodeHexFlexible(raw string) ([]byte, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return []byte{}, nil
	}

	var sb strings.Builder
	sb.Grow(len(s))

	atTokenStart := true
	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch ch {
		case ' ', '\t', '\r', '\n', ':', '-', ',', '_':
			atTokenStart = true
			continue
		}
		if atTokenStart && ch == '0' && i+1 < len(s) && (s[i+1] == 'x' || s[i+1] == 'X') {
			i++
			atTokenStart = false
			// Ensure 0x is followed by at least one hex character before another separator/EOF.
			if i+1 >= len(s) || !isHexChar(s[i+1]) {
				return nil, fmt.Errorf("dangling 0x prefix")
			}
			continue
		}
		atTokenStart = false
		sb.WriteByte(ch)
	}

	return hex.DecodeString(sb.String())
}

func isHexChar(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}

func writeDecodedCodecJSON(w io.Writer, codecName, variant string, data []byte) error {
	valid := utf8.Valid(data)
	res := codecJSONOutput{
		Codec:     codecName,
		Operation: "decode",
		Variant:   variant,
		Output:    string(data),
		ByteLen:   len(data),
		ValidUTF8: valid,
	}
	if !valid {
		res.Output = strings.ToValidUTF8(string(data), "\uFFFD")
		res.OutputHex = hex.EncodeToString(data)
	}
	return cli.WriteJSON(w, res)
}

func newCodecJWTCmd(opts *cli.GlobalOptions, nowFn func() time.Time) *cobra.Command {
	var (
		onlyPayload bool
		onlyHeader  bool
	)

	cmd := &cobra.Command{
		Use:   "jwt [token|-]",
		Short: "Offline JWT header, payload, large-integer claim, and expiry inspector",
		Long: "Inspect a JWT token completely offline without sending secrets over the network. " +
			"Strips optional 'Bearer ' prefixes, preserves 64-bit integer precision via json.Number, " +
			"formats iat/nbf/exp timestamps, computes expiration status, and warns on alg=none.",
		Example: "  saber codec jwt \"Bearer eyJhbGciOiJIUzI1NiIs...\"\n" +
			"  echo $TOKEN | saber codec jwt --payload | saber json -g sub -r\n" +
			"  saber codec jwt $TOKEN --json",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if nowFn == nil {
				nowFn = time.Now
			}
			inBytes, err := cli.ReadInputArgOrStdin(args, cmd.InOrStdin())
			if err != nil {
				return err
			}

			inspection, err := inspectJWT(string(inBytes), nowFn())
			if err != nil {
				return err
			}

			if opts == nil || !opts.Quiet {
				for _, warn := range inspection.Warnings {
					_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Warning: %s\n", warn)
				}
			}

			out := cmd.OutOrStdout()
			if onlyPayload {
				return writeOrderedJSON(out, inspection.Payload, 2, false, false)
			}
			if onlyHeader {
				return writeOrderedJSON(out, inspection.Header, 2, false, false)
			}
			if opts != nil && opts.JSON {
				return writeOrderedJSON(out, inspection, 2, false, false)
			}

			tbl := cli.NewTable()
			algDisplay := inspection.Algorithm
			if algDisplay == "" {
				algDisplay = "(missing)"
			}
			tbl.AddRow("Algorithm", algDisplay)
			if inspection.HasSignature {
				tbl.AddRow("Signature", fmt.Sprintf("present (%d chars)", len(inspection.Signature)))
			} else {
				tbl.AddRow("Signature", "none (unsecured)")
			}
			if inspection.IssuedAt != "" {
				tbl.AddRow("Issued At (iat)", inspection.IssuedAt)
			}
			if inspection.NotBefore != "" {
				tbl.AddRow("Not Before (nbf)", inspection.NotBefore)
			}
			if inspection.HasExp {
				tbl.AddRow("Expires At (exp)", inspection.ExpiresAt)
				tbl.AddRow("Expired", fmt.Sprintf("%v (%s)", inspection.Expired, inspection.TimeStatus))
			} else {
				tbl.AddRow("Expired", "false (no exp claim)")
			}
			for _, warn := range inspection.Warnings {
				tbl.AddRow("Warning", warn)
			}
			if err := tbl.Render(out); err != nil {
				return err
			}

			if _, err := io.WriteString(out, "\nHeader:\n"); err != nil {
				return err
			}
			if err := writeOrderedJSON(out, inspection.Header, 2, false, false); err != nil {
				return err
			}
			if _, err := io.WriteString(out, "\nPayload:\n"); err != nil {
				return err
			}
			return writeOrderedJSON(out, inspection.Payload, 2, false, false)
		},
	}

	cmd.Flags().BoolVar(&onlyPayload, "payload", false, "Print raw decoded payload JSON only (pipe-friendly)")
	cmd.Flags().BoolVar(&onlyHeader, "header", false, "Print raw decoded header JSON only (pipe-friendly)")
	cmd.MarkFlagsMutuallyExclusive("payload", "header")
	return cmd
}

func inspectJWT(raw string, now time.Time) (*jwtJSONOutput, error) {
	token := stripBearerPrefix(strings.TrimSpace(stripUTF8BOM(raw)))
	if token == "" {
		return nil, cli.NewExitErrorf(cli.ExitError, "empty JWT input")
	}

	parts := strings.Split(token, ".")
	if len(parts) != 2 && len(parts) != 3 {
		return nil, cli.NewExitErrorf(cli.ExitError, "invalid JWT structure: expected 3 parts (header.payload.signature) or 2-part unsecured token, got %d", len(parts))
	}
	if parts[0] == "" || parts[1] == "" {
		return nil, cli.NewExitErrorf(cli.ExitError, "invalid JWT structure: header and payload segments must not be empty")
	}

	sigPart := ""
	if len(parts) == 3 {
		sigPart = parts[2]
		if sigPart != "" {
			if _, err := decodeJWTBase64Segment(sigPart); err != nil {
				return nil, cli.NewExitErrorf(cli.ExitError, "invalid JWT signature base64url segment: %v", err)
			}
		}
	}

	headerBytes, err := decodeJWTBase64Segment(parts[0])
	if err != nil {
		return nil, cli.NewExitErrorf(cli.ExitError, "decode JWT header base64url: %v", err)
	}
	payloadBytes, err := decodeJWTBase64Segment(parts[1])
	if err != nil {
		return nil, cli.NewExitErrorf(cli.ExitError, "decode JWT payload base64url: %v", err)
	}

	headerVal, err := parseJSONValueLossless(headerBytes)
	if err != nil {
		return nil, cli.NewExitErrorf(cli.ExitError, "invalid JWT header JSON: %v", err)
	}
	headerObj, ok := headerVal.(*orderedObject)
	if !ok {
		return nil, cli.NewExitErrorf(cli.ExitError, "invalid JWT header: expected JSON object")
	}

	payloadVal, err := parseJSONValueLossless(payloadBytes)
	if err != nil {
		return nil, cli.NewExitErrorf(cli.ExitError, "invalid JWT payload JSON: %v", err)
	}
	payloadObj, ok := payloadVal.(*orderedObject)
	if !ok {
		return nil, cli.NewExitErrorf(cli.ExitError, "invalid JWT payload: expected JSON object")
	}

	alg := ""
	if algVal, exists := headerObj.get("alg"); exists {
		if s, ok := algVal.(string); ok {
			alg = s
		}
	}

	res := &jwtJSONOutput{
		Header:       headerObj,
		Payload:      payloadObj,
		Signature:    sigPart,
		HasSignature: sigPart != "",
		Algorithm:    alg,
		TimeStatus:   "no exp claim",
	}

	if strings.EqualFold(alg, "none") {
		res.Warnings = append(res.Warnings, "unsecured JWT (alg=\"none\"): token carries no cryptographic authenticity")
	} else if sigPart == "" {
		res.Warnings = append(res.Warnings, "unsecured JWT (missing signature segment)")
	}

	if iatTime, ok := extractNumericDateClaim(payloadObj, "iat"); ok {
		res.IssuedAt = formatRFC3339Smart(iatTime.UTC())
	}
	if nbfTime, ok := extractNumericDateClaim(payloadObj, "nbf"); ok {
		res.NotBefore = formatRFC3339Smart(nbfTime.UTC())
		if now.Before(nbfTime) {
			res.NotYetValid = true
		}
	}
	if expTime, ok := extractNumericDateClaim(payloadObj, "exp"); ok {
		res.HasExp = true
		res.ExpiresAt = formatRFC3339Smart(expTime.UTC())
		res.Expired = !now.Before(expTime)

		diff := expTime.Sub(now)
		remSec := int64(diff / time.Second)
		res.RemainingSeconds = &remSec

		if res.Expired {
			elapsed := formatHumanDuration(now.Sub(expTime))
			if elapsed == "0s" {
				res.TimeStatus = "expired just now"
			} else {
				res.TimeStatus = "expired " + elapsed + " ago"
			}
		} else {
			rem := formatHumanDuration(diff)
			res.TimeStatus = "expires in " + rem
		}
	}

	return res, nil
}

func stripBearerPrefix(s string) string {
	if len(s) > 6 && strings.EqualFold(s[:6], "bearer") && unicode.IsSpace(rune(s[6])) {
		return strings.TrimSpace(s[7:])
	}
	return s
}

func decodeJWTBase64Segment(seg string) ([]byte, error) {
	unpadded := strings.TrimRight(seg, "=")
	if unpadded == "" && seg != "" {
		return nil, fmt.Errorf("unexpected padding")
	}
	if strings.ContainsRune(unpadded, '=') {
		return nil, fmt.Errorf("unexpected '=' inside segment")
	}
	if b, err := base64.RawURLEncoding.DecodeString(unpadded); err == nil {
		return b, nil
	}
	return base64.RawStdEncoding.DecodeString(unpadded)
}

func extractNumericDateClaim(obj *orderedObject, claim string) (time.Time, bool) {
	raw, exists := obj.get(claim)
	if !exists || raw == nil {
		return time.Time{}, false
	}
	num, ok := raw.(json.Number)
	if !ok {
		return time.Time{}, false
	}
	s := string(num)
	if !isNumericLiteral(s) {
		return time.Time{}, false
	}
	if !strings.ContainsRune(s, '.') {
		sec, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return time.Time{}, false
		}
		return time.Unix(sec, 0), true
	}
	t, _, err := parseDecimalEpoch(s, "s")
	if err != nil {
		f, fErr := strconv.ParseFloat(s, 64)
		if fErr != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return time.Time{}, false
		}
		sec, frac := math.Modf(f)
		return time.Unix(int64(sec), int64(math.Round(frac*1e9))), true
	}
	return t, true
}

// writeOrderedJSON serializes values containing *orderedObject and json.Number without
// escaping HTML characters or converting 64-bit integers through float64.
func writeOrderedJSON(w io.Writer, v any, indent int, compact, sortKeys bool) error {
	// If v is a typed struct (such as jwtJSONOutput), orderedObject implements json.Marshaler
	// so encoding/json preserves both key order and json.Number verbatim.
	switch v.(type) {
	case *orderedObject, []any, json.Number, string, bool, nil:
		var buf bytes.Buffer
		indentStr := ""
		if !compact && indent > 0 {
			indentStr = strings.Repeat(" ", indent)
		}
		encodeLosslessJSON(&buf, v, indentStr, 0, compact, sortKeys)
		buf.WriteByte('\n')
		_, err := w.Write(buf.Bytes())
		return err
	default:
		enc := json.NewEncoder(w)
		enc.SetEscapeHTML(false)
		if !compact && indent > 0 {
			enc.SetIndent("", strings.Repeat(" ", indent))
		}
		return enc.Encode(v)
	}
}
