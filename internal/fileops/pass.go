package fileops

import (
	"bytes"
	crand "crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/bailicode/saber/internal/cli"
	"github.com/spf13/cobra"
)

const (
	upperChars  = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	lowerChars  = "abcdefghijklmnopqrstuvwxyz"
	digitChars  = "0123456789"
	symbolChars = "!@#$%^&*()-_=+[]{}|<>?"
	hexChars    = "0123456789abcdef"
	b64URLChars = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"

	ambiguousSet = "0Oo1lI|"
)

type passOptions struct {
	length      int
	passType    string
	noAmbiguous bool
	prefix      string
	outFile     string
	filename    string
	countFlag   int
}

type uuidOptions struct {
	v7        bool
	noHyphen  bool
	upper     bool
	countFlag int
}

// PassResult is the structured JSON schema for `saber pass`.
type PassResult struct {
	Type        string   `json:"type"`
	Count       int      `json:"count"`
	Length      int      `json:"length"`
	Prefix      string   `json:"prefix,omitempty"`
	NoAmbiguous bool     `json:"no_ambiguous"`
	OutFile     string   `json:"out_file,omitempty"`
	Items       []string `json:"items"`
}

// UUIDResult is the structured JSON schema for `saber pass uuid`.
type UUIDResult struct {
	Version  int      `json:"version"`
	Count    int      `json:"count"`
	NoHyphen bool     `json:"no_hyphen"`
	Upper    bool     `json:"upper"`
	Items    []string `json:"items"`
}

// NewPassCmd builds the `saber pass` command and its `uuid` subcommand bound to GlobalOptions.
func NewPassCmd(opts *cli.GlobalOptions) *cobra.Command {
	if opts == nil {
		opts = &cli.GlobalOptions{}
	}
	cfg := &passOptions{}

	cmd := &cobra.Command{
		Use:   "pass [count]",
		Short: "Generate cryptographic passwords, API tokens, and UUIDs",
		Long: "Cryptographically secure password, token, and UUID generator powered solely by crypto/rand\n" +
			"with zero-modulo-bias rejection sampling.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runPass(cmd, opts, cfg, args)
		},
	}

	cmd.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return cli.WithExitCode(cli.ExitUsage, err)
	})

	f := cmd.Flags()
	f.IntVarP(&cfg.length, "len", "l", 16, "Length of generated random body (excluding --prefix)")
	f.StringVarP(&cfg.passType, "type", "t", "mix", "Character set: mix, num-char (alnum), char (alpha), num (digit/pin), hex, base64url")
	f.BoolVar(&cfg.noAmbiguous, "no-ambiguous", false, "Exclude visually ambiguous characters (0, O, o, 1, l, I, |)")
	f.StringVar(&cfg.prefix, "prefix", "", "Optional prefix prepended to each token (e.g. sk_)")
	f.StringVarP(&cfg.outFile, "out", "o", "", "Write generated output to file with 0600 permissions (only when explicitly set)")
	f.StringVarP(&cfg.filename, "filename", "f", "", "Alias for -o/--out (writes file only when explicitly set)")
	f.IntVarP(&cfg.countFlag, "count", "n", 1, "Number of passwords/tokens to generate")

	cmd.AddCommand(newPassUUIDCmd(opts))
	return cmd
}

func newPassUUIDCmd(opts *cli.GlobalOptions) *cobra.Command {
	ucfg := &uuidOptions{}

	cmd := &cobra.Command{
		Use:   "uuid [count]",
		Short: "Generate RFC 4122 UUIDv4 or RFC 9562 time-ordered UUIDv7 values",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runPassUUID(cmd, opts, ucfg, args)
		},
	}

	cmd.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return cli.WithExitCode(cli.ExitUsage, err)
	})

	f := cmd.Flags()
	f.BoolVar(&ucfg.v7, "v7", false, "Generate RFC 9562 time-ordered UUIDv7 instead of UUIDv4")
	f.BoolVar(&ucfg.noHyphen, "no-hyphen", false, "Omit hyphens from formatted UUIDs")
	f.BoolVar(&ucfg.upper, "upper", false, "Output uppercase hexadecimal UUIDs")
	f.IntVarP(&ucfg.countFlag, "count", "n", 1, "Number of UUIDs to generate")

	return cmd
}

