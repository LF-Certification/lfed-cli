package cmdutil

import (
	"context"
	"fmt"
	"os"

	"go.ed.linuxfoundation.org/lfed/internal/config"
	"go.ed.linuxfoundation.org/lfed/internal/contexts"
	"go.ed.linuxfoundation.org/lfed/internal/selfupdate"
	"go.ed.linuxfoundation.org/lfed/sdk/iostreams"
	"go.ed.linuxfoundation.org/lfed/sdk/output"
)

type Factory struct {
	IOStreams *iostreams.IOStreams

	Version string

	ContextFlag string

	// JSON and JQ are the --json and --jq flags. JQ implies JSON.
	JSON bool
	JQ   string

	// Quiet is the --quiet flag. Debug is the --verbose flag or LFED_DEBUG.
	// Debug overrides Quiet.
	Quiet bool
	Debug bool

	// NoColor is the --no-color flag.
	NoColor bool

	Config func() (*config.Config, error)

	Context func() (contexts.Context, error)

	Token func(ctx context.Context) (string, error)

	Executable func() (string, error)

	Updater *selfupdate.Client
}

func New(version string) *Factory {
	f := &Factory{
		IOStreams:  iostreams.System(),
		Version:    version,
		Debug:      os.Getenv("LFED_DEBUG") != "",
		Config:     config.Load,
		Executable: os.Executable,
		Updater:    selfupdate.NewClient(),
	}
	f.Context = func() (contexts.Context, error) {
		cfg, err := f.Config()
		if err != nil {
			return contexts.Context{}, err
		}
		return contexts.Resolve(f.ContextFlag, os.Getenv("LFED_CONTEXT"), cfg.CurrentContext)
	}
	return f
}

// WantsJSON reports whether the result and an error take the JSON form.
func (f *Factory) WantsJSON() bool { return f.JSON || f.JQ != "" }

func (f *Factory) Printer() output.Printer {
	p := output.Printer{Out: f.IOStreams.Out, Mode: output.Table, TTY: f.IOStreams.IsStdoutTTY()}
	if f.WantsJSON() {
		p.Mode = output.JSON
		p.JQ = f.JQ
	}
	return p
}

// silent reports whether lfed prints errors only on stderr.
func (f *Factory) silent() bool { return f.Quiet && !f.Debug }

// Notef prints one line for a person on stderr: a receipt, or a hint for
// an empty result. --quiet suppresses it. --json suppresses it too: the
// JSON result on stdout is the answer for a program.
func (f *Factory) Notef(format string, args ...any) {
	if f.silent() || f.WantsJSON() {
		return
	}
	fmt.Fprintf(f.IOStreams.ErrOut, format+"\n", args...)
}

// Warnf prints a warning on stderr. --quiet suppresses it.
func (f *Factory) Warnf(format string, args ...any) {
	if f.silent() {
		return
	}
	fmt.Fprintf(f.IOStreams.ErrOut, "warning: "+format+"\n", args...)
}

// Done reports the outcome of a command that changes state. With --json it
// prints result on stdout. Otherwise it prints the receipt line on stderr,
// so stdout carries a result only.
func (f *Factory) Done(result any, receipt string, args ...any) error {
	if f.WantsJSON() {
		return f.Printer().PrintValue(result)
	}
	f.Notef(receipt, args...)
	return nil
}

// StartProgress shows a spinner on stderr. --quiet suppresses it.
func (f *Factory) StartProgress(label string) (stop func()) {
	if f.silent() {
		return func() {}
	}
	return f.IOStreams.StartProgress(label)
}

func (f *Factory) Debugf(format string, args ...any) {
	if f.Debug {
		fmt.Fprintf(f.IOStreams.ErrOut, "lfed: debug: "+format+"\n", args...)
	}
}
