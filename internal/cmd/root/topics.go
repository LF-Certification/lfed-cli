package root

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"go.ed.linuxfoundation.org/lfed/internal/cmdutil"
	"go.ed.linuxfoundation.org/lfed/internal/pluginmgr"
	"go.ed.linuxfoundation.org/lfed/sdk/clierr"
)

// exitCodes renders the table that lfed and the plugin SDK exit by, so the
// help text cannot disagree with the code.
func exitCodes() string {
	var b strings.Builder
	b.WriteString("lfed exits with one of these codes. A release does not renumber them.\n\n")
	for _, e := range clierr.Table {
		fmt.Fprintf(&b, "%-4d %-14s %s\n", e.Exit, e.Code, e.Meaning)
	}
	b.WriteString(cmdutil.Long(`

		The message of an error is on stderr. When a command corrects the
		error, a second line names it: "run: <command>".

		With --json, an error is one line of JSON on stderr:

		    {"error":{"code":"NOT_FOUND","exit_code":4,"message":"...","run":"...","retryable":false}}

		"code" is the name in the second column. "exit_code" is the number
		in the first column. "run" is absent when no command corrects the
		error. "retryable" is true when retrying the command may succeed.

		lfed reserves the codes 7 to 9. A plugin command exits with the exit
		code of the plugin. A plugin uses the codes in the table for the
		same meanings, and 10 or more for a code of its own.
	`))
	return b.String()
}

func helpTopics() []*cobra.Command {
	return []*cobra.Command{
		{
			Use:   "environment",
			Short: "Environment variables that lfed reads and sets",
			Long: cmdutil.Long(`
				lfed reads these variables.

				LFED_CONTEXT
				    The deployment context: dev, staging or prod. The --context flag
				    overrides it. It overrides the config file.

				LFED_CONFIG_DIR
				    The config directory. Default: $XDG_CONFIG_HOME/lfed or
				    ~/.config/lfed.

				LFED_STATE_DIR
				    The directory for the --insecure-storage credential file.
				    Default: $XDG_STATE_HOME/lfed or ~/.local/state/lfed.

				LFED_PLUGIN_DIR
				    The plugin directory. Default: $XDG_DATA_HOME/lfed/plugins or
				    ~/.local/share/lfed/plugins.

				LFED_CATALOG
				    The default plugin catalog: an OCI reference, a file path, or
				    a file:// URL. Default: ` + pluginmgr.DefaultCatalog + `.
				    config.yaml "catalogs.default.ref" sets the same value.

				LFED_DEBUG
				    Set to any value to print debug output on stderr. The
				    --verbose flag does the same for one command.

				LFED_NO_UPDATE_NOTIFIER, CI
				    Set either to any value to disable the check for a newer
				    lfed release. Without them, lfed checks at most once in 24
				    hours when stdout and stderr are terminals, and prints a
				    notice on stderr. --quiet and --json disable the check for
				    one command. Help and shell completion do not run it.

				LFED_NO_SELF_UPDATE
				    Set to any value to disable "lfed update" and the check
				    for a newer lfed release. A package manager that owns the
				    binary sets it in a wrapper around lfed.

				GITHUB_TOKEN, GH_TOKEN
				    A token for ghcr.io. The token MUST have the read:packages
				    scope. lfed sends the first credential that it finds in
				    this order: the Docker config, GITHUB_TOKEN, GH_TOKEN,
				    "gh auth token". lfed does not try the next one when
				    ghcr.io rejects the first.
				    "lfed update" and the check for a newer release send the
				    token to the GitHub API, which limits requests without one.

				NO_COLOR, CLICOLOR=0, TERM=dumb
				    Disable colour. CLICOLOR_FORCE enables colour without a
				    terminal. The --no-color flag disables colour for one
				    command. lfed decides for stdout and stderr separately.

				lfed sets these variables for a plugin.

				LFED_CLI_VERSION
				    The lfed version.

				LFED_CONTEXT
				    The active context name, or empty.

				LFED_API_BASE_URL
				    The API base URL of the active context, or empty.

				LFED_OUTPUT
				    "json" when --json or --jq is set, or "table".

				LFED_JQ
				    The value of --jq, or empty.

				LFED_QUIET
				    "1" when --quiet is set, or empty.

				LFED_REEXEC
				    The path of the lfed executable. A plugin runs
				    "$LFED_REEXEC auth token" to get an access token.

				LFED_DEBUG
				    "1" when debug output is on, or empty.

				NO_COLOR
				    "1" when --no-color is set. Without the flag, lfed passes
				    the value that it received.

				These variables carry the flags that the user gave before the
				plugin name. A plugin built with the SDK also accepts --json,
				--jq, --quiet, --verbose and --no-color after its name.
			`),
		},
		{
			Use:   "exit-codes",
			Short: "Exit codes of lfed and plugin commands",
			Long:  exitCodes(),
		},
		{
			Use:   "plugins",
			Short: "How lfed finds, verifies and runs plugins",
			Long: cmdutil.Long(`
				A plugin is an executable lfed-<name> under the plugin directory.
				"lfed --help" lists the installed plugins under "Plugins".
				"lfed <name> [args]" runs the plugin with the arguments unchanged.
				Run "lfed help environment" for the variables a plugin receives.

				Sources

				"lfed plugin install <name>" looks <name> up in the default
				plugin catalog and pulls the OCI repository that the catalog
				names. "lfed plugin install <catalog>/<name>" looks <name> up in
				the catalog with that alias in config.yaml. A full OCI reference
				installs a plugin that is not in a catalog. A local path installs
				a plugin that you built.

				"lfed plugin search <text>" finds plugins in every configured
				catalog and prints the name that install takes.
				"lfed plugin search <catalog>/" lists one catalog.

				Plugin catalogs

				A plugin catalog is a signed OCI artifact. The default catalog is
				authored in the catalog/plugins directory of
				github.com/LF-Certification/lfed-cli and published by that
				repository's catalog-publish.yml workflow. lfed verifies the
				catalog against that workflow identity before it reads an entry.

				"lfed plugin catalog add <alias> <ref>" registers another plugin
				catalog, for example one that an organisation publishes for its
				private plugins. Each catalog has its own signer. A name in one
				catalog never shadows a name in another: <alias>/<name> and
				<name> are separate lookups. A plugin records the catalog it
				came from; "lfed plugin upgrade" resolves it there again. To
				install the same name from another catalog, remove the plugin
				first.

				The alias "default" replaces the built-in catalog and its
				signer for a catalog that you publish in its place.

				Signatures

				A plugin from a registry MUST carry a Sigstore signature. The
				signature is an OCI referrer of the plugin index. For a catalog
				plugin, the signer is the identity in its catalog entry with
				{version} replaced by the release version. For a full OCI
				reference, pass --certificate-identity-regexp and
				--certificate-oidc-issuer, or --allow-unsigned. --allow-unsigned
				also skips the plugin catalog signature. lfed does not verify a plugin
				from a local path.

				Files

				Each plugin has the directory <plugin dir>/<name>. It holds the
				binary lfed-<name> and the record lfed-plugin.json with the manifest,
				the source, and what lfed learned at install: the signer, the
				catalog owner, and the repository and commit of the source code.
				"lfed plugin info <name>" shows the record. "lfed plugin upgrade"
				resolves the source again. "lfed plugin remove" deletes the
				directory.
			`),
		},
	}
}
