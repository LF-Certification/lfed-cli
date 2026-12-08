package root

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"go.ed.linuxfoundation.org/lfed/internal/cmd/version"
	"go.ed.linuxfoundation.org/lfed/internal/cmdutil"
	"go.ed.linuxfoundation.org/lfed/internal/pluginmgr"
	"go.ed.linuxfoundation.org/lfed/sdk/clierr"
	"go.ed.linuxfoundation.org/lfed/sdk/usage"
)

const (
	DocsURL   = "https://github.com/LF-Certification/lfed-cli#readme"
	IssuesURL = "https://github.com/LF-Certification/lfed-cli/issues"
)

// usageTemplate is the SDK template, which plugins use too, and two lines
// that name the documentation and the issue tracker.
const usageTemplate = usage.Template + `
Learn more:   ` + DocsURL + `
Report a bug: ` + IssuesURL + `
`

// rootDocument is what "lfed help --json" prints: the command tree, the
// version, and the exit code contract.
type rootDocument struct {
	*usage.Command
	Version   string         `json:"version"`
	ExitCodes []clierr.Entry `json:"exit_codes"`
}

// installHelp sets the help text, the help command and the JSON help of
// the tree under root. Call it after every command is added.
func installHelp(root *cobra.Command, f *cmdutil.Factory) {
	root.SetUsageTemplate(usageTemplate)
	help := newHelpCmd(f)
	help.GroupID = "core"
	root.SetHelpCommand(help)
	root.InitDefaultHelpCmd()
	root.InitDefaultCompletionCmd()
	for _, c := range root.Commands() {
		if c.Name() == "completion" {
			c.Short = "Generate a shell completion script"
		}
	}
	root.InitDefaultVersionFlag()
	root.Flags().Lookup("version").Usage = "Print the lfed version, commit and platform."
	installDisplayFlags(root)

	textHelp := root.HelpFunc()
	usage.SetHelpFunc(root, func(c *cobra.Command, args []string) error {
		if parent := displayParent(c); parent != nil {
			c = parent
			if showVersion, _ := c.Flags().GetBool("version"); c == root && showVersion {
				_, err := fmt.Fprintln(c.OutOrStdout(), version.Text(f.Version))
				return err
			}
		}
		if !f.WantsJSON() {
			textHelp(c, args)
			return nil
		}
		schema := usage.Schema(c)
		if c == root {
			return f.Printer().PrintValue(rootDocument{Command: schema, Version: f.Version, ExitCodes: clierr.Table})
		}
		return f.Printer().PrintValue(schema)
	})
}

func installDisplayFlags(cmd *cobra.Command) {
	if !cmd.DisableFlagParsing {
		cmd.InitDefaultHelpFlag()
		cmd.Flags().Lookup("help").Usage = "Show help for this command. With --json, print it as JSON."
	}
	if cmd.HasParent() {
		validate := cmd.Args
		cmd.Args = func(c *cobra.Command, args []string) error {
			// Cobra parses parent flags during traversal but checks only the selected command's display flags.
			if displayParent(c) != nil {
				return pflag.ErrHelp
			}
			if validate != nil {
				return validate(c, args)
			}
			return nil
		}
	}
	for _, c := range cmd.Commands() {
		installDisplayFlags(c)
	}
}

func displayParent(cmd *cobra.Command) *cobra.Command {
	for p := cmd.Parent(); p != nil; p = p.Parent() {
		for _, name := range []string{"help", "version"} {
			if p.Flags().Changed(name) {
				if on, _ := p.Flags().GetBool(name); on {
					return p
				}
			}
		}
	}
	return nil
}

func newHelpCmd(f *cmdutil.Factory) *cobra.Command {
	return &cobra.Command{
		Use:   "help [<command>...]",
		Short: "Show help for a command or a help topic",
		Long: cmdutil.Long(`
			Show help for a command or a help topic.

			"lfed help <command>" and "lfed <command> --help" print the same
			text. With --json they print the command, its flags and its
			subcommands as JSON. "lfed help --json" prints the whole command
			tree, the lfed version and the exit codes: a program reads it to
			learn what lfed can do.

			For a plugin, lfed runs the plugin with --help.
		`),
		Example: cmdutil.Examples(`
			# Help for one command
			$ lfed help plugin install

			# A help topic
			$ lfed help exit-codes

			# The command tree for a program
			$ lfed help --json
		`),
		ValidArgsFunction: func(c *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			target, rest, err := c.Root().Find(args)
			if err != nil || len(rest) > 0 {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			var names []string
			for _, sub := range target.Commands() {
				if (sub.IsAvailableCommand() || sub.IsAdditionalHelpTopicCommand()) && strings.HasPrefix(sub.Name(), toComplete) {
					names = append(names, sub.Name()+"\t"+sub.Short)
				}
			}
			return names, cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(c *cobra.Command, args []string) error {
			target, rest, err := c.Root().Find(args)
			if err == nil && target.Annotations[usage.KindAnnotation] == "plugin" {
				return pluginmgr.Run(c.Context(), f, target.Name(), append(rest, "--help"))
			}
			if err != nil || len(rest) > 0 {
				// The help of the deepest command that exists lists the
				// names that are valid there.
				if target == nil {
					target = c.Root()
				}
				return usage.Errorf(target, "unknown help topic %q", strings.Join(args, " "))
			}
			return target.Help()
		},
	}
}
