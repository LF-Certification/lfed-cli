# lfed-cli

`lfed` is the Linux Foundation Education platform CLI.
The host binary logs in, selects a deployment context and runs plugins.
Plugins are separate binaries that `lfed` installs from signed OCI artifacts.

## Install

```sh
curl -fsSL https://raw.githubusercontent.com/LF-Certification/lfed-cli/main/install.sh | bash
```

The script installs the newest release into `~/.local/bin`.
`LFED_VERSION=X.Y.Z` pins a version. `LFED_INSTALL_DIR` changes the directory.
With `cosign` on `PATH`, the script verifies the release signature.
`LFED_REQUIRE_SIGNATURE=1` makes a missing `cosign` an error.

### Nix

```sh
nix run github:LF-Certification/lfed-cli/nix-release
```

The `nix-release` branch points at the newest release.
A `vX.Y.Z` tag also builds. A commit on `main` between releases MAY fail with a stale `nix/vendor-hash`.
As a flake input:

```nix
inputs.lfed.url = "github:LF-Certification/lfed-cli/nix-release";
inputs.lfed.inputs.nixpkgs.follows = "nixpkgs";
```

Use `inputs.lfed.packages.${system}.default` or `inputs.lfed.overlays.default`.
`nix flake update lfed` moves to the newest release.
The package sets `LFED_NO_SELF_UPDATE=1`: `lfed update` refuses, and the release notice is off. Nix updates `lfed`.

## Update

```sh
lfed update
```

`lfed update` replaces the running binary with the newest release.
`lfed update X.Y.Z` installs one release. `--dry-run` prints the plan.
`lfed` verifies the Sigstore signature of `checksums.txt`, then the archive checksum. It does not need `cosign`.
`lfed` pins the identity of `release.yml` for this check. You MUST NOT rename that workflow file.

In a terminal, `lfed` checks for a newer release at most once in 24 hours and prints a notice on stderr.
The check waits at most 2 seconds. `LFED_NO_UPDATE_NOTIFIER=1` or `CI` disables it.
Help, shell completion and `lfed auth status` skip the check.

## Uninstall

```sh
rm ~/.local/bin/lfed
rm -rf ~/.config/lfed ~/.local/share/lfed ~/.local/state/lfed ~/.cache/lfed
```

`lfed auth logout` removes the credentials from the system keychain. Run it for each context before you remove the binary.
`lfed doctor` prints the directories when a variable or `XDG_*` moves them.

## Usage

```sh
lfed context use dev
lfed auth login
lfed plugin search monkey
lfed plugin install monkeysay
lfed plugin info monkeysay
`LFED_NO_SELF_UPDATE=1` disables the check and `lfed update`.
lfed monkeysay hello
lfed help plugins
```

## Use lfed from a script

```sh
lfed plugin list --json
lfed plugin list --jq '.[].name'
lfed plugin list | cut -f1
lfed help --json
```

A command prints its result on stdout and everything else on stderr.
`--json` prints the result as JSON. `--jq` filters it. A command that changes state prints its outcome as JSON.
Without `--json`, a pipe gets one record on each line, tab-separated, with no header. An empty result prints no line.
A command that changes state prints one line on stderr. `--quiet` removes it.

`lfed help exit-codes` lists the exit codes. An error names the command that corrects it on a `run:` line.
With `--json`, an error is one line of JSON on stderr: `{"error":{"code":"NOT_FOUND","message":"...","run":"..."}}`.
`lfed help --json` prints the command tree, the flags and the exit codes.

`lfed plugin search` exits nonzero if it cannot read any catalog.
If it reads a catalog but finds no match, it exits zero and returns `[]` with `--json`.

## Diagnose

```sh
lfed doctor
```

`lfed doctor` checks the binary, its directories, the login, each plugin registry credential, each plugin catalog and each installed plugin.
A check with the status `warn` or `fail` that a command repairs has a fix: a `fix:` line on a terminal, the fourth field in a pipe, the key `fix` with `--json`.
The command exits 1 when a check has the status `fail`. `--offline` skips the checks that need network access.

`lfed` sends one credential to a plugin registry: the first that it finds in the Docker config, `GITHUB_TOKEN`, `GH_TOKEN`, then `gh auth token`.
`lfed` does not try the next one when the registry rejects the first. `lfed doctor` names the credential that `lfed` sends.

## Write a plugin

Plugins import the SDK module `go.ed.linuxfoundation.org/lfed/sdk`.
Copy [lfed-cli-plugin-monkeysay](https://github.com/LF-Certification/lfed-cli-plugin-monkeysay) to start.
`lfed help plugins`, `lfed help environment` and `lfed help exit-codes` state the contract.

`plugin.Serve` gives every plugin the flags `--json`, `--jq`, `--quiet`, `--verbose` and `--no-color`, JSON help with `--help --json`, and the `lfed` error forms.
A plugin returns a `clierr.Error` to select an exit code from the shared table. A plugin uses 10 or more for an exit code of its own.
A plugin command that changes nothing on request MUST name the flag `--dry-run`. "Preview" is a platform term: a preview attempt provisions an environment.

## Design

`lfed` follows [cli.style](https://cli.style/). It departs from that guide in three places:

1. The plugin commands use the package manager verbs `install`, `remove`, `upgrade`, `search` and `info`, not `create`, `delete` and `get`. Users know these verbs from other package managers.
2. The flag that changes nothing is `--dry-run`, not `--preview`. "Preview" names a platform concept.
3. `--certificate-identity-regexp` and `--certificate-oidc-issuer` keep the `cosign` names, although they are not one word.

## Catalog

`catalog/plugins/<name>.yaml` lists each public plugin and its signer identity.
`make catalog` builds and validates `catalog/catalog.json`.
A push to `main` that changes `catalog/` runs `catalog-publish.yml`, which publishes and signs the catalog.
`lfed` pins that workflow identity. You MUST NOT rename the workflow file or the `main` branch.

## Develop

```sh
make build
make lint test tidy-check
make install-local
```

## Release

1. Run `scripts/create-release.sh cli` or `scripts/create-release.sh sdk`. Merge the changelog commit into `main`.
   For `cli`, the commit also refreshes `nix/vendor-hash`. This needs `nix` on `PATH`.
2. Run `scripts/create-release.sh tag cli|sdk` on the merged commit.
3. Push the tag. A `vX.Y.Z` tag runs `release.yml`, which also moves the `nix-release` branch to the tag commit. An `sdk/vX.Y.Z` tag publishes the SDK through the Go proxy.

## License

Apache-2.0. See [LICENSE](LICENSE).
