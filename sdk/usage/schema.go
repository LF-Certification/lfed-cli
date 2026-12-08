package usage

import (
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// Command is the JSON description of a command and the commands under it.
// "lfed help --json" and "<command> --help --json" print it. It comes from
// the cobra tree, as the help text does, so the two agree.
//
// You MAY add a key. You MUST NOT rename or remove one: programs read
// this document.
type Command struct {
	Name string `json:"name"`
	// Path is the full command line that reaches the command.
	Path string `json:"path"`
	// Kind is "command", "group", "topic" or "plugin". A group has
	// subcommands and does no work. A topic is help text only. A plugin
	// describes its own subcommands: run "<path> --help --json".
	Kind        string `json:"kind"`
	Summary     string `json:"summary,omitempty"`
	Description string `json:"description,omitempty"`
	// Args is the positional part of the usage line, such as "<name>...".
	Args     string   `json:"args,omitempty"`
	Aliases  []string `json:"aliases,omitempty"`
	Examples string   `json:"examples,omitempty"`
	Flags    []Flag   `json:"flags,omitempty"`
	// GlobalFlags are the flags that the command inherits. Only the top
	// command of a document lists them: they apply to every command under it.
	GlobalFlags []Flag     `json:"global_flags,omitempty"`
	Commands    []*Command `json:"commands,omitempty"`
}

type Flag struct {
	Name      string `json:"name"`
	Shorthand string `json:"shorthand,omitempty"`
	// Type is the pflag type name: "bool", "string", "duration" and so on.
	Type    string `json:"type"`
	Default string `json:"default,omitempty"`
	Usage   string `json:"usage"`
}

// KindAnnotation overrides the Kind of a command. lfed sets it to "plugin"
// on the command that runs a plugin.
const KindAnnotation = "lfed.kind"

// Schema describes cmd and every visible command under it.
func Schema(cmd *cobra.Command) *Command {
	c := describe(cmd)
	c.GlobalFlags = flags(cmd.InheritedFlags())
	return c
}

func describe(cmd *cobra.Command) *Command {
	c := &Command{
		Name:        cmd.Name(),
		Path:        cmd.CommandPath(),
		Kind:        kind(cmd),
		Summary:     cmd.Short,
		Description: cmd.Long,
		Aliases:     cmd.Aliases,
		Examples:    cmd.Example,
		Flags:       flags(cmd.LocalFlags()),
	}
	if _, args, ok := strings.Cut(cmd.Use, " "); ok {
		c.Args = args
	}
	for _, sub := range cmd.Commands() {
		if sub.Hidden {
			continue
		}
		c.Commands = append(c.Commands, describe(sub))
	}
	return c
}

func kind(cmd *cobra.Command) string {
	switch {
	case cmd.Annotations[KindAnnotation] != "":
		return cmd.Annotations[KindAnnotation]
	case cmd.HasSubCommands() && (IsGroup(cmd) || !cmd.Runnable()):
		return "group"
	case !cmd.Runnable():
		return "topic"
	}
	return "command"
}

func flags(set *pflag.FlagSet) []Flag {
	var out []Flag
	set.VisitAll(func(f *pflag.Flag) {
		if f.Hidden {
			return
		}
		out = append(out, Flag{
			Name:      f.Name,
			Shorthand: f.Shorthand,
			Type:      f.Value.Type(),
			Default:   f.DefValue,
			Usage:     f.Usage,
		})
	})
	return out
}
