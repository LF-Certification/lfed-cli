package root

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"go.ed.linuxfoundation.org/lfed/internal/cmdutil"
	"go.ed.linuxfoundation.org/lfed/internal/selfupdate"
	"go.ed.linuxfoundation.org/lfed/sdk/usage"
)

// notifyUpdate prints a notice on stderr when a newer release exists.
//
// It runs before the command, not after: a plugin command replaces the lfed
// process, so no code runs after it. It prints only to a person: stdout and
// stderr MUST be terminals, the result MUST NOT be JSON, and --quiet MUST
// NOT be set. LFED_NO_UPDATE_NOTIFIER, LFED_NO_SELF_UPDATE or CI disables it.
//
// Help and shell completion MUST work without network access. Auth status
// MUST NOT write to disk, not even the last-update-check timestamp.
func notifyUpdate(cmd *cobra.Command, f *cmdutil.Factory) {
	ios := f.IOStreams
	if !ios.IsStdoutTTY() || !ios.IsStderrTTY() || os.Getenv("LFED_NO_UPDATE_NOTIFIER") != "" || selfupdate.Disabled() || os.Getenv("CI") != "" {
		return
	}
	if f.WantsJSON() || (f.Quiet && !f.Debug) || showsHelp(cmd) {
		return
	}
	if cmd.Name() == "update" && cmd.Parent() == cmd.Root() {
		return
	}
	if cmd.Name() == "status" && cmd.HasParent() && cmd.Parent().Name() == "auth" {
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

// showsHelp reports whether cmd prints help or serves shell completion: a
// command group, the help command, a help topic, the completion commands,
// and the hidden commands that the shell calls.
func showsHelp(cmd *cobra.Command) bool {
	if usage.IsGroup(cmd) || cmd.Name() == "help" || strings.HasPrefix(cmd.Name(), "__") {
		return true
	}
	return cmd.HasParent() && cmd.Parent().Name() == "completion"
}
