package root

import (
	"context"

	"github.com/spf13/cobra"

	authcmd "go.ed.linuxfoundation.org/lfed/internal/cmd/auth"
	contextcmd "go.ed.linuxfoundation.org/lfed/internal/cmd/context"
	doctorcmd "go.ed.linuxfoundation.org/lfed/internal/cmd/doctor"
	plugincmd "go.ed.linuxfoundation.org/lfed/internal/cmd/plugin"
	updatecmd "go.ed.linuxfoundation.org/lfed/internal/cmd/update"
	"go.ed.linuxfoundation.org/lfed/internal/cmd/version"
	"go.ed.linuxfoundation.org/lfed/internal/cmdutil"
	"go.ed.linuxfoundation.org/lfed/internal/contexts"
	"go.ed.linuxfoundation.org/lfed/internal/pluginmgr"
	"go.ed.linuxfoundation.org/lfed/sdk/jq"
	"go.ed.linuxfoundation.org/lfed/sdk/usage"
)

func Run(ctx context.Context, f *cmdutil.Factory, args []string) error {
	return usage.Execute(ctx, NewCmd(f), args)
}

func NewCmd(f *cmdutil.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "lfed",
		Short: "Work with the education platform from the command line",
		Long: cmdutil.Long(`
			Work with the education platform from the command line.

			The core commands manage contexts, credentials and plugins. Plugins
			add the platform commands. Run "lfed help plugins" for the plugin
			model.

			A command prints its result on stdout and everything else on
			stderr. --json prints the result as JSON, and an error as JSON on
			stderr. "lfed help --json" prints the command tree and the exit
			codes for a program.
		`),
		Example: cmdutil.Examples(`
			# Select the deployment context
			$ lfed context use dev

			# Log in
			$ lfed auth login

			# Install a plugin from the plugin catalog
			$ lfed plugin install monkeysay

			# Run a plugin command
			$ lfed monkeysay "hello"

			# Read a result in a script
			$ lfed plugin list --json
		`),
		SilenceUsage:     true,
		SilenceErrors:    true,
		TraverseChildren: true,
		Version:          f.Version,
	}
	cmd.SetIn(f.IOStreams.In)
	cmd.SetOut(f.IOStreams.Out)
	cmd.SetErr(f.IOStreams.ErrOut)
	cmd.SetVersionTemplate(version.Text(f.Version) + "\n")
	cmd.PersistentPreRunE = func(c *cobra.Command, _ []string) error {
		// A mistake in --jq MUST fail before the command changes anything.
		if f.JQ != "" {
			if err := jq.Validate(f.JQ); err != nil {
				return usage.Error(c, err)
			}
		}
		if f.NoColor {
			f.IOStreams.SetColorEnabled(false)
		}
		notifyUpdate(c, f)
		return nil
	}

	pf := cmd.PersistentFlags()
	pf.StringVarP(&f.ContextFlag, "context", "c", "", "Deployment context: dev, staging or prod. Overrides LFED_CONTEXT and the config file.")
	pf.BoolVar(&f.JSON, "json", false, "Print the result as JSON on stdout, and an error as JSON on stderr.")
	pf.StringVar(&f.JQ, "jq", "", "Filter the JSON result with a jq expression. Implies --json.")
	pf.BoolVarP(&f.Quiet, "quiet", "q", false, "Print errors only on stderr.")
	pf.BoolVarP(&f.Debug, "verbose", "v", f.Debug, "Print debug detail on stderr. Overrides --quiet.")
	pf.BoolVar(&f.NoColor, "no-color", false, "Disable colour.")
	_ = cmd.RegisterFlagCompletionFunc("context", func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
		return contexts.Names(), cobra.ShellCompDirectiveNoFileComp
	})

	cmd.AddGroup(&cobra.Group{ID: "core", Title: "Available Commands:"})
	cmd.SetHelpCommandGroupID("core")
	cmd.SetCompletionCommandGroupID("core")
	for _, c := range []*cobra.Command{
		version.NewCmd(f),
		contextcmd.NewCmd(f),
		authcmd.NewCmd(f),
		plugincmd.NewCmd(f),
		updatecmd.NewCmd(f),
		doctorcmd.NewCmd(f),
	} {
		c.GroupID = "core"
		cmd.AddCommand(c)
	}
	cmd.AddCommand(helpTopics()...)

	plugins, err := pluginmgr.List()
	if err != nil {
		f.Debugf("list plugins: %v", err)
	}
	if len(plugins) > 0 {
		cmd.AddGroup(&cobra.Group{ID: "plugin", Title: "Plugins:"})
	}
	for _, p := range plugins {
		cmd.AddCommand(pluginStub(f, p))
	}

	installHelp(cmd, f)
	usage.Apply(cmd)
	return cmd
}

func pluginStub(f *cmdutil.Factory, p pluginmgr.Installed) *cobra.Command {
	name := p.Manifest.Name
	return &cobra.Command{
		Use:                name,
		Short:              p.Manifest.Summary,
		GroupID:            "plugin",
		Annotations:        map[string]string{usage.KindAnnotation: "plugin"},
		DisableFlagParsing: true,
		SilenceUsage:       true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return pluginmgr.Run(cmd.Context(), f, name, args)
		},
		ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			words, directive, err := pluginmgr.Complete(cmd.Context(), f, name, append(args, toComplete))
			if err != nil {
				cobra.CompErrorln(err.Error())
			}
			return words, directive
		},
	}
}
