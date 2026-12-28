package devops

import (
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/spf13/cobra"

	"github.com/bailicode/saber/internal/cli"
)

type tsJSONOutput struct {
	Input      string `json:"input"`
	DetectedAs string `json:"detected_as"`
	UnixSec    int64  `json:"unix_s"`
	UnixMilli  int64  `json:"unix_ms"`
	UnixMicro  int64  `json:"unix_us"`
	UnixNano   int64  `json:"unix_ns"`
	UTC        string `json:"utc"`
	Local      string `json:"local"`
	Timezone   string `json:"timezone"`
	Target     string `json:"target"`
	Formatted  string `json:"formatted,omitempty"`
	Relative   string `json:"relative"`
}

// NewTsCmd builds the `saber ts` timestamp and timezone conversion command.
func NewTsCmd(opts *cli.GlobalOptions) *cobra.Command {
	return newTsCmdWithClock(opts, time.Now)
}

func newTsCmdWithClock(opts *cli.GlobalOptions, nowFn func() time.Time) *cobra.Command {
	var (
		tzSpec    string
		unitSpec  string
		outSec    bool
		outMilli  bool
		outNano   bool
		outISO    bool
		outFormat string
	)

	cmd := &cobra.Command{
		Use:   "ts [input]",
		Short: "Convert Unix timestamps, date strings, relative offsets, and timezones",
		Long: "Convert between Unix epoch timestamps (s/ms/us/ns), RFC3339/date-time strings, " +
			"and relative expressions (now, +2h30m, -7d, +1w) across embedded IANA timezones and UTC offsets.",
		Example: "  saber ts\n" +
			"  saber ts 1735264000 --tz Asia/Shanghai\n" +
			"  echo 1735264000123 | saber ts --iso\n" +
			"  saber ts \"2026-12-27 10:00:00\" --tz UTC+8 --sec\n" +
			"  saber ts +2h30m --tz America/New_York\n" +
			"  saber ts -7d",
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, rawArgs []string) error {
			args, helpRequested, err := parseTsFlagsAllowingNegativeInput(cmd, rawArgs)
			if err != nil {
				return err
			}
			if helpRequested {
				return cmd.Help()
			}

			if nowFn == nil {
				nowFn = time.Now
			}
			now := nowFn()

			tzChanged := cmd.Flags().Changed("tz")
			targetLoc, tzLabel, err := parseTimezone(tzSpec)
			if err != nil {
				return cli.NewExitErrorf(cli.ExitUsage, "%v", err)
			}

			normUnit, err := normalizeEpochUnit(unitSpec)
			if err != nil {
				return cli.NewExitErrorf(cli.ExitUsage, "%v", err)
			}

			rawInput, err := readTsInput(args, cmd.InOrStdin())
			if err != nil {
				return err
			}

			opts.Debugf(cmd.ErrOrStderr(), "ts input=%q tz=%q unit=%q", rawInput, tzLabel, normUnit)

			parsedTime, detectedAs, err := parseTimestampInput(rawInput, normUnit, targetLoc, now)
			if err != nil {
				return err
			}

			relStr := formatRelativeDelta(parsedTime, now)
			utcStr := formatRFC3339Smart(parsedTime.UTC())
			localStr := formatRFC3339Smart(parsedTime.In(time.Local))
			targetStr := formatRFC3339Smart(parsedTime.In(targetLoc))

			var customFmt string
			if cmd.Flags().Changed("format") {
				customFmt = parsedTime.In(targetLoc).Format(outFormat)
			}

			out := cmd.OutOrStdout()
			if opts != nil && opts.JSON {
				payload := tsJSONOutput{
					Input:      rawInput,
					DetectedAs: detectedAs,
					UnixSec:    parsedTime.Unix(),
					UnixMilli:  parsedTime.UnixMilli(),
					UnixMicro:  parsedTime.UnixMicro(),
					UnixNano:   parsedTime.UnixNano(),
					UTC:        utcStr,
					Local:      localStr,
					Timezone:   tzLabel,
					Target:     targetStr,
					Formatted:  customFmt,
					Relative:   relStr,
				}
				return cli.WriteJSON(out, payload)
			}

			switch {
			case outSec:
				_, err = fmt.Fprintf(out, "%d\n", parsedTime.Unix())
				return err
			case outMilli:
				_, err = fmt.Fprintf(out, "%d\n", parsedTime.UnixMilli())
				return err
			case outNano:
				_, err = fmt.Fprintf(out, "%d\n", parsedTime.UnixNano())
				return err
			case outISO:
				if tzChanged {
					_, err = fmt.Fprintln(out, targetStr)
				} else {
					_, err = fmt.Fprintln(out, utcStr)
				}
				return err
			case cmd.Flags().Changed("format"):
				_, err = fmt.Fprintln(out, customFmt)
				return err
			}

			tbl := cli.NewTable()
			tbl.AddRow("Unix (s)", strconv.FormatInt(parsedTime.Unix(), 10))
			tbl.AddRow("Unix (ms)", strconv.FormatInt(parsedTime.UnixMilli(), 10))
			tbl.AddRow("Unix (ns)", strconv.FormatInt(parsedTime.UnixNano(), 10))
			tbl.AddRow("UTC", utcStr)
			if tzChanged {
				tbl.AddRow(tzLabel, targetStr)
			} else {
				tbl.AddRow("Local", localStr)
			}
			tbl.AddRow("Relative", relStr)
			return tbl.Render(out)
		},
	}

	f := cmd.Flags()
	f.StringVar(&tzSpec, "tz", "", "Target/input timezone (IANA name like Asia/Shanghai or fixed offset like +08:00, UTC+8, UTC-5)")
	f.StringVar(&unitSpec, "unit", "", "Explicit numeric epoch unit override (s|ms|us|ns)")
	f.BoolVar(&outSec, "sec", false, "Output single Unix timestamp in seconds")
	f.BoolVar(&outMilli, "ms", false, "Output single Unix timestamp in milliseconds")
	f.BoolVar(&outNano, "ns", false, "Output single Unix timestamp in nanoseconds")
	f.BoolVar(&outISO, "iso", false, "Output single RFC3339 / ISO-8601 timestamp")
	f.StringVar(&outFormat, "format", "", "Output single timestamp formatted with a Go time layout")

	cmd.MarkFlagsMutuallyExclusive("sec", "ms", "ns", "iso", "format")
	return cmd
}

