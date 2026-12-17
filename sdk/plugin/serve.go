package plugin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"go.ed.linuxfoundation.org/lfed/sdk/clierr"
	"go.ed.linuxfoundation.org/lfed/sdk/config"
	"go.ed.linuxfoundation.org/lfed/sdk/iostreams"
	"go.ed.linuxfoundation.org/lfed/sdk/jq"
	"go.ed.linuxfoundation.org/lfed/sdk/output"
	"go.ed.linuxfoundation.org/lfed/sdk/usage"
)

func Serve(root *cobra.Command, m Manifest) {
	ctx, signalExit, stop := clierr.WithSignals(context.Background())
	code := run(ctx, root, m, os.Args[1:])
	if signal := signalExit(); signal != 0 && code == clierr.ExitSIGINT {
		code = signal
	}
	stop()
	os.Exit(code)
}

func run(ctx context.Context, root *cobra.Command, m Manifest, args []string) (code int) {
	invokedArgs := args
	defer func() {
		if v := recover(); v != nil {
			invoked, binary := crashNames(m, root)
			reportCrash(root.ErrOrStderr(), v, invoked, binary, m, invokedArgs, verboseRequested(root.PersistentFlags()), debug.Stack())
			code = clierr.ExitError
		}
	}()
	Prepare(root, m)
	exec := root
	if os.Getenv("LFED_REEXEC") != "" {
		exec, args = mount(root, m.Name, args)
	}
	err := usage.Execute(ctx, exec, args)
	if err == nil {
		return clierr.ExitOK
	}
	if ctx.Err() != nil && errors.Is(err, context.Canceled) {
		return clierr.ExitSIGINT
	}
	code = Fail(root, err)
	if code != clierr.ExitUsage && ctx.Err() != nil {
		return clierr.ExitSIGINT
	}
	return code
}

func crashNames(m Manifest, root *cobra.Command) (invoked, binary string) {
	if m.Name == "" {
		name := root.Name()
		if name == "" {
			name = "the plugin"
		}
		return name, name
	}
	binary = "lfed-" + m.Name
	if os.Getenv("LFED_REEXEC") != "" {
		return "lfed " + m.Name, binary
	}
	return binary, binary
}

func verboseRequested(flags *pflag.FlagSet) bool {
	if f := flags.Lookup("verbose"); f != nil && f.Changed {
		on, _ := flags.GetBool("verbose")
		return on
	}
	return os.Getenv("LFED_DEBUG") != ""
}

func reportCrash(w io.Writer, panicValue any, invoked, binary string, m Manifest, args []string, verbose bool, stack []byte) {
	ver := m.Version
	if ver == "" {
		ver = "unknown"
	}
	fmt.Fprintf(w, "%s: internal error: %v\n", invoked, panicValue)
	fmt.Fprintf(w, "This is a bug in %s, not a mistake in the command.\n", binary)
	fmt.Fprintf(w, "version: %s %s\n", binary, ver)
	fmt.Fprintf(w, "command: %s\n", strings.Join(append([]string{invoked}, args...), " "))
	if m.IssuesURL != "" {
		fmt.Fprintf(w, "report:  %s\n", m.IssuesURL)
	}
	if verbose {
		fmt.Fprintf(w, "\n%s", stack)
	} else {
		fmt.Fprintln(w, "Run the command again with --verbose for the stack trace.")
	}
}

// Fail prints err on the error stream of cmd, as Serve does for an error
// that a command returns, and returns the exit code for err. A command
// that calls os.Exit itself uses it: os.Exit(plugin.Fail(cmd, err)).
func Fail(cmd *cobra.Command, err error) int {
	clierr.Print(cmd.ErrOrStderr(), prefix(cmd), err, wantsJSON(cmd))
	return clierr.ExitCode(err)
}

// prefix is the name that starts an error line: "lfed <name>" under lfed,
// and the binary name "lfed-<name>" for a plugin that runs alone.
func prefix(cmd *cobra.Command) string {
	root := pluginRoot(cmd)
	if root.HasParent() {
		return "lfed " + root.Name()
	}
	return root.Name()
}

// wantsJSON reads --json and --jq from the plugin root of cmd. The flags
// are persistent on that root, which is below "lfed" under the host.
func wantsJSON(cmd *cobra.Command) bool {
	flags := pluginRoot(cmd).PersistentFlags()
	return jsonRequested(flags) || jqExpression(flags) != ""
}

func pluginRoot(cmd *cobra.Command) *cobra.Command {
	root := cmd.Root()
	if root.Name() != "lfed" {
		return root
	}
	for c := cmd; c.HasParent(); c = c.Parent() {
		if c.Parent() == root {
			return c
		}
	}
	for _, c := range root.Commands() {
		if c.PersistentFlags().Lookup("json") != nil {
			return c
		}
	}
	return root
}

