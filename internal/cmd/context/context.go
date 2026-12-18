package context

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"go.ed.linuxfoundation.org/lfed/internal/cmdutil"
	"go.ed.linuxfoundation.org/lfed/internal/contexts"
	"go.ed.linuxfoundation.org/lfed/sdk/output"
	"go.ed.linuxfoundation.org/lfed/sdk/usage"
)

func NewCmd(f *cmdutil.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "context",
		Short: "Select the context: dev, staging or prod",
		Long: cmdutil.Long(`
			Select the context: dev, staging or prod.

			A context sets the login service, the stored credentials and the API
			base URL that lfed and its plugins use.

			lfed resolves the active context in this order: the --context flag,
			LFED_CONTEXT, the config file.
		`),
	}
	cmd.AddCommand(newListCmd(f), newUseCmd(f), newCurrentCmd(f))
	return cmd
}

type listRow struct {
	Name    string `json:"name"`
	APIBase string `json:"api_base_url"`
	Issuer  string `json:"issuer"`
	Current bool   `json:"current"`
}

func newListCmd(f *cmdutil.Factory) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List the contexts",
		Args:  usage.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			current, err := f.Context()
			if err != nil && !errors.Is(err, contexts.ErrNoContext) {
				return err
			}
			rows := make([]listRow, 0, len(contexts.All()))
			for _, c := range contexts.All() {
				rows = append(rows, listRow{
					Name:    string(c.Name),
					APIBase: c.APIBaseURL(),
					Issuer:  c.Issuer,
					Current: c.Name == current.Name,
				})
			}
			return output.Print(f.Printer(), rows, []output.Column[listRow]{
				{Header: "current", Value: func(r listRow) string {
					if r.Current {
						return "*"
					}
					return "-"
				}},
				{Header: "name", Value: func(r listRow) string { return r.Name }},
				{Header: "api", Value: func(r listRow) string { return r.APIBase }},
			})
		},
	}
}

type useResult struct {
	CurrentContext string `json:"current_context"`
}

func newUseCmd(f *cmdutil.Factory) *cobra.Command {
	return &cobra.Command{
		Use:       "use <dev|staging|prod>",
		Short:     "Set the current context in the config file",
		Args:      usage.ExactArgs(1),
		ValidArgs: contexts.Names(),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := contexts.Lookup(args[0])
			if err != nil {
				return usage.Error(cmd, err)
			}
			cfg, err := f.Config()
			if err != nil {
				return err
			}
			cfg.CurrentContext = string(c.Name)
			if err := cfg.Save(); err != nil {
				return err
			}
			return f.Done(useResult{CurrentContext: string(c.Name)}, "switched to context %s", c.Name)
		},
	}
}

type currentResult struct {
	Name string `json:"name"`
}

func newCurrentCmd(f *cmdutil.Factory) *cobra.Command {
	return &cobra.Command{
		Use:   "current",
		Short: "Print the active context name",
		Args:  usage.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := f.Context()
			if err != nil {
				return err
			}
			if p := f.Printer(); p.Mode.Structured() {
				return p.PrintValue(currentResult{Name: string(c.Name)})
			}
			_, err = fmt.Fprintln(f.IOStreams.Out, c.Name)
			return err
		},
	}
}