const negArgSentinel = "\x00NEG:"

func parseTsFlagsAllowingNegativeInput(cmd *cobra.Command, rawArgs []string) ([]string, bool, error) {
	rewritten := make([]string, len(rawArgs))
	expectValue := false
	afterDoubleDash := false
	for i, a := range rawArgs {
		if afterDoubleDash {
			rewritten[i] = a
			continue
		}
		if expectValue {
			rewritten[i] = a
			expectValue = false
			continue
		}
		if a == "--" {
			afterDoubleDash = true
			rewritten[i] = a
			continue
		}
		if a == "--tz" || a == "--unit" || a == "--format" {
			expectValue = true
			rewritten[i] = a
			continue
		}
		if len(a) >= 2 && a[0] == '-' && ((a[1] >= '0' && a[1] <= '9') || a[1] == '.') {
			rewritten[i] = negArgSentinel + a
			continue
		}
		rewritten[i] = a
	}

	cmd.InitDefaultHelpFlag()
	cmd.DisableFlagParsing = false
	parseErr := cmd.ParseFlags(rewritten)
	if parseErr != nil {
		cmd.DisableFlagParsing = true
		return nil, false, cli.WithExitCode(cli.ExitUsage, parseErr)
	}

	if helpVal, _ := cmd.Flags().GetBool("help"); helpVal {
		cmd.DisableFlagParsing = true
		return nil, true, nil
	}

	if err := cmd.ValidateFlagGroups(); err != nil {
		cmd.DisableFlagParsing = true
		return nil, false, cli.WithExitCode(cli.ExitUsage, err)
	}
	cmd.DisableFlagParsing = true

	parsedArgs := cmd.Flags().Args()
	restored := make([]string, len(parsedArgs))
	for i, a := range parsedArgs {
		restored[i] = strings.TrimPrefix(a, negArgSentinel)
	}
	if err := cobra.MaximumNArgs(1)(cmd, restored); err != nil {
		return nil, false, cli.WithExitCode(cli.ExitUsage, err)
	}
	return restored, false, nil
}

