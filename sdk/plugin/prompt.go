package plugin

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"go.ed.linuxfoundation.org/lfed/sdk/iostreams"
	"go.ed.linuxfoundation.org/lfed/sdk/usage"
)

// RequiredFlag describes a flag registered on a command that must be set before
// the command proceeds.
//
// Do not use RequiredFlag for secrets: interactive prompts echo input and
// include set flags in the reusable "run:" command hint (see cli.style #54).
type RequiredFlag struct {
	// Name is the long flag name registered on the command (without leading "--").
	Name string
	// Prompt is the label shown on stderr when prompting interactively, without
	// a trailing colon. Defaults to Name when empty.
	Prompt string
	// Validate optionally checks each accepted value. It runs on both
	// CLI-supplied and interactively entered values. For slice flags
	// (pflag.SliceValue), Validate is called once per element.
	Validate func(string) error
}

type resolvedFlag struct {
	name     string
	prompt   string
	validate func(string) error
	flag     *pflag.Flag
}

// RequireFlags ensures every named flag on cmd was explicitly set (f.Changed,
// via CLI flags or cmd.Flags().Set) and is non-empty for string and slice
// flags.
//
// When all required flags are already set, RequireFlags validates them and
// returns nil without prompting or writing to stderr.
//
// When any required flag is missing and the invocation is non-interactive
// (stdin or stderr is not a terminal, CI is set, --json/--jq is active, or a
// --no-input flag on cmd is true), RequireFlags does not read stdin and returns
// a clierr.Usage error (exit 2) naming the missing flag(s).
//
// When interactive, RequireFlags prompts on stderr for each missing flag in
// order via IOStreams(cmd).ReadLine, sets each flag on cmd, and prints a
// reusable command hint ("run: ...") on stderr. EOF aborts with ErrAborted.
func RequireFlags(cmd *cobra.Command, flags ...RequiredFlag) error {
	if cmd == nil {
		return errors.New("plugin.RequireFlags: nil command")
	}
	if len(flags) == 0 {
		return nil
	}

	seen := make(map[string]bool, len(flags))
	missing := make([]resolvedFlag, 0, len(flags))
	for _, spec := range flags {
		name := strings.TrimPrefix(strings.TrimSpace(spec.Name), "--")
		if name == "" {
			return errors.New("plugin.RequireFlags: empty flag name")
		}
		if seen[name] {
			continue
		}
		seen[name] = true

		f := cmd.Flags().Lookup(name)
		if f == nil {
			return fmt.Errorf("plugin.RequireFlags: unknown flag --%s", name)
		}
		if isFlagMissing(f) {
			missing = append(missing, resolvedFlag{
				name:     name,
				prompt:   spec.Prompt,
				validate: spec.Validate,
				flag:     f,
			})
			continue
		}
		if spec.Validate != nil {
			if err := validateFlagValue(f, spec.Validate); err != nil {
				return usage.Errorf(cmd, "invalid value for --%s: %v", name, err)
			}
		}
	}

	if len(missing) == 0 {
		return nil
	}

	ios := IOStreams(cmd)
	if !canPrompt(cmd, ios) {
		return missingFlagsError(cmd, missing)
	}

	for _, m := range missing {
		if err := promptFlag(cmd, ios, m); err != nil {
			return err
		}
	}
	_, _ = fmt.Fprintf(ios.ErrOut, "run: %s\n", reusableCommand(cmd))
	return nil
}

func isFlagMissing(f *pflag.Flag) bool {
	if !f.Changed {
		return true
	}
	if f.Value.Type() == "string" && strings.TrimSpace(f.Value.String()) == "" {
		return true
	}
	if sv, ok := f.Value.(pflag.SliceValue); ok && len(sv.GetSlice()) == 0 {
		return true
	}
	return false
}

func validateFlagValue(f *pflag.Flag, validate func(string) error) error {
	if sv, ok := f.Value.(pflag.SliceValue); ok {
		for _, elem := range sv.GetSlice() {
			if err := validate(elem); err != nil {
				return err
			}
		}
		return nil
	}
	return validate(f.Value.String())
}

func missingFlagsError(cmd *cobra.Command, missing []resolvedFlag) error {
	names := make([]string, len(missing))
	for i, m := range missing {
		names[i] = "--" + m.name
	}
	if len(names) == 1 {
		return usage.Errorf(cmd, "missing required flag: %s", names[0])
	}
	return usage.Errorf(cmd, "missing required flags: %s", strings.Join(names, ", "))
}

