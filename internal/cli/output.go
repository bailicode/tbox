package cli

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"
)

// WriteJSON encodes v as 2-space indented JSON without escaping HTML characters.
func WriteJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// WriteYAML encodes v as 2-space indented YAML.
func WriteYAML(w io.Writer, v any) error {
	enc := yaml.NewEncoder(w)
	enc.SetIndent(2)
	if err := enc.Encode(v); err != nil {
		_ = enc.Close()
		return err
	}
	return enc.Close()
}

// Table formats clean plain-text columns with CJK display-width alignment and a 2-space gap.
type Table struct {
	headers []string
	rows    [][]string
}

// NewTable creates a new Table with optional column headers.
func NewTable(headers ...string) *Table {
	var h []string
	if len(headers) > 0 {
		h = make([]string, len(headers))
		copy(h, headers)
	}
	return &Table{
		headers: h,
	}
}

// AddRow appends a row of column values to the table.
func (t *Table) AddRow(cols ...string) {
	row := make([]string, len(cols))
	copy(row, cols)
	t.rows = append(t.rows, row)
}

// Render writes aligned columns to w using a 2-space column separator and no border characters.
func (t *Table) Render(w io.Writer) error {
	if t == nil {
		return nil
	}
	numCols := len(t.headers)
	for _, r := range t.rows {
		if len(r) > numCols {
			numCols = len(r)
		}
	}
	if numCols == 0 {
		return nil
	}

	widths := make([]int, numCols)
	for i, h := range t.headers {
		if dw := displayWidth(h); dw > widths[i] {
			widths[i] = dw
		}
	}
	for _, r := range t.rows {
		for i, cell := range r {
			if dw := displayWidth(cell); dw > widths[i] {
				widths[i] = dw
			}
		}
	}

	if len(t.headers) > 0 {
		if err := writeTableRow(w, t.headers, widths); err != nil {
			return err
		}
	}
	for _, r := range t.rows {
		if err := writeTableRow(w, r, widths); err != nil {
			return err
		}
	}
	return nil
}

func writeTableRow(w io.Writer, cols []string, widths []int) error {
	lastNonEmpty := -1
	for i, c := range cols {
		if c != "" {
			lastNonEmpty = i
		}
	}
	if lastNonEmpty < 0 {
		_, err := io.WriteString(w, "\n")
		return err
	}

	var sb strings.Builder
	for i := 0; i <= lastNonEmpty; i++ {
		cell := cols[i]
		sb.WriteString(cell)
		if i < lastNonEmpty {
			pad := widths[i] - displayWidth(cell)
			if pad > 0 {
				sb.WriteString(strings.Repeat(" ", pad))
			}
			sb.WriteString("  ")
		}
	}
	sb.WriteByte('\n')
	_, err := io.WriteString(w, sb.String())
	return err
}

func displayWidth(s string) int {
	clean := stripANSI(s)
	width := 0
	for _, r := range clean {
		width += runeDisplayWidth(r)
	}
	return width
}

func stripANSI(s string) string {
	if !strings.ContainsRune(s, '\x1b') {
		return s
	}
	var sb strings.Builder
	sb.Grow(len(s))
	i := 0
	for i < len(s) {
		if s[i] == '\x1b' && i+1 < len(s) && s[i+1] == '[' {
			j := i + 2
			for j < len(s) && (s[j] < 0x40 || s[j] > 0x7e) {
				j++
			}
			if j < len(s) {
				i = j + 1
				continue
			}
		}
		sb.WriteByte(s[i])
		i++
	}
	return sb.String()
}

func runeDisplayWidth(r rune) int {
	if r < 0x20 || (r >= 0x7f && r < 0xa0) {
		return 0
	}
	if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) || unicode.Is(unicode.Cf, r) {
		return 0
	}
	if isEastAsianWide(r) {
		return 2
	}
	return 1
}

func isEastAsianWide(r rune) bool {
	return (r >= 0x1100 && r <= 0x115f) ||
		r == 0x2329 || r == 0x232a ||
		(r >= 0x2e80 && r <= 0x303e) ||
		(r >= 0x3040 && r <= 0xa4cf) ||
		(r >= 0xa960 && r <= 0xa97c) ||
		(r >= 0xac00 && r <= 0xd7a3) ||
		(r >= 0xf900 && r <= 0xfaff) ||
		(r >= 0xfe10 && r <= 0xfe19) ||
		(r >= 0xfe30 && r <= 0xfe6f) ||
		(r >= 0xff01 && r <= 0xff60) ||
		(r >= 0xffe0 && r <= 0xffe6) ||
		(r >= 0x1f300 && r <= 0x1f64f) ||
		(r >= 0x1f680 && r <= 0x1f6ff) ||
		(r >= 0x1f900 && r <= 0x1faff) ||
		(r >= 0x20000 && r <= 0x2fffd) ||
		(r >= 0x30000 && r <= 0x3fffd)
}