func readTsInput(args []string, in io.Reader) (string, error) {
	if len(args) > 0 {
		if args[0] == "-" {
			if in == nil {
				return "", cli.NewExitErrorf(cli.ExitUsage, "missing input from stdin")
			}
			data, err := io.ReadAll(in)
			if err != nil {
				return "", cli.NewExitErrorf(cli.ExitError, "read stdin: %v", err)
			}
			s := strings.TrimSpace(stripUTF8BOM(string(data)))
			if s == "" {
				return "", cli.NewExitErrorf(cli.ExitUsage, "empty timestamp input from stdin")
			}
			return s, nil
		}
		s := strings.TrimSpace(args[0])
		if s == "" {
			return "", cli.NewExitErrorf(cli.ExitUsage, "empty timestamp input")
		}
		return s, nil
	}

	if in == nil || cli.IsTerminalInput(in) {
		return "now", nil
	}
	data, err := io.ReadAll(in)
	if err != nil {
		return "", cli.NewExitErrorf(cli.ExitError, "read stdin: %v", err)
	}
	s := strings.TrimSpace(stripUTF8BOM(string(data)))
	if s == "" {
		return "now", nil
	}
	return s, nil
}

func normalizeEpochUnit(u string) (string, error) {
	clean := strings.ToLower(strings.TrimSpace(u))
	switch clean {
	case "":
		return "", nil
	case "s", "sec", "secs", "second", "seconds":
		return "s", nil
	case "ms", "msec", "millisecond", "milliseconds":
		return "ms", nil
	case "us", "µs", "usec", "microsecond", "microseconds":
		return "us", nil
	case "ns", "nsec", "nanosecond", "nanoseconds":
		return "ns", nil
	default:
		return "", fmt.Errorf("invalid --unit %q: expected one of s, ms, us, ns", u)
	}
}

func parseTimezone(spec string) (*time.Location, string, error) {
	s := strings.TrimSpace(spec)
	if s == "" || strings.EqualFold(s, "local") {
		name := time.Local.String()
		if name == "" {
			name = "Local"
		}
		return time.Local, name, nil
	}
	if strings.EqualFold(s, "utc") || strings.EqualFold(s, "z") || strings.EqualFold(s, "gmt") {
		return time.UTC, "UTC", nil
	}

	if loc, label, ok, err := tryParseFixedOffsetZone(s); ok {
		if err != nil {
			return nil, "", err
		}
		return loc, label, nil
	}

	loc, err := time.LoadLocation(s)
	if err != nil {
		return nil, "", fmt.Errorf("invalid timezone %q: %w", spec, err)
	}
	return loc, loc.String(), nil
}

func tryParseFixedOffsetZone(s string) (*time.Location, string, bool, error) {
	rest := s
	upper := strings.ToUpper(s)
	switch {
	case strings.HasPrefix(upper, "UTC+") || strings.HasPrefix(upper, "UTC-"):
		rest = s[3:]
	case strings.HasPrefix(upper, "GMT+") || strings.HasPrefix(upper, "GMT-"):
		rest = s[3:]
	case strings.HasPrefix(s, "+") || strings.HasPrefix(s, "-"):
		rest = s
	default:
		return nil, "", false, nil
	}

	if len(rest) < 2 {
		return nil, "", true, fmt.Errorf("invalid timezone offset %q", s)
	}
	sign := 1
	if rest[0] == '-' {
		sign = -1
	}
	body := rest[1:]

	var hours, mins int
	var err error
	if strings.Contains(body, ":") {
		parts := strings.Split(body, ":")
		if len(parts) != 2 || parts[0] == "" || len(parts[1]) != 2 {
			return nil, "", true, fmt.Errorf("invalid timezone offset %q: expected [UTC]+HH:MM", s)
		}
		hours, err = strconv.Atoi(parts[0])
		if err != nil {
			return nil, "", true, fmt.Errorf("invalid timezone offset %q", s)
		}
		mins, err = strconv.Atoi(parts[1])
		if err != nil {
			return nil, "", true, fmt.Errorf("invalid timezone offset %q", s)
		}
	} else {
		switch len(body) {
		case 1, 2:
			hours, err = strconv.Atoi(body)
			if err != nil {
				return nil, "", true, fmt.Errorf("invalid timezone offset %q", s)
			}
		case 4:
			hours, err = strconv.Atoi(body[:2])
			if err != nil {
				return nil, "", true, fmt.Errorf("invalid timezone offset %q", s)
			}
			mins, err = strconv.Atoi(body[2:])
			if err != nil {
				return nil, "", true, fmt.Errorf("invalid timezone offset %q", s)
			}
		default:
			return nil, "", true, fmt.Errorf("invalid timezone offset %q", s)
		}
	}

	if hours < 0 || hours > 14 || mins < 0 || mins > 59 || (hours == 14 && mins > 0) {
		return nil, "", true, fmt.Errorf("timezone offset %q out of range (-14:00 to +14:00)", s)
	}

	offsetSec := sign * (hours*3600 + mins*60)
	if offsetSec == 0 {
		return time.UTC, "UTC", true, nil
	}
	signChar := '+'
	if sign < 0 {
		signChar = '-'
	}
	label := fmt.Sprintf("UTC%c%02d:%02d", signChar, hours, mins)
	return time.FixedZone(label, offsetSec), label, true, nil
}