func resolveCountArg(cmd *cobra.Command, args []string, countFlag int) (int, error) {
	flagChanged := cmd.Flags().Changed("count")
	if len(args) == 1 && flagChanged {
		return 0, cli.NewExitErrorf(cli.ExitUsage, "cannot specify both positional [count] and -n/--count")
	}
	count := countFlag
	if len(args) == 1 {
		v, err := strconv.Atoi(strings.TrimSpace(args[0]))
		if err != nil || v < 1 {
			return 0, cli.NewExitErrorf(cli.ExitUsage, "invalid count %q: must be a positive integer", args[0])
		}
		count = v
	}
	if count < 1 {
		return 0, cli.NewExitErrorf(cli.ExitUsage, "count must be >= 1 (got %d)", count)
	}
	if count > 1_000_000 {
		return 0, cli.NewExitErrorf(cli.ExitUsage, "count %d exceeds safety limit (1000000)", count)
	}
	return count, nil
}

func resolveExplicitOutFile(cmd *cobra.Command, cfg *passOptions) (string, error) {
	outChanged := cmd.Flags().Changed("out")
	fileChanged := cmd.Flags().Changed("filename")
	if !outChanged && !fileChanged {
		return "", nil
	}
	outVal := strings.TrimSpace(cfg.outFile)
	fileVal := strings.TrimSpace(cfg.filename)
	if outChanged && outVal == "" {
		return "", cli.NewExitErrorf(cli.ExitUsage, "-o/--out path cannot be empty")
	}
	if fileChanged && fileVal == "" {
		return "", cli.NewExitErrorf(cli.ExitUsage, "-f/--filename path cannot be empty")
	}
	if outChanged && fileChanged && outVal != fileVal {
		return "", cli.NewExitErrorf(cli.ExitUsage, "conflicting -o/--out (%q) and -f/--filename (%q) paths", outVal, fileVal)
	}
	if outChanged {
		return outVal, nil
	}
	return fileVal, nil
}

func canonicalPassType(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "mix":
		return "mix", nil
	case "num-char", "alnum":
		return "num-char", nil
	case "char", "alpha":
		return "char", nil
	case "num", "digit", "pin":
		return "num", nil
	case "hex":
		return "hex", nil
	case "base64url":
		return "base64url", nil
	default:
		return "", cli.NewExitErrorf(cli.ExitUsage,
			"unsupported --type %q (supported: mix, num-char/alnum, char/alpha, num/digit/pin, hex, base64url)", raw)
	}
}

func stripAmbiguous(pool string) string {
	var sb strings.Builder
	sb.Grow(len(pool))
	for i := 0; i < len(pool); i++ {
		if strings.IndexByte(ambiguousSet, pool[i]) < 0 {
			sb.WriteByte(pool[i])
		}
	}
	return sb.String()
}

func runPass(cmd *cobra.Command, opts *cli.GlobalOptions, cfg *passOptions, args []string) error {
	count, err := resolveCountArg(cmd, args, cfg.countFlag)
	if err != nil {
		return err
	}
	if cfg.length < 1 {
		return cli.NewExitErrorf(cli.ExitUsage, "-l/--len must be >= 1 (got %d)", cfg.length)
	}
	if cfg.length > 1_048_576 {
		return cli.NewExitErrorf(cli.ExitUsage, "-l/--len %d exceeds safety limit (1048576)", cfg.length)
	}

	canonType, err := canonicalPassType(cfg.passType)
	if err != nil {
		return err
	}

	targetOutFile, err := resolveExplicitOutFile(cmd, cfg)
	if err != nil {
		return err
	}

	items := make([]string, count)
	for i := 0; i < count; i++ {
		tok, gErr := generatePasswordToken(canonType, cfg.length, cfg.noAmbiguous, cfg.prefix)
		if gErr != nil {
			return cli.NewExitErrorf(cli.ExitError, "generate password: %v", gErr)
		}
		items[i] = tok
	}

	var rendered bytes.Buffer
	if opts.JSON {
		if err := cli.WriteJSON(&rendered, PassResult{
			Type:        canonType,
			Count:       count,
			Length:      cfg.length,
			Prefix:      cfg.prefix,
			NoAmbiguous: cfg.noAmbiguous,
			OutFile:     targetOutFile,
			Items:       items,
		}); err != nil {
			return err
		}
	} else {
		for _, item := range items {
			rendered.WriteString(item)
			rendered.WriteByte('\n')
		}
	}

	if targetOutFile != "" {
		if err := writeSecureFile0600(targetOutFile, rendered.Bytes()); err != nil {
			return err
		}
	}

	if targetOutFile != "" && opts.Quiet && !opts.JSON {
		return nil
	}
	_, err = cmd.OutOrStdout().Write(rendered.Bytes())
	return err
}

