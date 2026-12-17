package plugin

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"go.ed.linuxfoundation.org/lfed/sdk/clierr"
	"go.ed.linuxfoundation.org/lfed/sdk/config"
	"go.ed.linuxfoundation.org/lfed/sdk/iostreams"
)

// ErrAborted is returned by Confirm and ConfirmCmd when the user declines
// a confirmation prompt. It exits with clierr.ExitError (1).
var ErrAborted error = clierr.New(clierr.General, "aborted")

// Confirm asks the user to confirm prompt. It returns nil when yes is set
// or the user answers y/yes. In non-interactive mode (stdin or stderr not a
// terminal, CI set, or structured JSON output via LFED_OUTPUT/LFED_JQ), it
// does not prompt and returns a usage error naming --yes.
//
// When inside a cobra RunE, prefer ConfirmCmd so --json and --jq flags passed
// after the plugin name also prevent interactive prompting.
func Confirm(ios *iostreams.IOStreams, yes bool, prompt string) error {
	return confirm(ios, yes, config.RuntimeFromEnv().WantsJSON(), prompt)
}

// ConfirmCmd asks the user to confirm prompt using the command's per-invocation
// IOStreams and Runtime. It skips prompting when yes is true and fails with a
// usage error naming --yes when non-interactive or when --json/--jq is active.
func ConfirmCmd(cmd *cobra.Command, yes bool, prompt string) error {
	return confirm(IOStreams(cmd), yes, RuntimeFrom(cmd).WantsJSON(), prompt)
}

func confirm(ios *iostreams.IOStreams, yes, structured bool, prompt string) error {
	if yes {
		return nil
	}
	if structured || !ios.CanPrompt() {
		return clierr.New(clierr.Usage, "confirmation required; pass --yes")
	}
	_, _ = fmt.Fprintf(ios.ErrOut, "%s [y/N]: ", prompt)
	line, err := ios.ReadLine()
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return nil
	}
	return ErrAborted
}
