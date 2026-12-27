package cli

import (
	"fmt"
	"io"
	"os"
	"strings"
)

// GlobalOptions holds persistent CLI flags shared across all Saber commands.
type GlobalOptions struct {
	JSON    bool
	NoColor bool
	Quiet   bool
	Debug   bool
	Version string
}

type fdProvider interface {
	Fd() uintptr
}

// IsTerminal reports whether w is backed by an interactive terminal device.
func IsTerminal(w io.Writer) bool {
	if w == nil {
		return false
	}
	f, ok := w.(fdProvider)
	if !ok {
		return false
	}
	return isTerminalFd(f.Fd())
}

// ColorEnabled reports whether ANSI colors should be emitted to w.
func (o *GlobalOptions) ColorEnabled(w io.Writer) bool {
	if o != nil && o.NoColor {
		return false
	}
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	if strings.EqualFold(os.Getenv("TERM"), "dumb") {
		return false
	}
	return IsTerminal(w)
}

// Style wraps text in ansiCode and a trailing reset sequence when ColorEnabled(w) is true.
// Accepts either a full ANSI CSI sequence (e.g. "\x1b[32m") or an SGR code (e.g. "32" or "1;31").
func (o *GlobalOptions) Style(w io.Writer, ansiCode, text string) string {
	if text == "" || ansiCode == "" || !o.ColorEnabled(w) {
		return text
	}
	if strings.HasPrefix(ansiCode, "\x1b[") {
		return ansiCode + text + "\x1b[0m"
	}
	return "\x1b[" + ansiCode + "m" + text + "\x1b[0m"
}

// Debugf writes a formatted diagnostic line to errW when Debug mode is enabled.
func (o *GlobalOptions) Debugf(errW io.Writer, format string, args ...any) {
	if o == nil || !o.Debug {
		return
	}
	if errW == nil {
		errW = os.Stderr
	}
	msg := strings.TrimRight(fmt.Sprintf(format, args...), "\r\n")
	_, _ = fmt.Fprintf(errW, "[debug] %s\n", msg)
}