// FormatBytes formats a byte count into a human-readable binary unit string (B, KB, MB, GB, TB, PB, EB).
func FormatBytes(b uint64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	units := []string{"KB", "MB", "GB", "TB", "PB", "EB"}
	div := uint64(unit)
	exp := 0
	for n := b / unit; n >= unit && exp < len(units)-1; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %s", float64(b)/float64(div), units[exp])
}

// ParseSize parses a human-readable byte size string (supports B, K/KB/KiB, M/MB/MiB, G/GB/GiB, T/TB/TiB, case-insensitive).
func ParseSize(s string) (int64, error) {
	raw := strings.TrimSpace(s)
	if raw == "" {
		return 0, fmt.Errorf("invalid size %q: empty input", s)
	}
	if raw[0] == '-' {
		return 0, fmt.Errorf("invalid size %q: negative size not allowed", s)
	}

	splitIdx := len(raw)
	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		if (ch >= '0' && ch <= '9') || ch == '.' || (i == 0 && ch == '+') {
			continue
		}
		splitIdx = i
		break
	}

	numPart := strings.TrimSpace(raw[:splitIdx])
	unitPart := strings.ToLower(strings.TrimSpace(raw[splitIdx:]))
	if numPart == "" || numPart == "+" || numPart == "." {
		return 0, fmt.Errorf("invalid size %q: missing numeric value", s)
	}

	var mul int64
	switch unitPart {
	case "", "b":
		mul = 1
	case "k", "kb", "kib":
		mul = 1 << 10
	case "m", "mb", "mib":
		mul = 1 << 20
	case "g", "gb", "gib":
		mul = 1 << 30
	case "t", "tb", "tib":
		mul = 1 << 40
	default:
		return 0, fmt.Errorf("invalid size %q: unsupported unit %q", s, strings.TrimSpace(raw[splitIdx:]))
	}

	if !strings.ContainsRune(numPart, '.') {
		n, err := strconv.ParseInt(numPart, 10, 64)
		if err != nil || n < 0 {
			return 0, fmt.Errorf("invalid size %q: %w", s, err)
		}
		if n > 0 && mul > math.MaxInt64/n {
			return 0, fmt.Errorf("invalid size %q: value overflows int64", s)
		}
		return n * mul, nil
	}

	f, err := strconv.ParseFloat(numPart, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f < 0 {
		return 0, fmt.Errorf("invalid size %q", s)
	}
	prod := f * float64(mul)
	if prod >= float64(math.MaxInt64) {
		return 0, fmt.Errorf("invalid size %q: value overflows int64", s)
	}
	return int64(math.Round(prod)), nil
}

const confirmRequiredMsg = "confirmation required (pass -y/--yes in non-interactive mode)"

// Confirm prompts the user on errW and reads a y/yes answer from in unless forceYes is true.
func Confirm(in io.Reader, errW io.Writer, prompt string, forceYes bool) (bool, error) {
	if forceYes {
		return true, nil
	}
	if in == nil {
		return false, NewExitErrorf(ExitCanceled, "%s", confirmRequiredMsg)
	}
	if _, hasFd := in.(fdProvider); hasFd && !IsTerminalInput(in) {
		return false, NewExitErrorf(ExitCanceled, "%s", confirmRequiredMsg)
	}
	if errW == nil {
		errW = os.Stderr
	}

	trimmedPrompt := strings.TrimSpace(prompt)
	if strings.Contains(strings.ToLower(trimmedPrompt), "[y/n]") {
		_, _ = fmt.Fprintf(errW, "%s ", trimmedPrompt)
	} else {
		_, _ = fmt.Fprintf(errW, "%s [y/N]: ", trimmedPrompt)
	}

	reader := bufio.NewReader(in)
	line, err := reader.ReadString('\n')
	if err != nil && !(errors.Is(err, io.EOF) && len(line) > 0) {
		if errors.Is(err, io.EOF) {
			return false, NewExitErrorf(ExitCanceled, "%s", confirmRequiredMsg)
		}
		return false, err
	}

	ans := strings.ToLower(strings.TrimSpace(line))
	return ans == "y" || ans == "yes", nil
}

// IsTerminalInput reports whether r is backed by an interactive terminal device.
func IsTerminalInput(r io.Reader) bool {
	if r == nil {
		return false
	}
	f, ok := r.(fdProvider)
	if !ok {
		return false
	}
	return isTerminalFd(f.Fd())
}

// ReadInputArgOrStdin returns args[0] as bytes when provided and not "-",
// or reads all bytes from in (failing with ExitUsage if no args were provided and in is a terminal).
func ReadInputArgOrStdin(args []string, in io.Reader) ([]byte, error) {
	if len(args) > 0 && args[0] != "-" {
		return []byte(args[0]), nil
	}
	if in == nil {
		return nil, NewExitErrorf(ExitUsage, "missing input: provide an argument or pipe data via stdin")
	}
	if len(args) == 0 && IsTerminalInput(in) {
		return nil, NewExitErrorf(ExitUsage, "missing input: provide an argument or pipe data via stdin")
	}
	return io.ReadAll(in)
}
