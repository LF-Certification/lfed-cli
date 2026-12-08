package auth

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/spf13/cobra"

	"go.ed.linuxfoundation.org/lfed/internal/authflow"
	"go.ed.linuxfoundation.org/lfed/internal/cmdutil"
	"go.ed.linuxfoundation.org/lfed/internal/credstore"
	"go.ed.linuxfoundation.org/lfed/sdk/output"
	"go.ed.linuxfoundation.org/lfed/sdk/usage"
)

func NewCmd(f *cmdutil.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "auth",
		Short: "Log in and manage credentials",
	}
	cmd.AddCommand(newLoginCmd(f), newLogoutCmd(f), newStatusCmd(f), newTokenCmd(f))
	return cmd
}

type loginResult struct {
	Context  string `json:"context"`
	Username string `json:"username,omitempty"`
	Outcome  string `json:"outcome"`
}

func newLoginCmd(f *cmdutil.Factory) *cobra.Command {
	var tokenStdin, noBrowser, insecure bool
	cmd := &cobra.Command{
		Use:   "login",
		Short: "Log in with the Auth0 device code flow",
		Long: cmdutil.Long(`
			Log in to the active context with the Auth0 device code flow.

			On a terminal, lfed opens the verification URL in the default browser
			after you press Enter. Without a terminal, lfed prints the URL and
			the code on stderr and waits for the login.

			lfed stores the credentials in the system keychain.
		`),
		Example: cmdutil.Examples(`
			# Log in with the browser
			$ lfed auth login

			# Print the verification URL and do not open a browser
			$ lfed auth login --no-browser

			# Log in on a headless machine with a refresh token
			$ echo "$REFRESH_TOKEN" | lfed auth login --token-stdin
		`),
		Args: usage.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, store, err := cmdutil.OpenStore(f)
			if err != nil {
				return err
			}
			result := loginResult{Context: string(c.Name), Outcome: "logged_in"}
			if tokenStdin {
				line, err := bufio.NewReader(f.IOStreams.In).ReadString('\n')
				if err != nil && !errors.Is(err, io.EOF) {
					return fmt.Errorf("read refresh token from stdin: %w", err)
				}
				if err := authflow.TokenLogin(cmd.Context(), c, store, line, insecure); err != nil {
					return err
				}
				return f.Done(result, "logged in to %s with the supplied refresh token", c.Name)
			}
			identity, err := authflow.DeviceLogin(cmd.Context(), c, store, authflow.LoginOptions{
				IO:          f.IOStreams,
				OpenBrowser: !noBrowser,
				Insecure:    insecure,
			})
			if err != nil {
				return err
			}
			if result.Username = identity; identity != "" {
				return f.Done(result, "logged in to %s as %s", c.Name, identity)
			}
			return f.Done(result, "logged in to %s", c.Name)
		},
	}
	cmd.Flags().BoolVar(&tokenStdin, "token-stdin", false, "Read a refresh token from stdin. Skip the browser flow.")
	cmd.Flags().BoolVar(&noBrowser, "no-browser", false, "Print the verification URL. Do not open a browser.")
	cmd.Flags().BoolVar(&insecure, "insecure-storage", false, "Store the credentials in a plain file under the lfed state directory. Skip the system keychain.")
	return cmd
}

type logoutResult struct {
	Context string `json:"context"`
	Outcome string `json:"outcome"`
}

func newLogoutCmd(f *cmdutil.Factory) *cobra.Command {
	return &cobra.Command{
		Use:   "logout",
		Short: "Remove the stored credentials for the active context",
		Long: cmdutil.Long(`
			Remove the stored credentials for the active context.

			lfed removes the credentials from the system keychain and from the
			--insecure-storage file. The command succeeds when no credentials
			are stored.
		`),
		Args: usage.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, store, err := cmdutil.OpenStore(f)
			if err != nil {
				return err
			}
			if err := authflow.Logout(cmd.Context(), store); err != nil {
				return err
			}
			return f.Done(logoutResult{Context: string(c.Name), Outcome: "logged_out"}, "logged out of %s", c.Name)
		},
	}
}

type statusRow struct {
	Context  string            `json:"context"`
	Username string            `json:"username"`
	Issuer   string            `json:"issuer"`
	Storage  credstore.Backend `json:"storage"`
	Expires  time.Time         `json:"expires"`

	// AccessTokenState is "valid" or "expired".
	AccessTokenState string `json:"access_token_state"`
}

func (r statusRow) state() string {
	if r.AccessTokenState == "expired" {
		return "expired; lfed refreshes it on the next command"
	}
	return r.AccessTokenState
}

func newStatusCmd(f *cmdutil.Factory) *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show the login status for the active context",
		Long: cmdutil.Long(`
			Show the login that lfed holds for the active context.

			The command reads the stored credentials only. It does not contact
			the login service and does not refresh the access token. An expired
			access token with a refresh token is a login: the next command
			that needs a token refreshes it. The command exits 3 when lfed
			holds no usable login.
		`),
		Args: usage.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, store, err := cmdutil.OpenStore(f)
			if err != nil {
				return err
			}
			session, err := authflow.Inspect(store)
			if err != nil {
				return err
			}
			row := statusRow{
				Context:          string(c.Name),
				Username:         session.Claims.Username,
				Issuer:           session.Claims.Issuer,
				Storage:          session.Backend,
				Expires:          session.Claims.Expiry,
				AccessTokenState: "valid",
			}
			if !session.AccessTokenValid {
				row.AccessTokenState = "expired"
			}
			return output.PrintOne(f.Printer(), row, []output.Column[statusRow]{
				{Header: "context", Value: func(r statusRow) string { return r.Context }},
				{Header: "username", Value: func(r statusRow) string { return r.Username }},
				{Header: "issuer", Value: func(r statusRow) string { return r.Issuer }},
				{Header: "storage", Value: func(r statusRow) string { return string(r.Storage) }},
				{Header: "access token", Value: statusRow.state},
				{Header: "expires", Value: func(r statusRow) string {
					if r.Expires.IsZero() {
						return ""
					}
					return r.Expires.Local().Format(time.RFC3339)
				}},
			})
		},
	}
}

type tokenResult struct {
	AccessToken string `json:"access_token"`
}

func newTokenCmd(f *cmdutil.Factory) *cobra.Command {
	return &cobra.Command{
		Use:   "token",
		Short: "Print a valid access token for the active context",
		Long: cmdutil.Long(`
			Print a valid access token for the active context.

			lfed refreshes the token when it expires within 60 seconds. A plugin
			runs "$LFED_REEXEC auth token" to get a token.
		`),
		Args: usage.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			token, err := f.Token(cmd.Context())
			if err != nil {
				return err
			}
			if p := f.Printer(); p.Mode.Structured() {
				return p.PrintValue(tokenResult{AccessToken: token})
			}
			_, err = fmt.Fprintln(f.IOStreams.Out, token)
			return err
		},
	}
}