func promptFlag(cmd *cobra.Command, ios *iostreams.IOStreams, m resolvedFlag) error {
	label := strings.TrimRight(strings.TrimSpace(m.prompt), ": ")
	if label == "" {
		label = m.name
	}
	for {
		_, _ = fmt.Fprintf(ios.ErrOut, "%s: ", label)
		line, err := ios.ReadLine()
		if errors.Is(err, io.EOF) {
			_, _ = fmt.Fprintln(ios.ErrOut)
			return ErrAborted
		}
		if err != nil {
			return err
		}
		val := strings.TrimSpace(line)
		if val == "" {
			_, _ = fmt.Fprintf(ios.ErrOut, "--%s is required\n", m.name)
			continue
		}
		if err := setAndValidateFlag(cmd, m, val); err != nil {
			_, _ = fmt.Fprintf(ios.ErrOut, "%v\n", err)
			continue
		}
		return nil
	}
}

func setAndValidateFlag(cmd *cobra.Command, m resolvedFlag, val string) error {
	if sv, ok := m.flag.Value.(pflag.SliceValue); ok {
		prev := slices.Clone(sv.GetSlice())
		wasChanged := m.flag.Changed
		if err := cmd.Flags().Set(m.name, val); err != nil {
			return err
		}
		if len(sv.GetSlice()) == 0 {
			_ = sv.Replace(prev)
			m.flag.Changed = wasChanged
			return fmt.Errorf("--%s is required", m.name)
		}
		if m.validate != nil {
			if err := validateFlagValue(m.flag, m.validate); err != nil {
				_ = sv.Replace(prev)
				m.flag.Changed = wasChanged
				return fmt.Errorf("invalid value for --%s: %v", m.name, err)
			}
		}
		return nil
	}
	if m.validate != nil {
		if err := m.validate(val); err != nil {
			return fmt.Errorf("invalid value for --%s: %v", m.name, err)
		}
	}
	return cmd.Flags().Set(m.name, val)
}

func reusableCommand(cmd *cobra.Command) string {
	parts := []string{cmd.CommandPath()}
	args := cmd.Flags().Args()
	dashArg := false
	for _, a := range args {
		if len(a) > 1 && strings.HasPrefix(a, "-") {
			dashArg = true
			break
		}
	}
	if len(args) > 0 && !dashArg {
		for _, a := range args {
			parts = append(parts, shellQuote(a))
		}
	}
	cmd.Flags().Visit(func(f *pflag.Flag) {
		parts = append(parts, formatFlag(f)...)
	})
	if len(args) > 0 && dashArg {
		parts = append(parts, "--")
		for _, a := range args {
			parts = append(parts, shellQuote(a))
		}
	}
	return strings.Join(parts, " ")
}

func formatFlag(f *pflag.Flag) []string {
	if f.Value.Type() == "bool" {
		if f.Value.String() == "true" {
			return []string{"--" + f.Name}
		}
		return []string{"--" + f.Name + "=" + f.Value.String()}
	}
	if f.NoOptDefVal != "" {
		return []string{"--" + f.Name + "=" + shellQuote(f.Value.String())}
	}
	if sv, ok := f.Value.(pflag.SliceValue); ok {
		vals := sv.GetSlice()
		out := make([]string, 0, len(vals)*2)
		for _, v := range vals {
			out = append(out, formatFlagValue(f.Name, v)...)
		}
		return out
	}
	if strings.HasPrefix(f.Value.Type(), "stringTo") {
		raw := strings.TrimSuffix(strings.TrimPrefix(f.Value.String(), "["), "]")
		return formatFlagValue(f.Name, raw)
	}
	return formatFlagValue(f.Name, f.Value.String())
}

func formatFlagValue(name, val string) []string {
	if strings.HasPrefix(val, "-") {
		return []string{"--" + name + "=" + shellQuote(val)}
	}
	return []string{"--" + name, shellQuote(val)}
}

func shellQuote(s string) string {
	if s == "" {
		return "''"
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
			continue
		}
		switch c {
		case '_', '.', '/', ':', '@', '%', '+', '=', ',', '-':
			continue
		default:
			return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
		}
	}
	return s
}
