// Fuzzes recoverOutputFlags and Execute so arbitrary CLI args never panic,
// touch non-output flags, or scan past "--" or DisableFlagParsing commands.

package usage

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"go.ed.linuxfoundation.org/lfed/sdk/clierr"
)

func fuzzFlagErrors() []error {
	parse := func(args ...string) error {
		fs := pflag.NewFlagSet("seed", pflag.ContinueOnError)
		fs.SetOutput(io.Discard)
		fs.String("name", "", "")
		fs.Int("count", 0, "")
		return fs.Parse(args)
	}
	return []error{
		parse("--unknown"),
		parse("--name"),
		parse("--count=notanint"),
		parse("--=bad"),
		errors.New("plain error"),
		nil,
	}
}

func fuzzCommandTree(traverse bool) (*cobra.Command, *cobra.Command) {
	root := &cobra.Command{
		Use:              "app",
		SilenceUsage:     true,
		SilenceErrors:    true,
		TraverseChildren: traverse,
	}
	root.SetOut(io.Discard)
	root.SetErr(io.Discard)
	root.PersistentFlags().Bool("json", false, "Print JSON.")
	root.PersistentFlags().String("jq", "", "Filter JSON.")
	root.PersistentFlags().Bool("verbose", false, "Verbose.")
	root.Flags().StringP("name", "n", "", "Name.")
	root.Flags().IntP("count", "c", 0, "Count.")

	sub := &cobra.Command{Use: "sub"}
	leaf := &cobra.Command{
		Use:  "leaf",
		Args: cobra.ArbitraryArgs,
		RunE: func(*cobra.Command, []string) error { return nil },
	}
	leaf.Flags().Int("limit", 0, "Limit.")
	leaf.Flags().String("tag", "", "Tag.")
	sub.AddCommand(leaf)

	raw := &cobra.Command{
		Use:                "raw",
		DisableFlagParsing: true,
		RunE:               func(*cobra.Command, []string) error { return nil },
	}
	root.AddCommand(sub, raw)
	Apply(root)
	return root, leaf
}

func FuzzRecoverOutputFlags(f *testing.F) {
	seeds := []struct {
		raw      string
		traverse bool
		errKind  uint8
	}{
		{"", true, 0},
		{"--bogus\x00--json", true, 0},
		{"--bogus\x00--json=true", false, 0},
		{"--bogus\x00--json=false", true, 0},
		{"--bogus\x00--json=notabool", true, 0},
		{"--bogus\x00--jq\x00.items", true, 0},
		{"--bogus\x00--jq=.a.b", false, 1},
		{"--bogus\x00--jq", true, 1},
		{"--\x00--json\x00--jq=.", true, 0},
		{"sub\x00leaf\x00--bogus\x00--json", true, 0},
		{"sub\x00leaf\x00--bogus\x00--json", false, 0},
		{"--bogus\x00val\x00sub\x00leaf\x00--jq=.x", true, 0},
		{"raw\x00--bogus\x00--json\x00--jq=.", true, 0},
		{"raw\x00--bogus\x00--json\x00--jq=.", false, 0},
		{"-n\x00val\x00--bogus\x00--json", true, 2},
		{"--count=bad\x00--json", false, 2},
		{"--=bad\x00--jq=.", true, 3},
		{"--verbose\x00--bogus\x00--json", true, 4},
		{"--bogus\x00--json", true, 5},
		{"-\x00--\x00---\x00--json", true, 0},
		{"--jq\x00--json", true, 0},
	}
	for _, s := range seeds {
		f.Add(s.raw, s.traverse, s.errKind)
	}

	errs := fuzzFlagErrors()

	f.Fuzz(func(t *testing.T, raw string, traverse bool, errKind uint8) {
		var args []string
		if raw != "" {
			args = strings.Split(raw, "\x00")
		}
		err := errs[int(errKind)%len(errs)]

		root, leaf := fuzzCommandTree(traverse)
		recoverOutputFlags(root, args, err)

		jsonFlag := root.PersistentFlags().Lookup("json")
		jqFlag := root.PersistentFlags().Lookup("jq")

		// Non-flag-parse errors must never mutate output flags.
		if !isFlagParseError(err) {
			if jsonFlag.Changed || jqFlag.Changed {
				t.Fatalf("non-flag error %v mutated output flags: json=%v jq=%v", err, jsonFlag.Changed, jqFlag.Changed)
			}
		}

		// Non-output flags must never be touched by recoverOutputFlags.
		for _, fl := range []*pflag.Flag{
			root.PersistentFlags().Lookup("verbose"),
			root.Flags().Lookup("name"),
			root.Flags().Lookup("count"),
			leaf.Flags().Lookup("limit"),
			leaf.Flags().Lookup("tag"),
		} {
			if fl.Changed {
				t.Fatalf("recoverOutputFlags mutated non-output flag %q", fl.Name)
			}
		}

		// Stop marker "--" at position 0 must prevent any recovery.
		if len(args) > 0 && args[0] == "--" {
			if jsonFlag.Changed || jqFlag.Changed {
				t.Fatalf("flags recovered past leading --: json=%v jq=%v", jsonFlag.Changed, jqFlag.Changed)
			}
		}

		// A leading DisableFlagParsing command must prevent scanning its arguments.
		if len(args) > 0 && args[0] == "raw" {
			if jsonFlag.Changed || jqFlag.Changed {
				t.Fatalf("flags recovered past DisableFlagParsing command: json=%v jq=%v", jsonFlag.Changed, jqFlag.Changed)
			}
		}

		// When --json is recovered, its stored value must remain a canonical boolean.
		if jsonFlag.Changed {
			v := jsonFlag.Value.String()
			if v != "true" && v != "false" {
				t.Fatalf("invalid --json value %q", v)
			}
		}

		// End-to-end Execute must never panic and must classify flag parse errors as ExitUsage.
		root2, _ := fuzzCommandTree(traverse)
		execErr := Execute(context.Background(), root2, args)
		if execErr != nil && isFlagParseError(execErr) && clierr.ExitCode(execErr) != clierr.ExitUsage {
			t.Fatalf("flag parse error %v exited %d, want %d", execErr, clierr.ExitCode(execErr), clierr.ExitUsage)
		}
	})
}