func parseTimestampInput(input, explicitUnit string, targetLoc *time.Location, now time.Time) (time.Time, string, error) {
	if strings.EqualFold(input, "now") {
		if explicitUnit != "" {
			return time.Time{}, "", cli.NewExitErrorf(cli.ExitUsage, "cannot combine --unit %q with %q", explicitUnit, input)
		}
		return now, "now", nil
	}

	if isNumericLiteral(input) {
		t, detected, err := parseNumericEpoch(input, explicitUnit)
		if err != nil {
			return time.Time{}, "", cli.NewExitErrorf(cli.ExitError, "%v", err)
		}
		return t, detected, nil
	}

	if explicitUnit != "" {
		return time.Time{}, "", cli.NewExitErrorf(cli.ExitUsage, "--unit %q requires a numeric epoch input, got %q", explicitUnit, input)
	}

	if dur, ok, err := tryParseRelativeExpression(input); ok {
		if err != nil {
			return time.Time{}, "", cli.NewExitErrorf(cli.ExitError, "%v", err)
		}
		return now.Add(dur), "relative", nil
	}

	if t, ok := tryParseDateTimeString(input, targetLoc); ok {
		return t, "datetime", nil
	}

	return time.Time{}, "", cli.NewExitErrorf(cli.ExitError, "unrecognized timestamp or date/time format %q", input)
}

func isNumericLiteral(s string) bool {
	if s == "" {
		return false
	}
	i := 0
	if s[0] == '+' || s[0] == '-' {
		i++
		if i == len(s) {
			return false
		}
	}
	digits := 0
	dots := 0
	for ; i < len(s); i++ {
		ch := s[i]
		if ch >= '0' && ch <= '9' {
			digits++
			continue
		}
		if ch == '.' && dots == 0 {
			dots++
			continue
		}
		return false
	}
	return digits > 0 && s[len(s)-1] != '.'
}

func parseNumericEpoch(s, explicitUnit string) (time.Time, string, error) {
	if strings.ContainsRune(s, '.') {
		return parseDecimalEpoch(s, explicitUnit)
	}

	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return time.Time{}, "", fmt.Errorf("numeric timestamp %q overflows int64: %w", s, err)
	}

	unit := explicitUnit
	if unit == "" {
		switch {
		case n > -100_000_000_000 && n < 100_000_000_000:
			unit = "s"
		case n > -100_000_000_000_000 && n < 100_000_000_000_000:
			unit = "ms"
		case n > -100_000_000_000_000_000 && n < 100_000_000_000_000_000:
			unit = "us"
		default:
			unit = "ns"
		}
	}

	switch unit {
	case "s":
		return time.Unix(n, 0), "unix_s", nil
	case "ms":
		return time.UnixMilli(n), "unix_ms", nil
	case "us":
		return time.UnixMicro(n), "unix_us", nil
	case "ns":
		return time.Unix(0, n), "unix_ns", nil
	default:
		return time.Time{}, "", fmt.Errorf("unsupported unit %q", unit)
	}
}

