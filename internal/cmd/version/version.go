package version

import (
	"fmt"

	"github.com/spf13/cobra"

	"go.ed.linuxfoundation.org/lfed/internal/build"
	"go.ed.linuxfoundation.org/lfed/internal/cmdutil"
	"go.ed.linuxfoundation.org/lfed/sdk/usage"
)

type result struct {
	Version  string `json:"version"`
	Commit   string `json:"commit,omitempty"`
	Platform string `json:"platform"`
}

// Text returns the line that "lfed version" and "lfed --version" print. A
// bug report needs all three facts.
func Text(version string) string {
	if commit := build.Commit(); commit != "" {
		return fmt.Sprintf("lfed %s (commit %s, %s)", version, commit, build.Platform())
	}
	return fmt.Sprintf("lfed %s (%s)", version, build.Platform())
}

func NewCmd(f *cmdutil.Factory) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the lfed version, commit and platform",
		Example: cmdutil.Examples(`
			$ lfed version

			# Print only the version number
			$ lfed version --jq .version
		`),
		Args: usage.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if p := f.Printer(); p.Mode.Structured() {
				return p.PrintValue(result{Version: f.Version, Commit: build.Commit(), Platform: build.Platform()})
			}
			_, err := fmt.Fprintln(f.IOStreams.Out, Text(f.Version))
			return err
		},
	}
}
