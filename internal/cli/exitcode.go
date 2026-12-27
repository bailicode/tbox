package cli

import (
	"errors"
	"fmt"
	"strings"
)

const (
	ExitOK       = 0
	ExitError    = 1
	ExitUsage    = 2
	ExitConflict = 3
	ExitCanceled = 4
)

// CodedError pairs an error with a semantic process exit code.
type CodedError struct {
	Code int
	Err  error
}

func (e *CodedError) Error() string {
	if e == nil || e.Err == nil {
		return ""
	}
	return e.Err.Error()
}

func (e *CodedError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// WithExitCode wraps err with the given exit code. Returns nil if err is nil.
func WithExitCode(code int, err error) error {
	if err == nil {
		return nil
	}
	return &CodedError{
		Code: code,
		Err:  err,
	}
}

// NewExitErrorf formats an error and attaches the given exit code.
func NewExitErrorf(code int, format string, args ...any) error {
	return &CodedError{
		Code: code,
		Err:  fmt.Errorf(format, args...),
	}
}

// ExitCode extracts the semantic exit code from err, mapping Cobra usage errors
// to ExitUsage and defaulting to ExitError for other non-nil errors.
func ExitCode(err error) int {
	if err == nil {
		return ExitOK
	}
	var ce *CodedError
	if errors.As(err, &ce) && ce != nil {
		if ce.Code < 0 {
			return ExitError
		}
		return ce.Code
	}
	if isCobraUsageError(err.Error()) {
		return ExitUsage
	}
	return ExitError
}

func isCobraUsageError(msg string) bool {
	s := strings.TrimSpace(msg)
	if s == "" {
		return false
	}
	prefixes := []string{
		"unknown command ",
		"unknown flag:",
		"unknown shorthand flag:",
		"flag needs an argument:",
		"bad flag syntax:",
		"invalid argument ",
		"accepts ",
		"requires at least ",
		"only accepts ",
		"required flag(s) ",
		"unknown help topic",
		"if any flags in the group ",
		"at least one of the flags in the group ",
		"none of the flags in the group ",
	}
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	if strings.Contains(s, "arg(s), received ") || strings.Contains(s, "arg(s), only received ") {
		return true
	}
	return false
}