// parseDecimalEpoch parses fractional epoch values (such as 1735264000.123) using exact
// integer decimal scaling so sub-second precision is never lost to float64 rounding.
func parseDecimalEpoch(s, explicitUnit string) (time.Time, string, error) {
	unit := explicitUnit
	if unit == "" {
		unit = "s"
	}

	neg := false
	raw := s
	if raw[0] == '+' {
		raw = raw[1:]
	} else if raw[0] == '-' {
		neg = true
		raw = raw[1:]
	}

	dotIdx := strings.IndexByte(raw, '.')
	intStr := raw[:dotIdx]
	fracStr := raw[dotIdx+1:]
	if intStr == "" {
		intStr = "0"
	}

	intVal, err := strconv.ParseInt(intStr, 10, 64)
	if err != nil {
		return time.Time{}, "", fmt.Errorf("invalid decimal timestamp %q: %w", s, err)
	}

	scaleDigits := 9
	var unitMulNs int64 = 1_000_000_000
	detected := "unix_float_s"
	switch unit {
	case "s":
		scaleDigits = 9
		unitMulNs = 1_000_000_000
		detected = "unix_float_s"
	case "ms":
		scaleDigits = 6
		unitMulNs = 1_000_000
		detected = "unix_ms"
	case "us":
		scaleDigits = 3
		unitMulNs = 1_000
		detected = "unix_us"
	case "ns":
		scaleDigits = 0
		unitMulNs = 1
		detected = "unix_ns"
	}

	var fracNs int64
	if scaleDigits > 0 && len(fracStr) > 0 {
		padded := fracStr
		if len(padded) > scaleDigits {
			padded = padded[:scaleDigits]
		} else if len(padded) < scaleDigits {
			padded += strings.Repeat("0", scaleDigits-len(padded))
		}
		fracNs, err = strconv.ParseInt(padded, 10, 64)
		if err != nil {
			return time.Time{}, "", fmt.Errorf("invalid fractional timestamp %q: %w", s, err)
		}
	}

	if unit == "s" {
		if neg {
			return time.Unix(-intVal, -fracNs), detected, nil
		}
		return time.Unix(intVal, fracNs), detected, nil
	}

	// For ms/us/ns fractional inputs, split into seconds and nanoseconds cleanly.
	unitsPerSec := int64(1_000_000_000) / unitMulNs
	sec := intVal / unitsPerSec
	remNs := (intVal%unitsPerSec)*unitMulNs + fracNs
	if neg {
		return time.Unix(-sec, -remNs), detected, nil
	}
	return time.Unix(sec, remNs), detected, nil
}

func tryParseRelativeExpression(s string) (time.Duration, bool, error) {
	expr := strings.TrimSpace(s)
	lower := strings.ToLower(expr)
	if strings.HasPrefix(lower, "now") {
		rest := strings.TrimSpace(expr[3:])
		if rest == "" {
			return 0, true, nil
		}
		if rest[0] != '+' && rest[0] != '-' {
			return 0, false, nil
		}
		expr = rest
	} else if len(expr) == 0 || (expr[0] != '+' && expr[0] != '-') {
		return 0, false, nil
	}

	// Only classify as relative expression if it ends with an ASCII letter (w, d, h, m, s, ms, us, ns)
	// so dates or other formats are not misclassified.
	last := expr[len(expr)-1]
	if !((last >= 'a' && last <= 'z') || (last >= 'A' && last <= 'Z')) {
		return 0, false, nil
	}

	sign := int64(1)
	if expr[0] == '-' {
		sign = -1
	}
	body := expr[1:]
	if body == "" {
		return 0, true, fmt.Errorf("invalid relative offset %q", s)
	}

	var total float64
	i := 0
	for i < len(body) {
		numStart := i
		dots := 0
		for i < len(body) && ((body[i] >= '0' && body[i] <= '9') || body[i] == '.') {
			if body[i] == '.' {
				dots++
			}
			i++
		}
		if i == numStart || dots > 1 {
			return 0, true, fmt.Errorf("invalid relative offset %q", s)
		}
		val, err := strconv.ParseFloat(body[numStart:i], 64)
		if err != nil {
			return 0, true, fmt.Errorf("invalid relative offset %q: %w", s, err)
		}

		unitStart := i
		for i < len(body) && (body[i] < '0' || body[i] > '9') && body[i] != '.' {
			i++
		}
		if i == unitStart {
			return 0, true, fmt.Errorf("missing duration unit in %q", s)
		}
		unitStr := strings.ToLower(body[unitStart:i])

		var unitDur time.Duration
		switch unitStr {
		case "w":
			unitDur = 7 * 24 * time.Hour
		case "d":
			unitDur = 24 * time.Hour
		case "h":
			unitDur = time.Hour
		case "m":
			unitDur = time.Minute
		case "s":
			unitDur = time.Second
		case "ms":
			unitDur = time.Millisecond
		case "us", "µs":
			unitDur = time.Microsecond
		case "ns":
			unitDur = time.Nanosecond
		default:
			return 0, true, fmt.Errorf("unsupported unit %q in relative offset %q (supported: w, d, h, m, s, ms, us, ns)", unitStr, s)
		}

		total += val * float64(unitDur)
		if math.IsNaN(total) || math.IsInf(total, 0) || total >= float64(math.MaxInt64) {
			return 0, true, fmt.Errorf("relative offset %q overflows duration", s)
		}
	}

	return time.Duration(sign) * time.Duration(math.Round(total)), true, nil
}

