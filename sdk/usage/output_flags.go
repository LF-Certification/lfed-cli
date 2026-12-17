package usage

import (
	"errors"
	"io"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

func isFlagParseError(err error) bool {
	var (
		unknown  *pflag.NotExistError
		noValue  *pflag.ValueRequiredError
		badValue *pflag.InvalidValueError
		syntax   *pflag.InvalidSyntaxError
	)
	return errors.As(err, &unknown) || errors.As(err, &noValue) || errors.As(err, &badValue) || errors.As(err, &syntax)
}

// pflag stops at the first mistake. Recover only the output flags it may
// have missed, without re-running other flags' setters or consuming a
// plugin's own arguments after its DisableFlagParsing command.
func recoverOutputFlags(cmd *cobra.Command, args []string, err error) {
	if err == nil || !isFlagParseError(err) {
		return
	}
	traverse := cmd.TraverseChildren
	if !traverse {
		// Without traversal, Cobra parses every flag on the selected leaf.
		cmd, args, _ = cmd.Find(args)
	}
	var flags *pflag.FlagSet
	var mayHaveValue bool
	for len(args) > 0 && !cmd.DisableFlagParsing {
		token := args[:1]
		arg := token[0]
		args = args[1:]
		switch {
		case arg == "--":
			return
		case len(arg) < 2 || arg[0] != '-':
			if traverse {
				child, _, _ := cmd.Find(token)
				// A bare word after an unknown flag may be its value,
				// not the end of the command path.
				traverse = child != cmd || mayHaveValue
				if child != cmd {
					cmd, flags = child, nil
				}
			}
			mayHaveValue = false
		default:
			if flags == nil {
				flags = pflag.NewFlagSet("", pflag.ContinueOnError)
				flags.SetOutput(io.Discard)
				flags.SetNormalizeFunc(cmd.Flags().GetNormalizeFunc())
				flags.AddFlagSet(cmd.LocalFlags())
				flags.AddFlagSet(cmd.InheritedFlags())
			}
			// Parse one option at a time: pflag handles shorthands and
			// inline values, but a malformed option can't stop the scan.
			err := flags.ParseAll(token, setOutputFlag)
			_, unknown := err.(*pflag.NotExistError)
			mayHaveValue = unknown && !strings.Contains(arg, "=")
			if missing, ok := err.(*pflag.ValueRequiredError); ok && len(args) > 0 {
				_ = setOutputFlag(missing.GetFlag(), args[0])
				args = args[1:]
			}
		}
	}
}

func setOutputFlag(f *pflag.Flag, value string) error {
	switch {
	case f.Name == "json" && f.Value.Type() == "bool":
		on, err := strconv.ParseBool(value)
		if err != nil {
			return nil
		}
		value = strconv.FormatBool(on)
	case f.Name == "jq" && f.Value.Type() == "string":
	default:
		return nil
	}
	if !f.Changed || f.Value.String() != value {
		if f.Value.Set(value) == nil {
			f.Changed = true
		}
	}
	return nil
}
