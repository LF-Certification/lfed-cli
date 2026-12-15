// Package clierr defines the error codes and exit codes that lfed and its
// plugins share.
package clierr

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// Code is the stable name of a failure class. The JSON error form carries
// it in "code". Each Code maps to one exit code.
type Code string

const (
	General      Code = "ERROR"
	Usage        Code = "USAGE"
	AuthRequired Code = "AUTH_REQUIRED"
	NotFound     Code = "NOT_FOUND"
	Conflict     Code = "CONFLICT"
	Untrusted    Code = "UNTRUSTED"
)

// Exit codes. You MUST NOT renumber them: scripts branch on the numbers.
// lfed reserves 7 to 9 for shared codes. A plugin MUST use ExitPluginMin
// or more for an exit code of its own.
const (
	ExitOK        = 0
	ExitError     = 1
	ExitUsage     = 2
	ExitAuth      = 3
	ExitNotFound  = 4
	ExitConflict  = 5
	ExitUntrusted = 6
	ExitPluginMin = 10
	ExitSIGINT    = 130
	ExitSIGTERM   = 143
)

// Entry is one row of the exit code table.
type Entry struct {
	Exit int `json:"exit"`
	// Code is empty for an exit code that has no error form.
	Code    Code   `json:"code,omitempty"`
	Meaning string `json:"meaning"`
}

// Table is the exit code contract. "lfed help exit-codes" and
// "lfed help --json" print it.
var Table = []Entry{
	{ExitOK, "", "Success. An empty result is a success."},
	{ExitError, General, "An error with no code of its own, such as a network failure."},
	{ExitUsage, Usage, "A usage error: an unknown command or flag, a bad argument."},
	{ExitAuth, AuthRequired, "A login is missing or expired, or a service denied access."},
	{ExitNotFound, NotFound, "The named thing does not exist: a plugin, a release, a resource."},
	{ExitConflict, Conflict, "The current state blocks the command."},
	{ExitUntrusted, Untrusted, "A signature or checksum check failed. Do not retry."},
	{ExitSIGINT, "", "SIGINT stopped the command."},
	{ExitSIGTERM, "", "SIGTERM stopped the command."},
}

// ExitCode returns the exit code of c.
func (c Code) ExitCode() int {
	for _, e := range Table {
		if e.Code == c && c != "" {
			return e.Exit
		}
	}
	return ExitError
}

// CodeForExit returns the Code of an exit code, and General for an exit
// code that has none.
func CodeForExit(exit int) Code {
	for _, e := range Table {
		if e.Exit == exit && e.Code != "" {
			return e.Code
		}
	}
	return General
}

// Error is an error with a Code, an optional command that corrects the
// failure, and whether the caller MAY retry it.
type Error struct {
	Code Code
	Err  error
	// Run is a command line that corrects the failure. It MAY be empty.
	Run string
	// Retryable reports whether retrying the command may succeed.
	Retryable bool
}

// New returns an Error with the message msg.
func New(code Code, msg string) *Error {
	return &Error{Code: code, Err: errors.New(msg)}
}

// Errorf returns an Error with a formatted message. %w wraps an error.
func Errorf(code Code, format string, args ...any) *Error {
	return &Error{Code: code, Err: fmt.Errorf(format, args...)}
}

// Wrap gives err the Code code. It returns nil when err is nil.
func Wrap(code Code, err error) error {
	if err == nil {
		return nil
	}
	return &Error{Code: code, Err: err}
}

// WithRun returns a copy of e that names the command that corrects it.
func (e *Error) WithRun(command string) *Error {
	c := *e
	c.Run = command
	return &c
}

// WithRetryable returns a copy of e with Retryable set to retryable.
func (e *Error) WithRetryable(retryable bool) *Error {
	c := *e
	c.Retryable = retryable
	return &c
}

func (e *Error) Error() string { return e.Err.Error() }

func (e *Error) Unwrap() error { return e.Err }

// ErrorCode, FixCommand, and IsRetryable let CodeOf, RunOf, and RetryableOf
// read e. Another error type MAY implement any of them.
func (e *Error) ErrorCode() Code { return e.Code }

func (e *Error) FixCommand() string { return e.Run }

func (e *Error) IsRetryable() bool { return e.Retryable }

// CodeOf returns the Code of err, and General when err has none. For the
// result of errors.Join it returns General unless all errors agree.
func CodeOf(err error) Code {
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		errs := joined.Unwrap()
		if len(errs) == 0 {
			return General
		}
		code := CodeOf(errs[0])
		for _, e := range errs[1:] {
			if CodeOf(e) != code {
				return General
			}
		}
		return code
	}
	var coded interface{ ErrorCode() Code }
	if errors.As(err, &coded) {
		return coded.ErrorCode()
	}
	return General
}

// RunOf returns the command that corrects err, or "".
func RunOf(err error) string {
	var fixable interface{ FixCommand() string }
	if errors.As(err, &fixable) {
		return fixable.FixCommand()
	}
	return ""
}

// RetryableOf reports whether retrying the command that returned err may
// succeed. For the result of errors.Join it returns true only when all
// errors are retryable.
func RetryableOf(err error) bool {
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		errs := joined.Unwrap()
		if len(errs) == 0 {
			return false
		}
		for _, e := range errs {
			if !RetryableOf(e) {
				return false
			}
		}
		return true
	}
	var retryable interface{ IsRetryable() bool }
	if errors.As(err, &retryable) {
		return retryable.IsRetryable()
	}
	return false
}

// ExitCode returns the exit code for err, and ExitOK for nil.
func ExitCode(err error) int {
	if err == nil {
		return ExitOK
	}
	return CodeOf(err).ExitCode()
}

type envelope struct {
	Error body `json:"error"`
}

type body struct {
	Code      Code   `json:"code"`
	ExitCode  int    `json:"exit_code"`
	Message   string `json:"message"`
	Run       string `json:"run,omitempty"`
	Retryable bool   `json:"retryable"`
}

// Print writes err to w. The plain form is "<name>: <message>" and, when
// err names a command, a second line "run: <command>". The JSON form is
// one line: {"error":{"code":...,"exit_code":...,"message":...,"run":...,"retryable":...}}.
func Print(w io.Writer, name string, err error, asJSON bool) {
	run := RunOf(err)
	if asJSON {
		var line bytes.Buffer
		enc := json.NewEncoder(&line)
		enc.SetEscapeHTML(false)
		_ = enc.Encode(envelope{Error: body{
			Code:      CodeOf(err),
			ExitCode:  ExitCode(err),
			Message:   err.Error(),
			Run:       run,
			Retryable: RetryableOf(err),
		}})
		_, _ = w.Write(line.Bytes())
		return
	}
	fmt.Fprintf(w, "%s: %v\n", name, err)
	if run != "" {
		fmt.Fprintf(w, "run: %s\n", run)
	}
}
