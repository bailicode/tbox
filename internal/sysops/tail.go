package sysops

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/signal"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/bailicode/saber/internal/cli"
)

const defaultTailChunkSize int64 = 32 * 1024

// TailReport represents structured output for `saber tail --json`.
type TailReport struct {
	File  string   `json:"file"`
	Count int      `json:"count"`
	Lines []string `json:"lines"`
}

// NewTailCmd constructs the `saber tail` command.
func NewTailCmd(opts *cli.GlobalOptions) *cobra.Command {
	var (
		numLines   int
		follow     bool
		grepRaw    string
		excludeRaw string
		ignoreCase bool
		pollDur    time.Duration
		maxTimeDur time.Duration
	)

	cmd := &cobra.Command{
		Use:   "tail <file>",
		Short: "Read last N lines and optionally follow log growth, truncation, and rotation",
		Long:  "Seek backwards from EOF in O(chunk) time to print the last N lines of a file, with optional live following and regex inclusion/exclusion filters.",
		Example: strings.Join([]string{
			"  saber tail app.log -n 50",
			"  saber tail app.log -f --grep \"ERROR|WARN\" -i",
			"  saber tail access.log -f -v \"healthcheck\" --max-time 30s",
		}, "\n"),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if numLines < 0 {
				return cli.NewExitErrorf(cli.ExitUsage, "--lines must be >= 0, got %d", numLines)
			}
			if pollDur <= 0 {
				return cli.NewExitErrorf(cli.ExitUsage, "--poll must be > 0, got %s", pollDur)
			}
			if maxTimeDur < 0 {
				return cli.NewExitErrorf(cli.ExitUsage, "--max-time must be >= 0, got %s", maxTimeDur)
			}

			matcher, err := buildTailMatcher(grepRaw, excludeRaw, ignoreCase)
			if err != nil {
				return err
			}

			filePath := args[0]
			f, err := openSharedReadFile(filePath)
			if err != nil {
				return cli.NewExitErrorf(cli.ExitError, "cannot open %q: %v", filePath, err)
			}
			defer func() {
				if f != nil {
					_ = f.Close()
				}
			}()

			fi, err := f.Stat()
			if err != nil {
				return cli.NewExitErrorf(cli.ExitError, "cannot stat %q: %v", filePath, err)
			}
			if fi.IsDir() {
				return cli.NewExitErrorf(cli.ExitError, "%q is a directory", filePath)
			}

			offset := fi.Size()
			initialLines, err := readLastLinesChunked(f, offset, numLines, defaultTailChunkSize, matcher)
			if err != nil {
				return cli.NewExitErrorf(cli.ExitError, "read %q: %v", filePath, err)
			}

			out := cmd.OutOrStdout()
			errW := cmd.ErrOrStderr()
			isJSON := opts != nil && opts.JSON

			if !follow {
				if isJSON {
					return cli.WriteJSON(out, TailReport{
						File:  filePath,
						Count: len(initialLines),
						Lines: initialLines,
					})
				}
				return writeLines(out, initialLines)
			}

			// Follow mode setup with signal handling and optional --max-time auto-stop.
			baseCtx := cmd.Context()
			if baseCtx == nil {
				baseCtx = context.Background()
			}
			sigCtx, stopSig := signal.NotifyContext(baseCtx, os.Interrupt, syscall.SIGTERM)
			defer stopSig()

			runCtx := sigCtx
			var cancelTimeout context.CancelFunc
			if maxTimeDur > 0 {
				runCtx, cancelTimeout = context.WithTimeout(sigCtx, maxTimeDur)
				defer cancelTimeout()
			}

			var collectedJSON []string
			emitLine := func(line string) error {
				if isJSON {
					collectedJSON = append(collectedJSON, line)
					return nil
				}
				_, wErr := io.WriteString(out, line+"\n")
				return wErr
			}

			for _, l := range initialLines {
				if err := emitLine(l); err != nil {
					return err
				}
			}

			var partial []byte
			readBuf := make([]byte, 32*1024)

			drainCurrent := func(curFile *os.File) error {
				if _, sErr := curFile.Seek(offset, io.SeekStart); sErr != nil {
					return sErr
				}
				for {
					nRead, rErr := curFile.Read(readBuf)
					if nRead > 0 {
						offset += int64(nRead)
						partial = append(partial, readBuf[:nRead]...)
						for {
							nl := bytes.IndexByte(partial, '\n')
							if nl < 0 {
								break
							}
							rawLine := partial[:nl]
							if len(rawLine) > 0 && rawLine[len(rawLine)-1] == '\r' {
								rawLine = rawLine[:len(rawLine)-1]
							}
							s := string(rawLine)
							partial = partial[nl+1:]
							if matcher == nil || matcher(s) {
								if wErr := emitLine(s); wErr != nil {
									return wErr
								}
							}
						}
					}
					if rErr != nil {
						if errors.Is(rErr, io.EOF) {
							return nil
						}
						return rErr
					}
				}
			}

			ticker := time.NewTicker(pollDur)
			defer ticker.Stop()

			for {
				select {
				case <-runCtx.Done():
					if len(partial) > 0 {
						rawLine := partial
						if rawLine[len(rawLine)-1] == '\r' {
							rawLine = rawLine[:len(rawLine)-1]
						}
						s := string(rawLine)
						if matcher == nil || matcher(s) {
							_ = emitLine(s)
						}
					}
					if isJSON {
						if collectedJSON == nil {
							collectedJSON = []string{}
						}
						return cli.WriteJSON(out, TailReport{
							File:  filePath,
							Count: len(collectedJSON),
							Lines: collectedJSON,
						})
					}
					return nil

				case <-ticker.C:
					curStat, curErr := f.Stat()
					if curErr == nil {
						if curStat.Size() < offset {
							opts.Debugf(errW, "tail: %s truncated (%d < %d), seeking to 0", filePath, curStat.Size(), offset)
							offset = 0
							partial = partial[:0]
						}
						if curStat.Size() > offset {
							if err := drainCurrent(f); err != nil {
								opts.Debugf(errW, "tail drain error: %v", err)
							}
						}
					}

					// Check if path now points to a rotated replacement file.
					pathStat, pathErr := os.Stat(filePath)
					if pathErr == nil && !pathStat.IsDir() {
						if curStat == nil || !os.SameFile(curStat, pathStat) {
							// Drain any remaining bytes on the old handle before switching.
							if lastStat, lErr := f.Stat(); lErr == nil && lastStat.Size() > offset {
								_ = drainCurrent(f)
							}
							if len(partial) > 0 {
								rawLine := partial
								if rawLine[len(rawLine)-1] == '\r' {
									rawLine = rawLine[:len(rawLine)-1]
								}
								s := string(rawLine)
								partial = partial[:0]
								if matcher == nil || matcher(s) {
									_ = emitLine(s)
								}
							}

							newF, openErr := openSharedReadFile(filePath)
							if openErr == nil {
								_ = f.Close()
								f = newF
								offset = 0
								partial = partial[:0]
								opts.Debugf(errW, "tail: %s rotated, reopened new file", filePath)
								_ = drainCurrent(f)
							}
						}
					}
				}
			}
		},
	}

	cmd.Flags().IntVarP(&numLines, "lines", "n", 20, "Number of trailing lines to output initially")
	cmd.Flags().BoolVarP(&follow, "follow", "f", false, "Follow appended log lines in real time")
	cmd.Flags().StringVar(&grepRaw, "grep", "", "Only include lines matching this regular expression")
	cmd.Flags().StringVarP(&excludeRaw, "exclude", "v", "", "Exclude lines matching this regular expression")
	cmd.Flags().BoolVarP(&ignoreCase, "ignore-case", "i", false, "Case-insensitive regex matching for --grep and --exclude")
	cmd.Flags().DurationVar(&pollDur, "poll", 200*time.Millisecond, "Polling interval in follow mode")
	cmd.Flags().DurationVar(&maxTimeDur, "max-time", 0, "Optional maximum duration to follow before exiting cleanly (e.g. 10s)")

	return cmd
}