// The flag value wins when the user gave the flag. Otherwise the value
// that lfed passed applies. The flag defaults do not come from the
// environment: the help text and --help --json would change with it.
func jsonRequested(flags *pflag.FlagSet) bool {
	if f := flags.Lookup("json"); f != nil && f.Changed {
		on, _ := flags.GetBool("json")
		return on
	}
	mode, err := output.ParseMode(os.Getenv("LFED_OUTPUT"))
	return err == nil && mode == output.JSON
}

func jqExpression(flags *pflag.FlagSet) string {
	expr, _ := flags.GetString("jq")
	if f := flags.Lookup("jq"); f != nil && !f.Changed && os.Getenv("LFED_JQ") != "" {
		return os.Getenv("LFED_JQ")
	}
	return expr
}

// mount puts root under a parent named "lfed", so help, errors and shell
// completion read as the user typed the command: "lfed <name> ...". cobra
// gives its help command to the parent only, so mount adds one to root.
func mount(root *cobra.Command, name string, args []string) (*cobra.Command, []string) {
	if _, positional, ok := strings.Cut(root.Use, " "); ok {
		root.Use = name + " " + positional
	} else {
		root.Use = name
	}
	parent := &cobra.Command{Use: "lfed", SilenceUsage: true, SilenceErrors: true}
	parent.SetFlagErrorFunc(usage.Error)
	parent.SetIn(root.InOrStdin())
	parent.SetOut(root.OutOrStdout())
	parent.SetErr(root.ErrOrStderr())
	parent.AddCommand(root)
	root.AddCommand(newHelpCmd(root))
	if len(args) > 0 && (args[0] == cobra.ShellCompRequestCmd || args[0] == cobra.ShellCompNoDescRequestCmd) {
		return parent, append([]string{args[0], name}, args[1:]...)
	}
	return parent, append([]string{name}, args...)
}

// newHelpCmd is "help [command]" for the tree under root. It reports an
// unknown name as a usage error; the cobra help command prints the root
// help for one.
func newHelpCmd(root *cobra.Command) *cobra.Command {
	return &cobra.Command{
		Use:   "help [command]",
		Short: "Show help for a command",
		RunE: func(c *cobra.Command, args []string) error {
			target, rest, err := root.Find(args)
			if err != nil || len(rest) > 0 {
				// The help of the deepest command that exists lists the
				// names that are valid there.
				if target == nil {
					target = root
				}
				return usage.Errorf(target, "unknown help topic %q", strings.Join(args, " "))
			}
			target.InitDefaultHelpFlag()
			return target.Help()
		},
	}
}

const runtimeBoundAnnotation = "lfed.runtime_bound"

// RuntimeFrom resolves the per-invocation Runtime for cmd from its parsed
// persistent flags, falling back to the lfed environment variables.
func RuntimeFrom(cmd *cobra.Command) config.Runtime {
	flags := pluginRoot(cmd).PersistentFlags()
	verbose := verboseRequested(flags)
	quiet := !verbose && quietRequested(flags)
	noColor := noColorRequested(flags)
	jqExpr := jqExpression(flags)
	jsonOut := jsonRequested(flags) || jqExpr != ""
	return config.Runtime{
		Verbose: verbose,
		Quiet:   quiet,
		NoColor: noColor,
		JSON:    jsonOut,
		JQ:      jqExpr,
	}
}

func quietRequested(flags *pflag.FlagSet) bool {
	if f := flags.Lookup("quiet"); f != nil && f.Changed {
		on, _ := flags.GetBool("quiet")
		return on
	}
	return os.Getenv("LFED_QUIET") != ""
}

func noColorRequested(flags *pflag.FlagSet) bool {
	if f := flags.Lookup("no-color"); f != nil && f.Changed {
		on, _ := flags.GetBool("no-color")
		return on
	}
	return false
}

// IOStreams returns the per-invocation IOStreams for cmd, reusing any
// IOStreams attached to cmd.Context() and applying --no-color to that
// instance without touching package-global state.
func IOStreams(cmd *cobra.Command) *iostreams.IOStreams {
	ios, ok := iostreams.FromContext(cmd.Context())
	if !ok {
		ios = iostreams.FromStreams(cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr())
	}
	if RuntimeFrom(cmd).NoColor {
		ios.SetNoColor(true)
	}
	return ios
}

func bindRuntime(cmd *cobra.Command) {
	rt := RuntimeFrom(cmd)
	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	ctx = config.WithRuntime(ctx, rt)
	ios, ok := iostreams.FromContext(ctx)
	if !ok {
		ios = iostreams.FromStreams(cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr())
	}
	if rt.NoColor {
		ios.SetNoColor(true)
	}
	ctx = iostreams.WithContext(ctx, ios)
	cmd.SetContext(ctx)
}

