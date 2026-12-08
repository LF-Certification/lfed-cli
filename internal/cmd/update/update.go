package update

import (
	"github.com/spf13/cobra"

	"go.ed.linuxfoundation.org/lfed/internal/cmdutil"
	"go.ed.linuxfoundation.org/lfed/internal/selfupdate"
	"go.ed.linuxfoundation.org/lfed/sdk/output"
	"go.ed.linuxfoundation.org/lfed/sdk/usage"
)

func NewCmd(f *cmdutil.Factory) *cobra.Command {
	var opts selfupdate.Options
	cmd := &cobra.Command{
		Use:   "update [<version>]",
		Short: "Update lfed to the newest release, or to <version>",
		Long: cmdutil.Long(`
			Replace the running lfed binary with the newest release.

			lfed downloads the release for this platform from
			github.com/LF-Certification/lfed-cli. It verifies the Sigstore
			signature of checksums.txt against the release workflow of that
			repository, then the archive against checksums.txt. lfed does not
			install a release that fails a check: the command exits 6.

			<version> installs that release, older or newer. lfed does not
			replace a build that is not a release. "lfed plugin upgrade"
			upgrades the plugins.

			The command prints the versions and the result. The result is
			"updated", "current" or "dry run".
		`),
		Example: cmdutil.Examples(`
			# Show the update plan
			$ lfed update --dry-run

			# Update to the newest release
			$ lfed update

			# Install one release
			$ lfed update 0.5.0
		`),
		Args: usage.MaxArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var err error
			if opts.Executable, err = f.Executable(); err != nil {
				return err
			}
			if len(args) == 1 {
				opts.Version = args[0]
			}
			opts.Running = f.Version
			stop := f.StartProgress("Updating lfed")
			r, err := f.Updater.Update(cmd.Context(), opts)
			stop()
			if err != nil {
				return err
			}
			return output.PrintOne(f.Printer(), r, []output.Column[selfupdate.Result]{
				{Header: "from", Value: func(r selfupdate.Result) string { return r.From }},
				{Header: "to", Value: func(r selfupdate.Result) string { return r.To }},
				{Header: "result", Value: result},
			})
		},
	}
	cmd.Flags().BoolVar(&opts.DryRun, "dry-run", false, "Print the update plan. Do not install.")
	return cmd
}

func result(r selfupdate.Result) string {
	if r.Updated {
		return "updated"
	}
	return r.Note
}
