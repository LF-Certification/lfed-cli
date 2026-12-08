// Package usage turns command line mistakes in a cobra tree into usage
// errors: exit code 2, and a "run:" line that names the help command.
package usage

import (
	"context"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"go.ed.linuxfoundation.org/lfed/sdk/clierr"
)

// Error returns err as a usage error for cmd. A nil cmd gives no "run:"
// line.
func Error(cmd *cobra.Command, err error) error {
	e := &clierr.Error{Code: clierr.Usage, Err: err}
	if cmd != nil {
		e.Run = cmd.CommandPath() + " --help"
	}
	return e
}

// Errorf returns a usage error with a formatted message.
func Errorf(cmd *cobra.Command, format string, args ...any) error {
	return Error(cmd, fmt.Errorf(format, args...))
}

// Execute runs root and returns its error. It returns a usage error for a
// mistake that cobra reports outside the flag error function:
//
//   - a flag error on a parent command, which cobra parses first when
//     TraverseChildren is set;
//   - a required flag that is not set, and a broken flag group rule.
//
// The "run:" line names the command that cobra selected.
func Execute(ctx context.Context, root *cobra.Command, args []string) error {
	var helpErr error
	root.SetArgs(args)
	cmd, err := root.ExecuteContextC(context.WithValue(ctx, helpErrorKey{}, &helpErr))
	if err == nil {
		err = helpErr
	}
	recoverOutputFlags(root, args, err)
	if cmd == nil {
		cmd = root
	}
	return classify(cmd, err)
}

type helpErrorKey struct{}

// SetHelpFunc lets Execute return a rendering error. Cobra's help callback cannot return an error.
func SetHelpFunc(root *cobra.Command, render func(*cobra.Command, []string) error) {
	root.SetHelpFunc(func(cmd *cobra.Command, args []string) {
		if err := render(cmd, args); err != nil {
			if ctx := cmd.Root().Context(); ctx != nil {
				if result, ok := ctx.Value(helpErrorKey{}).(*error); ok {
					*result = err
					return
				}
			}
			cmd.PrintErrln(err)
		}
	})
}

// cobra returns these mistakes as plain errors. The text is the only mark.
var cobraUsagePrefixes = []string{
	"required flag(s) ",
	"if any flags in the group [",
	"at least one of the flags in the group [",
}

func classify(cmd *cobra.Command, err error) error {
	if err == nil || clierr.CodeOf(err) != clierr.General {
		return err
	}
	if isFlagParseError(err) {
		return Error(cmd, err)
	}
	for _, prefix := range cobraUsagePrefixes {
		if strings.HasPrefix(err.Error(), prefix) {
			return Error(cmd, err)
		}
	}
	return err
}

// Apply prepares the tree under root:
//
//   - A flag error is a usage error.
//   - An error from an Args validator is a usage error.
//   - A command group, which has subcommands and no Run function, prints
//     its help with no argument. With an argument it reports an unknown
//     command and suggests the nearest name.
//
// Call it after the tree is complete.
func Apply(root *cobra.Command) {
	root.SetFlagErrorFunc(Error)
	apply(root)
}

func apply(cmd *cobra.Command) {
	if !cmd.Runnable() && cmd.HasSubCommands() {
		if cmd.Args == nil {
			cmd.Args = cobra.ArbitraryArgs
		}
		if cmd.SuggestionsMinimumDistance <= 0 {
			cmd.SuggestionsMinimumDistance = 2
		}
		cmd.RunE = group
		if cmd.Annotations == nil {
			cmd.Annotations = map[string]string{}
		}
		cmd.Annotations[groupAnnotation] = "true"
	}
	if validate := cmd.Args; validate != nil {
		cmd.Args = func(c *cobra.Command, args []string) error {
			if err := validate(c, args); err != nil {
				return Error(c, err)
			}
			return nil
		}
	}
	for _, c := range cmd.Commands() {
		apply(c)
	}
}

// IsGroup reports whether Apply made cmd a command group.
func IsGroup(cmd *cobra.Command) bool { return cmd.Annotations[groupAnnotation] == "true" }

const groupAnnotation = "lfed.group"

func group(cmd *cobra.Command, args []string) error {
	if len(args) == 0 {
		return cmd.Help()
	}
	msg := fmt.Sprintf("unknown command %q for %q", args[0], cmd.CommandPath())
	if suggestions := cmd.SuggestionsFor(args[0]); len(suggestions) > 0 {
		quoted := make([]string, len(suggestions))
		for i, s := range suggestions {
			quoted[i] = fmt.Sprintf("%q", s)
		}
		msg += "; did you mean " + strings.Join(quoted, " or ") + "?"
	}
	return Errorf(cmd, "%s", msg)
}

// NoArgs rejects every positional argument.
func NoArgs(cmd *cobra.Command, args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("unexpected argument %q; usage: %s", args[0], cmd.UseLine())
	}
	return nil
}

// ExactArgs accepts n positional arguments.
func ExactArgs(n int) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		switch {
		case len(args) < n:
			return fmt.Errorf("missing argument; usage: %s", cmd.UseLine())
		case len(args) > n:
			return fmt.Errorf("unexpected argument %q; usage: %s", args[n], cmd.UseLine())
		}
		return nil
	}
}

// MinArgs accepts n or more positional arguments.
func MinArgs(n int) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if len(args) < n {
			return fmt.Errorf("missing argument; usage: %s", cmd.UseLine())
		}
		return nil
	}
}

// MaxArgs accepts n or fewer positional arguments.
func MaxArgs(n int) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if len(args) > n {
			return fmt.Errorf("unexpected argument %q; usage: %s", args[n], cmd.UseLine())
		}
		return nil
	}
}
