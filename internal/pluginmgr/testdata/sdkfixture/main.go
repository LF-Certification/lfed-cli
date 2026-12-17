// lfed-sdkfixture is a test plugin built by .agents/skills/verify/lfed-verify
// to test the plugin SDK packages end-to-end against a real binary, separate
// from helloplugin which tests how lfed dispatches plugins and handles processes.

package main

import (
	"net/http"
	"strconv"

	"github.com/spf13/cobra"

	"go.ed.linuxfoundation.org/lfed/sdk/clierr"
	"go.ed.linuxfoundation.org/lfed/sdk/httpc"
	"go.ed.linuxfoundation.org/lfed/sdk/output"
	"go.ed.linuxfoundation.org/lfed/sdk/plugin"
	"go.ed.linuxfoundation.org/lfed/sdk/usage"
)

var manifest = plugin.Manifest{
	Name:         "sdkfixture",
	Version:      "0.0.1",
	Summary:      "SDK fixture plugin for verification",
	RequiresLfed: ">=0.1.0 <1",
}

type echoResult struct {
	Message string `json:"message"`
	Source  string `json:"source"`
}

type confirmResult struct {
	Confirmed bool `json:"confirmed"`
}

type promptResult struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type item struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func main() {
	root := &cobra.Command{
		Use:   "lfed-sdkfixture",
		Short: "Exercise lfed SDK primitives",
	}
	root.AddCommand(
		newEchoCmd(),
		newTargetsCmd(),
		newConfirmCmd(),
		newPromptCmd(),
		newFailCmd(),
		newFetchCmd(),
	)
	plugin.Serve(root, manifest)
}

func newEchoCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "echo <text|->",
		Short: "Print an argument or a line read from stdin",
		Args:  usage.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := plugin.Printer(cmd)
			if err != nil {
				return err
			}
			msg, err := plugin.IOStreams(cmd).ReadArg(args[0])
			if err != nil {
				return err
			}
			res := echoResult{Message: msg, Source: "arg"}
			if args[0] == "-" {
				res.Source = "stdin"
			}
			return output.PrintOne(p, res, []output.Column[echoResult]{
				{Header: "message", Value: func(r echoResult) string { return r.Message }},
				{Header: "source", Value: func(r echoResult) string { return r.Source }},
			})
		},
	}
}

type targetResult struct {
	Target string `json:"target"`
}

func newTargetsCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "targets [target...]",
		Short:   "Print targets from arguments, stdin, or both",
		Example: "  printf 'a\\nb\\n' | lfed sdkfixture targets x - y --json",
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := plugin.Printer(cmd)
			if err != nil {
				return err
			}
			targets, err := plugin.IOStreams(cmd).ReadArgs(args)
			if err != nil {
				return err
			}
			rows := make([]targetResult, 0, len(targets))
			for _, t := range targets {
				rows = append(rows, targetResult{Target: t})
			}
			return output.Print(p, rows, []output.Column[targetResult]{
				{Header: "target", Value: func(r targetResult) string { return r.Target }},
			})
		},
	}
}

func newConfirmCmd() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "confirm",
		Short: "Prompt for confirmation via plugin.Confirm",
		Args:  usage.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			p, err := plugin.Printer(cmd)
			if err != nil {
				return err
			}
			if err := plugin.ConfirmCmd(cmd, yes, "Proceed?"); err != nil {
				return err
			}
			return output.PrintOne(p, confirmResult{Confirmed: true}, []output.Column[confirmResult]{
				{Header: "confirmed", Value: func(r confirmResult) string { return strconv.FormatBool(r.Confirmed) }},
			})
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Skip the confirmation prompt.")
	return cmd
}

func newPromptCmd() *cobra.Command {
	var name string
	var count int
	var noInput bool
	cmd := &cobra.Command{
		Use:   "prompt",
		Short: "Prompt for missing required flags via plugin.RequireFlags",
		Args:  usage.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			p, err := plugin.Printer(cmd)
			if err != nil {
				return err
			}
			if err := plugin.RequireFlags(cmd,
				plugin.RequiredFlag{Name: "name", Prompt: "Name"},
				plugin.RequiredFlag{Name: "count", Prompt: "Count"},
			); err != nil {
				return err
			}
			return output.PrintOne(p, promptResult{Name: name, Count: count}, []output.Column[promptResult]{
				{Header: "name", Value: func(r promptResult) string { return r.Name }},
				{Header: "count", Value: func(r promptResult) string { return strconv.Itoa(r.Count) }},
			})
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "Item name.")
	cmd.Flags().IntVar(&count, "count", 0, "Item count.")
	cmd.Flags().BoolVar(&noInput, "no-input", false, "Fail instead of prompting.")
	return cmd
}

func newFailCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "fail",
		Short: "Return a structured NOT_FOUND error with a fix command",
		Args:  usage.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			return clierr.New(clierr.NotFound, "item not found").WithRun("lfed sdkfixture echo ok")
		},
	}
}

func newFetchCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "fetch <url>",
		Short: "Fetch /items from a base URL via sdk/httpc",
		Args:  usage.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := plugin.Printer(cmd)
			if err != nil {
				return err
			}
			c, err := httpc.New(args[0], "test-token", httpc.WithUserAgent("sdkfixture"))
			if err != nil {
				return err
			}
			var items []item
			if err := c.Do(cmd.Context(), http.MethodGet, "/items", nil, &items); err != nil {
				return err
			}
			return output.Print(p, items, []output.Column[item]{
				{Header: "id", Value: func(it item) string { return it.ID }},
				{Header: "name", Value: func(it item) string { return it.Name }},
			})
		},
	}
}