func tryParseDateTimeString(s string, targetLoc *time.Location) (time.Time, bool) {
	if targetLoc == nil {
		targetLoc = time.Local
	}

	zonedLayouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05.999999999Z07:00",
		"2006-01-02 15:04:05.999999999 -0700",
		"2006-01-02 15:04:05.999999999 -07:00",
		"2006/01/02 15:04:05.999999999Z07:00",
		"2006/01/02 15:04:05.999999999 -0700",
		time.RFC1123Z,
	}
	for _, layout := range zonedLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}

	// RFC1123 / RFC822 with named zone abbreviations (GMT, UTC, EST, etc.):
	// ParseInLocation resolves targetLoc's abbreviation and standard UTC/GMT cleanly.
	namedZoneLayouts := []string{
		time.RFC1123,
		time.RFC822Z,
		time.RFC822,
		time.UnixDate,
		time.RubyDate,
		time.ANSIC,
	}
	for _, layout := range namedZoneLayouts {
		if t, err := time.ParseInLocation(layout, s, targetLoc); err == nil {
			return t, true
		}
	}

	localLayouts := []string{
		"2006-01-02 15:04:05.999999999",
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"2006-01-02T15:04:05.999999999",
		"2006-01-02T15:04:05",
		"2006-01-02T15:04",
		"2006-01-02",
		"2006/01/02 15:04:05.999999999",
		"2006/01/02 15:04:05",
		"2006/01/02 15:04",
		"2006/01/02",
	}
	for _, layout := range localLayouts {
		if t, err := time.ParseInLocation(layout, s, targetLoc); err == nil {
			return t, true
		}
	}

	return time.Time{}, false
}

func formatRFC3339Smart(t time.Time) string {
	if t.Nanosecond() == 0 {
		return t.Format(time.RFC3339)
	}
	return t.Format(time.RFC3339Nano)
}

func formatRelativeDelta(target, now time.Time) string {
	diff := target.Sub(now)
	if diff == 0 {
		return "now"
	}
	future := diff > 0
	if !future {
		diff = -diff
	}
	span := formatHumanDuration(diff)
	if span == "0s" {
		return "now"
	}
	if future {
		return "in " + span
	}
	return span + " ago"
}

func formatHumanDuration(d time.Duration) string {
	if d < 0 {
		d = -d
	}
	if d == 0 {
		return "0s"
	}
	if d < time.Second {
		ms := d / time.Millisecond
		if ms > 0 {
			return fmt.Sprintf("%dms", ms)
		}
		us := d / time.Microsecond
		if us > 0 {
			return fmt.Sprintf("%dus", us)
		}
		return fmt.Sprintf("%dns", d.Nanoseconds())
	}

	totalSec := int64(d / time.Second)
	days := totalSec / 86400
	rem := totalSec % 86400
	hours := rem / 3600
	rem %= 3600
	mins := rem / 60
	secs := rem % 60

	var parts []string
	if days > 0 {
		parts = append(parts, fmt.Sprintf("%dd", days))
	}
	if hours > 0 {
		parts = append(parts, fmt.Sprintf("%dh", hours))
	}
	if mins > 0 && len(parts) < 2 {
		parts = append(parts, fmt.Sprintf("%dm", mins))
	}
	if secs > 0 && len(parts) < 2 && days == 0 {
		parts = append(parts, fmt.Sprintf("%ds", secs))
	}
	if len(parts) == 0 {
		return "0s"
	}
	return strings.Join(parts, " ")
}

func stripUTF8BOM(s string) string {
	return strings.TrimPrefix(s, "\xef\xbb\xbf")
}