func generatePasswordToken(canonType string, length int, noAmbiguous bool, prefix string) (string, error) {
	filter := func(s string) string {
		if noAmbiguous {
			return stripAmbiguous(s)
		}
		return s
	}

	if canonType == "mix" {
		up := filter(upperChars)
		lo := filter(lowerChars)
		di := filter(digitChars)
		sy := filter(symbolChars)
		combined := up + lo + di + sy

		buf := make([]byte, length)
		if length >= 4 {
			categories := []string{up, lo, di, sy}
			for i, cat := range categories {
				idx, err := cryptoRandIndex(len(cat))
				if err != nil {
					return "", err
				}
				buf[i] = cat[idx]
			}
			for i := 4; i < length; i++ {
				idx, err := cryptoRandIndex(len(combined))
				if err != nil {
					return "", err
				}
				buf[i] = combined[idx]
			}
			if err := cryptoShuffleBytes(buf); err != nil {
				return "", err
			}
			return prefix + string(buf), nil
		}

		for i := 0; i < length; i++ {
			idx, err := cryptoRandIndex(len(combined))
			if err != nil {
				return "", err
			}
			buf[i] = combined[idx]
		}
		return prefix + string(buf), nil
	}

	var pool string
	switch canonType {
	case "num-char":
		pool = filter(upperChars + lowerChars + digitChars)
	case "char":
		pool = filter(upperChars + lowerChars)
	case "num":
		pool = filter(digitChars)
	case "hex":
		pool = filter(hexChars)
	case "base64url":
		pool = filter(b64URLChars)
	default:
		return "", fmt.Errorf("unknown password type %q", canonType)
	}

	buf := make([]byte, length)
	for i := 0; i < length; i++ {
		idx, err := cryptoRandIndex(len(pool))
		if err != nil {
			return "", err
		}
		buf[i] = pool[idx]
	}
	return prefix + string(buf), nil
}

// cryptoRandIndex selects a uniform integer in [0, n) using crypto/rand
// with strict rejection sampling (zero modulo bias).
func cryptoRandIndex(n int) (int, error) {
	if n <= 0 {
		return 0, fmt.Errorf("invalid bound %d", n)
	}
	if n == 1 {
		return 0, nil
	}
	if n <= 256 {
		limit := 256 - (256 % n)
		var b [1]byte
		for {
			if _, err := io.ReadFull(crand.Reader, b[:]); err != nil {
				return 0, err
			}
			if int(b[0]) < limit {
				return int(b[0]) % n, nil
			}
		}
	}

	un := uint64(n)
	const maxSpace = uint64(1) << 32
	limit := maxSpace - (maxSpace % un)
	var buf [4]byte
	for {
		if _, err := io.ReadFull(crand.Reader, buf[:]); err != nil {
			return 0, err
		}
		v := uint64(binary.BigEndian.Uint32(buf[:]))
		if v < limit {
			return int(v % un), nil
		}
	}
}

// cryptoShuffleBytes performs an unbiased Fisher-Yates shuffle backed by crypto/rand.
func cryptoShuffleBytes(buf []byte) error {
	for i := len(buf) - 1; i > 0; i-- {
		j, err := cryptoRandIndex(i + 1)
		if err != nil {
			return err
		}
		buf[i], buf[j] = buf[j], buf[i]
	}
	return nil
}

func writeSecureFile0600(path string, data []byte) error {
	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return cli.NewExitErrorf(cli.ExitError, "create directory %q: %v", dir, err)
		}
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return cli.NewExitErrorf(cli.ExitError, "open output file %q: %v", path, err)
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return cli.NewExitErrorf(cli.ExitError, "write output file %q: %v", path, err)
	}
	if err := f.Close(); err != nil {
		return cli.NewExitErrorf(cli.ExitError, "close output file %q: %v", path, err)
	}
	// Tighten permissions even if the file already existed with broader mode bits.
	_ = os.Chmod(path, 0o600)
	return nil
}

