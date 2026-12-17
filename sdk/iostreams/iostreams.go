package iostreams

import (
	"bytes"
	"context"
	"io"
	"os"
	"runtime"
	"sync/atomic"

	"golang.org/x/term"
)

var noColor atomic.Bool

// SetNoColor disables colour for every IOStreams of the process when off
// is true.
//
// Deprecated: Use (*IOStreams).SetNoColor instead. Process-global colour
// state leaks across tests and prevents parallel execution.
func SetNoColor(off bool) { noColor.Store(off) }

type IOStreams struct {
	In     io.Reader
	Out    io.Writer
	ErrOut io.Writer

	stdinTTY  bool
	stdoutTTY bool
	stderrTTY bool

	// color is nil until SetColorEnabled sets it. While it is nil, the
	// environment and the terminal state of each stream decide.
	color   *bool
	noColor bool
}

func System() *IOStreams {
	return FromStreams(os.Stdin, os.Stdout, os.Stderr)
}

// FromStreams builds an IOStreams over the given reader and writers, probing
// each stream independently for terminal status.
func FromStreams(in io.Reader, out, errOut io.Writer) *IOStreams {
	return &IOStreams{
		In:        in,
		Out:       out,
		ErrOut:    errOut,
		stdinTTY:  IsTerminal(in),
		stdoutTTY: IsTerminal(out),
		stderrTTY: IsTerminal(errOut),
	}
}

type contextKey struct{}

// WithContext returns a child context carrying s.
func WithContext(ctx context.Context, s *IOStreams) context.Context {
	return context.WithValue(ctx, contextKey{}, s)
}

// FromContext returns the IOStreams stored in ctx, if any.
func FromContext(ctx context.Context) (*IOStreams, bool) {
	if ctx == nil {
		return nil, false
	}
	s, ok := ctx.Value(contextKey{}).(*IOStreams)
	return s, ok && s != nil
}

// Test returns streams over buffers. They are not terminals and take no
// colour, whatever the environment says.
func Test() (*IOStreams, *bytes.Buffer, *bytes.Buffer, *bytes.Buffer) {
	in := &bytes.Buffer{}
	out := &bytes.Buffer{}
	errOut := &bytes.Buffer{}
	s := &IOStreams{In: in, Out: out, ErrOut: errOut}
	s.SetColorEnabled(false)
	return s, in, out, errOut
}

func (s *IOStreams) IsStdinTTY() bool  { return s.stdinTTY }
func (s *IOStreams) IsStdoutTTY() bool { return s.stdoutTTY }
func (s *IOStreams) IsStderrTTY() bool { return s.stderrTTY }

func (s *IOStreams) SetStdinTTY(v bool)  { s.stdinTTY = v }
func (s *IOStreams) SetStdoutTTY(v bool) { s.stdoutTTY = v }
func (s *IOStreams) SetStderrTTY(v bool) { s.stderrTTY = v }

// ColorEnabled reports whether text for Out takes colour. It reads the
// environment at each call, so NO_COLOR set after System() applies.
func (s *IOStreams) ColorEnabled() bool { return s.colorFor(s.stdoutTTY) }

// ErrColorEnabled reports whether text for ErrOut takes colour.
func (s *IOStreams) ErrColorEnabled() bool { return s.colorFor(s.stderrTTY) }

func (s *IOStreams) colorFor(tty bool) bool {
	if s.noColor || noColor.Load() {
		return false
	}
	if s.color != nil {
		return *s.color
	}
	return envColorEnabled(tty)
}

// SetNoColor disables colour for this IOStreams instance when off is true.
// It overrides SetColorEnabled, matching the --no-color flag.
func (s *IOStreams) SetNoColor(off bool) { s.noColor = off }

// SetColorEnabled sets colour for Out and ErrOut. It overrides the
// environment and the terminal state.
func (s *IOStreams) SetColorEnabled(v bool) { s.color = &v }

// ColorScheme colours text for Out. Use ErrColorScheme for text that goes
// to ErrOut: each stream can be a terminal while the other is not.
func (s *IOStreams) ColorScheme() *ColorScheme {
	return &ColorScheme{enabled: s.ColorEnabled()}
}

// ErrColorScheme colours text for ErrOut.
func (s *IOStreams) ErrColorScheme() *ColorScheme {
	return &ColorScheme{enabled: s.ErrColorEnabled()}
}

// IsTerminal reports whether w is a terminal. It asks the terminal driver.
// A file mode check is not enough: /dev/null is a character device and is
// not a terminal.
func IsTerminal(w any) bool {
	f, ok := w.(*os.File)
	return ok && term.IsTerminal(int(f.Fd())) // #nosec G115 -- a file descriptor fits in int
}

func envColorEnabled(tty bool) bool {
	if _, set := os.LookupEnv("NO_COLOR"); set {
		return false
	}
	if os.Getenv("CLICOLOR") == "0" {
		return false
	}
	if v, set := os.LookupEnv("CLICOLOR_FORCE"); set && v != "0" {
		return true
	}
	if os.Getenv("TERM") == "dumb" {
		return false
	}
	if runtime.GOOS == "windows" {
		return false
	}
	return tty
}
