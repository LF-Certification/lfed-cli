package usage

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"go.ed.linuxfoundation.org/lfed/sdk/clierr"
)

func tree() (*cobra.Command, *bytes.Buffer) {
	root := &cobra.Command{Use: "app", SilenceUsage: true, SilenceErrors: true, TraverseChildren: true}
	root.PersistentFlags().Bool("json", false, "Print JSON.")
	clusters := &cobra.Command{Use: "clusters", Short: "Manage clusters"}
	restart := &cobra.Command{Use: "restart <name>", Short: "Restart a cluster", Args: ExactArgs(1), RunE: func(*cobra.Command, []string) error { return nil }}
	restart.Flags().Duration("timeout", 0, "Give up after this long.")
	scale := &cobra.Command{Use: "scale", RunE: func(*cobra.Command, []string) error { return nil }}
	scale.Flags().Int("nodes", 0, "Node count.")
	_ = scale.MarkFlagRequired("nodes")
	clusters.AddCommand(restart, scale, &cobra.Command{Use: "list", Args: NoArgs, RunE: func(*cobra.Command, []string) error { return nil }})
	root.AddCommand(clusters, &cobra.Command{Use: "glossary", Short: "Terms", Long: "Help text only."})
	var out bytes.Buffer
	root.SetOut(&out)
	Apply(root)
	return root, &out
}

func run(root *cobra.Command, args ...string) error {
	return Execute(context.Background(), root, args)
}

func TestMistakesAreUsageErrorsThatNameTheHelpCommand(t *testing.T) {
	for _, tc := range []struct {
		args    []string
		message string
		run     string
	}{
		{[]string{"clusters", "restat"}, `unknown command "restat" for "app clusters"; did you mean "restart"?`, "app clusters --help"},
		{[]string{"nosuch"}, `unknown command "nosuch" for "app"`, "app --help"},
		{[]string{"clusters", "restart"}, "missing argument; usage: app clusters restart <name> [flags]", "app clusters restart --help"},
		{[]string{"clusters", "restart", "a", "b"}, `unexpected argument "b"; usage: app clusters restart <name> [flags]`, "app clusters restart --help"},
		{[]string{"clusters", "list", "x"}, `unexpected argument "x"; usage: app clusters list [flags]`, "app clusters list --help"},
		{[]string{"clusters", "list", "--bogus"}, "unknown flag: --bogus", "app clusters list --help"},
		// cobra parses this flag on the root command, outside the flag
		// error function.
		{[]string{"--bogus", "x", "clusters", "list"}, "unknown flag: --bogus", "app --help"},
		// cobra checks a required flag outside the flag error function.
		{[]string{"clusters", "scale"}, `required flag(s) "nodes" not set`, "app clusters scale --help"},
	} {
		root, _ := tree()
		err := run(root, tc.args...)
		if err == nil || err.Error() != tc.message || clierr.ExitCode(err) != 2 || clierr.RunOf(err) != tc.run {
			t.Errorf("%v: err = %v, exit %d, run %q\n  want %q, exit 2, run %q", tc.args, err, clierr.ExitCode(err), clierr.RunOf(err), tc.message, tc.run)
		}
	}
}

func TestGroupWithoutArgumentPrintsHelp(t *testing.T) {
	root, out := tree()
	if err := run(root, "clusters"); err != nil || !strings.Contains(out.String(), "Restart a cluster") {
		t.Errorf("err = %v, stdout %q", err, out.String())
	}
}

func TestOtherErrorsKeepTheirCode(t *testing.T) {
	root, _ := tree()
	plain := errors.New("network down")
	if got := classify(root, plain); got != plain {
		t.Errorf("a plain error changed: %v", got)
	}
	coded := clierr.New(clierr.NotFound, "no cluster")
	if got := classify(root, coded); got != error(coded) {
		t.Errorf("a coded error changed: %v", got)
	}
}

func TestSchemaDescribesTheTree(t *testing.T) {
	root, _ := tree()
	doc := Schema(root)
	if doc.Name != "app" || doc.Kind != "group" || len(doc.Commands) != 2 {
		t.Fatalf("root = %+v", doc)
	}
	var clusters, glossary *Command
	for _, c := range doc.Commands {
		switch c.Name {
		case "clusters":
			clusters = c
		case "glossary":
			glossary = c
		}
	}
	if clusters == nil || clusters.Kind != "group" || glossary == nil || glossary.Kind != "topic" {
		t.Fatalf("clusters = %+v, glossary = %+v", clusters, glossary)
	}
	var restart *Command
	for _, c := range clusters.Commands {
		if c.Name == "restart" {
			restart = c
		}
	}
	if restart == nil || restart.Path != "app clusters restart" || restart.Kind != "command" || restart.Args != "<name>" {
		t.Fatalf("restart = %+v", restart)
	}
	if len(restart.Flags) != 1 || restart.Flags[0].Name != "timeout" || restart.Flags[0].Type != "duration" {
		t.Errorf("restart flags = %+v", restart.Flags)
	}
	// The inherited flags are on the top command of a document only.
	if len(restart.GlobalFlags) != 0 {
		t.Errorf("a nested command lists the inherited flags: %+v", restart.GlobalFlags)
	}
	sub := Schema(root.Commands()[0])
	if len(sub.GlobalFlags) != 1 || sub.GlobalFlags[0].Name != "json" {
		t.Errorf("document for a subcommand lacks the inherited flags: %+v", sub.GlobalFlags)
	}
}
