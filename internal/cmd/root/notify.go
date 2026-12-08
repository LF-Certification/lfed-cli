package root

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"go.ed.linuxfoundation.org/lfed/internal/cmdutil"
	"go.ed.linuxfoundation.org/lfed/sdk/output"
)

// notifyUpdate prints a notice on stderr when a newer release exists.
//
// It runs before the command, not after: a plugin command replaces the lfed
// process, so no code runs after it. It prints only to a person: stdout and
// stderr MUST be terminals and the output MUST NOT be structured.
// LFED_NO_UPDATE_NOTIFIER disables it.
func notifyUpdate(cmd *cobra.Command, f *cmdutil.Factory) {
	ios := f.IOStreams
	if !ios.IsStdoutTTY() || !ios.IsStderrTTY() || os.Getenv("LFED_NO_UPDATE_NOTIFIER") != "" {
		return
	}
	if mode, err := output.ParseMode(f.OutputFlag); err != nil || mode.Structured() || f.JQ != "" {
		return
	}
	if cmd.Name() == "update" && cmd.Parent() == cmd.Root() {
		return
	}
	latest, err := f.Updater.NewerRelease(cmd.Context(), f.Version)
	if err != nil {
		f.Debugf("%v", err)
	}
	if latest == "" {
		return
	}
	cs := ios.ErrColorScheme()
	fmt.Fprintf(ios.ErrOut, "A new release of lfed is available: %s → %s\nRun \"lfed update\" to install it.\n\n",
		cs.Cyan(f.Version), cs.Cyan(latest))
}