type uuidV7Generator struct {
	lastMs  int64
	lastSeq uint16
	inited  bool
}

func (g *uuidV7Generator) next(now time.Time) ([16]byte, error) {
	var b [16]byte
	if _, err := io.ReadFull(crand.Reader, b[:]); err != nil {
		return b, err
	}

	ms := now.UnixMilli()
	var seq uint16
	if !g.inited || ms > g.lastMs {
		// Seed 11 bits randomly so room remains for monotonic increments within the same millisecond.
		seq = uint16(binary.BigEndian.Uint16(b[6:8]) & 0x07ff)
		g.lastMs = ms
		g.lastSeq = seq
		g.inited = true
	} else {
		ms = g.lastMs
		g.lastSeq++
		if g.lastSeq > 0x0fff {
			ms++
			g.lastMs = ms
			g.lastSeq = uint16(binary.BigEndian.Uint16(b[6:8]) & 0x07ff)
		}
		seq = g.lastSeq
	}

	ums := uint64(ms)
	b[0] = byte(ums >> 40)
	b[1] = byte(ums >> 32)
	b[2] = byte(ums >> 24)
	b[3] = byte(ums >> 16)
	b[4] = byte(ums >> 8)
	b[5] = byte(ums)

	// RFC 9562 §5.7: 4-bit version 0111 (7) + 12-bit rand_a (monotonic counter).
	b[6] = 0x70 | byte((seq>>8)&0x0f)
	b[7] = byte(seq)

	// RFC 9562 §5.7: 2-bit variant 10 + 62-bit rand_b.
	b[8] = (b[8] & 0x3f) | 0x80
	return b, nil
}

func generateUUIDv4() ([16]byte, error) {
	var b [16]byte
	if _, err := io.ReadFull(crand.Reader, b[:]); err != nil {
		return b, err
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return b, nil
}

func formatUUID(b [16]byte, noHyphen, upper bool) string {
	var raw [32]byte
	hex.Encode(raw[:], b[:])
	var s string
	if noHyphen {
		s = string(raw[:])
	} else {
		var dst [36]byte
		copy(dst[0:8], raw[0:8])
		dst[8] = '-'
		copy(dst[9:13], raw[8:12])
		dst[13] = '-'
		copy(dst[14:18], raw[12:16])
		dst[18] = '-'
		copy(dst[19:23], raw[16:20])
		dst[23] = '-'
		copy(dst[24:36], raw[20:32])
		s = string(dst[:])
	}
	if upper {
		return strings.ToUpper(s)
	}
	return s
}

func runPassUUID(cmd *cobra.Command, opts *cli.GlobalOptions, ucfg *uuidOptions, args []string) error {
	count, err := resolveCountArg(cmd, args, ucfg.countFlag)
	if err != nil {
		return err
	}

	items := make([]string, count)
	version := 4
	if ucfg.v7 {
		version = 7
		gen := &uuidV7Generator{}
		for i := 0; i < count; i++ {
			raw, gErr := gen.next(time.Now())
			if gErr != nil {
				return cli.NewExitErrorf(cli.ExitError, "generate UUIDv7: %v", gErr)
			}
			items[i] = formatUUID(raw, ucfg.noHyphen, ucfg.upper)
		}
	} else {
		for i := 0; i < count; i++ {
			raw, gErr := generateUUIDv4()
			if gErr != nil {
				return cli.NewExitErrorf(cli.ExitError, "generate UUIDv4: %v", gErr)
			}
			items[i] = formatUUID(raw, ucfg.noHyphen, ucfg.upper)
		}
	}

	outW := cmd.OutOrStdout()
	if opts.JSON {
		return cli.WriteJSON(outW, UUIDResult{
			Version:  version,
			Count:    count,
			NoHyphen: ucfg.noHyphen,
			Upper:    ucfg.upper,
			Items:    items,
		})
	}

	var sb strings.Builder
	sb.Grow(count * 37)
	for _, id := range items {
		sb.WriteString(id)
		sb.WriteByte('\n')
	}
	_, err = io.WriteString(outW, sb.String())
	return err
}