func buildTailMatcher(grepExpr, excludeExpr string, ignoreCase bool) (func(string) bool, error) {
	if grepExpr == "" && excludeExpr == "" {
		return nil, nil
	}
	prefix := ""
	if ignoreCase {
		prefix = "(?i)"
	}

	var grepRE, exclRE *regexp.Regexp
	var err error
	if grepExpr != "" {
		grepRE, err = regexp.Compile(prefix + grepExpr)
		if err != nil {
			return nil, cli.NewExitErrorf(cli.ExitUsage, "invalid --grep regex %q: %v", grepExpr, err)
		}
	}
	if excludeExpr != "" {
		exclRE, err = regexp.Compile(prefix + excludeExpr)
		if err != nil {
			return nil, cli.NewExitErrorf(cli.ExitUsage, "invalid --exclude regex %q: %v", excludeExpr, err)
		}
	}

	return func(line string) bool {
		if grepRE != nil && !grepRE.MatchString(line) {
			return false
		}
		if exclRE != nil && exclRE.MatchString(line) {
			return false
		}
		return true
	}, nil
}

// readLastLinesChunked seeks backwards from fileSize in fixed chunks and returns up to n matching lines in chronological order.
func readLastLinesChunked(r io.ReaderAt, fileSize int64, n int, chunkSize int64, match func(string) bool) ([]string, error) {
	if n <= 0 || fileSize <= 0 {
		return []string{}, nil
	}
	if chunkSize <= 0 {
		chunkSize = defaultTailChunkSize
	}

	pos := fileSize
	var carry []byte
	capHint := n
	if capHint > 256 {
		capHint = 256
	}
	collected := make([]string, 0, capHint)
	strippedEOFNewline := false

	for pos > 0 && len(collected) < n {
		readSize := chunkSize
		if pos < readSize {
			readSize = pos
		}
		start := pos - readSize
		chunk := make([]byte, readSize)
		nRead, err := r.ReadAt(chunk, start)
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		chunk = chunk[:nRead]

		if !strippedEOFNewline && pos == fileSize && len(chunk) > 0 && chunk[len(chunk)-1] == '\n' {
			chunk = chunk[:len(chunk)-1]
			strippedEOFNewline = true
			if len(chunk) == 0 && start > 0 {
				pos = start
				continue
			}
		}

		buf := make([]byte, len(chunk)+len(carry))
		copy(buf, chunk)
		copy(buf[len(chunk):], carry)

		lineEnd := len(buf)
		for i := len(buf) - 1; i >= 0; i-- {
			if buf[i] == '\n' {
				rawLine := buf[i+1 : lineEnd]
				if len(rawLine) > 0 && rawLine[len(rawLine)-1] == '\r' {
					rawLine = rawLine[:len(rawLine)-1]
				}
				s := string(rawLine)
				if match == nil || match(s) {
					collected = append(collected, s)
					if len(collected) >= n {
						break
					}
				}
				lineEnd = i
			}
		}

		if len(collected) >= n {
			break
		}

		rem := buf[:lineEnd]
		if start == 0 {
			if len(rem) > 0 && rem[len(rem)-1] == '\r' {
				rem = rem[:len(rem)-1]
			}
			s := string(rem)
			if match == nil || match(s) {
				collected = append(collected, s)
			}
			carry = nil
		} else {
			carry = append(carry[:0], rem...)
		}

		pos = start
	}

	// Reverse collected lines from newest-first to oldest-first.
	for l, rIdx := 0, len(collected)-1; l < rIdx; l, rIdx = l+1, rIdx-1 {
		collected[l], collected[rIdx] = collected[rIdx], collected[l]
	}
	return collected, nil
}

func writeLines(w io.Writer, lines []string) error {
	var sb strings.Builder
	for _, l := range lines {
		sb.WriteString(l)
		sb.WriteByte('\n')
	}
	if sb.Len() == 0 {
		return nil
	}
	_, err := io.WriteString(w, sb.String())
	return err
}
