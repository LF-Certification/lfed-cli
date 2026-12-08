package iostreams

import (
	"bytes"
	"io"
	"os"
	"runtime"

	"golang.org/x/term"
)

type IOStreams struct {
	In     io.Reader
	Out    io.Writer
	ErrOut io.Writer

	stdinTTY  bool
	stdoutTTY bool
	stderrTTY bool
	colorOut  bool
	colorErr  bool
}

func System() *IOStreams {
	s := &IOStreams{
		In:        os.Stdin,
		Out:       os.Stdout,
		ErrOut:    os.Stderr,
		stdinTTY:  isTerminal(os.Stdin),
		stdoutTTY: isTerminal(os.Stdout),
		stderrTTY: isTerminal(os.Stderr),
	}
	s.colorOut = envColorEnabled(s.stdoutTTY)
	s.colorErr = envColorEnabled(s.stderrTTY)
	return s
}

func Test() (*IOStreams, *bytes.Buffer, *bytes.Buffer, *bytes.Buffer) {
	in := &bytes.Buffer{}
	out := &bytes.Buffer{}
	errOut := &bytes.Buffer{}
	return &IOStreams{In: in, Out: out, ErrOut: errOut}, in, out, errOut
}

func (s *IOStreams) IsStdinTTY() bool  { return s.stdinTTY }
func (s *IOStreams) IsStdoutTTY() bool { return s.stdoutTTY }
func (s *IOStreams) IsStderrTTY() bool { return s.stderrTTY }

func (s *IOStreams) SetStdinTTY(v bool)  { s.stdinTTY = v }
func (s *IOStreams) SetStdoutTTY(v bool) { s.stdoutTTY = v }
func (s *IOStreams) SetStderrTTY(v bool) { s.stderrTTY = v }

// ColorEnabled reports whether text for Out takes colour.
func (s *IOStreams) ColorEnabled() bool { return s.colorOut }

// ErrColorEnabled reports whether text for ErrOut takes colour.
func (s *IOStreams) ErrColorEnabled() bool { return s.colorErr }

// SetColorEnabled sets colour for Out and ErrOut.
func (s *IOStreams) SetColorEnabled(v bool) { s.colorOut, s.colorErr = v, v }

// ColorScheme colours text for Out. Use ErrColorScheme for text that goes
// to ErrOut: each stream can be a terminal while the other is not.
func (s *IOStreams) ColorScheme() *ColorScheme {
	return &ColorScheme{enabled: s.colorOut}
}

// ErrColorScheme colours text for ErrOut.
func (s *IOStreams) ErrColorScheme() *ColorScheme {
	return &ColorScheme{enabled: s.colorErr}
}

// isTerminal asks the terminal driver. A file mode check is not enough:
// /dev/null is a character device and is not a terminal.
func isTerminal(f *os.File) bool {
	return term.IsTerminal(int(f.Fd())) // #nosec G115 -- a file descriptor fits in int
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