func wrapPersistentPreRun(cmd *cobra.Command, always bool) {
	if cmd.Annotations != nil && cmd.Annotations[runtimeBoundAnnotation] == "true" {
		return
	}
	if always || cmd.PersistentPreRunE != nil || cmd.PersistentPreRun != nil {
		prevE := cmd.PersistentPreRunE
		prev := cmd.PersistentPreRun
		cmd.PersistentPreRun = nil
		cmd.PersistentPreRunE = func(c *cobra.Command, args []string) error {
			bindRuntime(c)
			if prevE != nil {
				return prevE(c, args)
			}
			if prev != nil {
				prev(c, args)
			}
			return nil
		}
		if cmd.Annotations == nil {
			cmd.Annotations = map[string]string{}
		}
		cmd.Annotations[runtimeBoundAnnotation] = "true"
	}
	for _, child := range cmd.Commands() {
		wrapPersistentPreRun(child, false)
	}
}

// Prepare adds the flags and behaviour that every plugin shares with lfed.
// Serve calls it. A test that runs the command tree itself MUST call it.
//
// The flags are --json, --jq, --quiet, --verbose and --no-color. They have
// no short form here: a plugin command MAY use -q or -v for a flag of its
// own. lfed passes the values that the user gave before the plugin name in
// LFED_OUTPUT, LFED_JQ, LFED_QUIET, LFED_DEBUG and NO_COLOR.
//
// --quiet, --verbose, --no-color, --json and --jq are attached to the command
// context as a per-invocation config.Runtime and *iostreams.IOStreams before
// a command runs. Read them via plugin.RuntimeFrom(cmd), plugin.IOStreams(cmd),
// config.RuntimeFromContext(ctx), or iostreams.FromContext(ctx).
func Prepare(root *cobra.Command, m Manifest) {
	root.SilenceUsage = true
	root.SilenceErrors = true
	if root.Use == "" {
		root.Use = "lfed-" + m.Name
	}
	pf := root.PersistentFlags()
	if pf.Lookup("json") == nil {
		pf.Bool("json", false, "Print the result as JSON on stdout.")
	}
	if pf.Lookup("jq") == nil {
		pf.String("jq", "", "Filter the JSON result with a jq expression. Implies --json.")
	}
	if pf.Lookup("quiet") == nil {
		pf.Bool("quiet", false, "Print errors only on stderr.")
	}
	if pf.Lookup("verbose") == nil {
		pf.Bool("verbose", false, "Print debug detail on stderr. Overrides --quiet.")
	}
	if pf.Lookup("no-color") == nil {
		pf.Bool("no-color", false, "Disable colour.")
	}

	// --help --json prints the command tree for a program. It comes from
	// the same tree as the help text.
	root.SetUsageTemplate(usage.Template)
	textHelp := root.HelpFunc()
	usage.SetHelpFunc(root, func(c *cobra.Command, args []string) error {
		p, err := Printer(c)
		if err != nil {
			return err
		}
		if p.Mode.Structured() {
			return p.PrintValue(usage.Schema(c))
		}
		textHelp(c, args)
		return nil
	})
	root.SetHelpCommand(newHelpCmd(root))
	root.AddCommand(newMetadataCmd(m))
	wrapPersistentPreRun(root, true)
	usage.Apply(root)
}

func newMetadataCmd(m Manifest) *cobra.Command {
	return &cobra.Command{
		Use:    "__metadata",
		Hidden: true,
		Args:   usage.NoArgs,
		// lfed reads the manifest at install. A hook of the plugin root,
		// such as a check that refuses JSON output, MUST NOT run for it.
		PersistentPreRunE: func(*cobra.Command, []string) error { return nil },
		RunE: func(cmd *cobra.Command, _ []string) error {
			m.SchemaVersion = ManifestSchemaVersion
			return output.PrintJSON(cmd.OutOrStdout(), m)
		},
	}
}

// Printer returns the printer for cmd: JSON for --json or --jq, and a table
// otherwise. It returns a usage error for a --jq expression that does not
// compile. Call it before the command does its work, so a mistake in the
// expression does not surface after a change is made.
func Printer(cmd *cobra.Command) (output.Printer, error) {
	p := output.Printer{Out: cmd.OutOrStdout(), Mode: output.Table}
	flags := cmd.Flags()
	if flags.Lookup("json") == nil || flags.Lookup("jq") == nil {
		return p, errors.New("the json and jq flags are not registered; call plugin.Serve")
	}
	p.TTY = iostreams.IsTerminal(p.Out)
	expr := jqExpression(flags)
	if expr != "" {
		if err := jq.Validate(expr); err != nil {
			return p, usage.Error(cmd, err)
		}
	}
	if jsonRequested(flags) || expr != "" {
		p.Mode = output.JSON
		p.JQ = expr
	}
	return p, nil
}
