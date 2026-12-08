package update

import (
	"github.com/spf13/cobra"

	"go.ed.linuxfoundation.org/lfed/internal/cmdutil"
	"go.ed.linuxfoundation.org/lfed/internal/selfupdate"
	"go.ed.linuxfoundation.org/lfed/sdk/output"
)

func NewCmd(f *cmdutil.Factory) *cobra.Command {
	var opts selfupdate.Options
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Update lfed to the newest release",
		Long: cmdutil.Long(`
			Replace the running lfed binary with the newest release.

			lfed downloads the release for this platform from
			github.com/LF-Certification/lfed-cli. It verifies the Sigstore
			signature of checksums.txt against the release workflow of that
			repository, then the archive against checksums.txt. lfed does not
			install a release that fails a check.

			--version installs that release, older or newer. lfed does not
			replace a build that is not a release. "lfed plugin upgrade"
			upgrades the plugins.
		`),
		Example: cmdutil.Examples(`
			# Show the update plan
			$ lfed update --dry-run

			# Update to the newest release
			$ lfed update

			# Install one release
			$ lfed update --version 0.2.0
		`),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			p, err := f.Printer()
			if err != nil {
				return err
			}
			if opts.Executable, err = f.Executable(); err != nil {
				return err
			}
			opts.Running = f.Version
			stop := f.IOStreams.StartProgress("Updating lfed")
			r, err := f.Updater.Update(cmd.Context(), opts)
			stop()
			if err != nil {
				return err
			}
			return output.PrintOne(p, r, []output.Column[selfupdate.Result]{
				{Header: "from", Value: func(r selfupdate.Result) string { return r.From }},
				{Header: "to", Value: func(r selfupdate.Result) string { return r.To }},
				{Header: "result", Value: result},
			})
		},
	}
	cmd.Flags().StringVar(&opts.Version, "version", "", "Release to install, for example 0.2.0. Default: the newest release.")
	cmd.Flags().BoolVar(&opts.DryRun, "dry-run", false, "Print the update plan. Do not install.")
	return cmd
}

func result(r selfupdate.Result) string {
	if r.Updated {
		return "updated"
	}
	return r.Note
}
