# lfed plugin verification map

This directory is the maintained source for verifying lfed plugin management from the built binary. Read this index before driving, then use the matching feature file as the recipe.

## Baseline preconditions

- Run `.agents/skills/verify/lfed-verify launch <run-id>` and `lfed-verify doctor <run-id>` reports `doctor: ok`.
- The isolated plugin dir is empty unless a recipe's preconditions say otherwise.
- `./src/lfed-hello` (relative to the scratch dir, which is every command's cwd) is the locally built test plugin. Its name is `hello`, version `0.0.1`.
- `./src/lfed-sdkfixture` is the locally built SDK fixture plugin (`sdkfixture`, version `0.0.1`), exercising `sdk/plugin`, `sdk/iostreams`, `sdk/clierr`, `sdk/output`, and `sdk/httpc`.
- Offline journeys use only `./src/lfed-hello` and `./src/lfed-sdkfixture`. Networked journeys use only the public sample catalog entry `monkeysay` (`catalog/plugins/monkeysay.yaml`) and need https to ghcr.io and the Sigstore TUF root.

## Driving conventions

- Every command below is literal and runs as `lfed-verify run <run-id> <label> -- <args>`. `lfed-verify` means `.agents/skills/verify/lfed-verify`.
- Pass `--stdin <file>` before `--` on `run` to pipe stdin from a file, and `--bin <path>` to execute a standalone plugin binary instead of `bin/lfed`.
- Use `--json` for every assertion on list or upgrade output. Without it, `run` records tab-separated lines with no header, and an empty list records an empty stdout.
- Use `lfed-verify tty` only to observe the aligned table with a header that a terminal shows. Use `lfed-verify pty` (with optional `--input <file>`) for interactive prompts that read from a terminal on stdin. Use `run` for everything else.
- A command that changes state prints its receipt on stderr and nothing on stdout. Assert the receipt on the recorded `stderr`.
- Start a new run id per journey when a journey needs an empty plugin dir, or remove what the previous journey installed.

## Proof and skip reporting

- Each step's proof is the recorded `cmd`, `stdout`, `stderr`, and `exit`, plus a `snapshot` after any mutation.
- A mutation is proven only with a read-only second view: `plugin list --json`, a snapshot, or running the plugin.
- Report a networked journey that could not reach the network as unproven, with the stderr. Never report it as verified through the local-path journey.

## Feature entry contract

Each feature file starts with an H1 title and one paragraph describing the user-visible behavior, then exactly four H2 sections in this order: `Sub-features`, `How to get to it (user POV)`, `Driving it with lfed-verify`, `Gotchas`.

## Features

- [Install a plugin](./plugin-install.md) covers local path, catalog name, file catalog, OCI ref, reinstall, bad sources, and several arguments in one command. Primary feature.
- [List plugins](./plugin-list.md) covers the JSON and table views that prove an install landed.
- [Run an installed plugin](./plugin-run.md) covers dispatch of `lfed <name>` to the plugin binary.
- [Remove a plugin](./plugin-remove.md) covers removal, the unchanged outcome for a name that is not installed, and the JSON result.
- [Upgrade plugins](./plugin-upgrade.md) covers the dry-run plan and the local-plugin note.
- [Show plugin provenance](./plugin-info.md) covers `plugin info` for path, signed catalog, and unrecorded installs, its JSON keys against `plugin search`, and the not-installed error.
- [Exercise SDK plugin primitives](./sdk-plugin.md) covers piped stdin, structured output (`--json`/`--jq`/TSV), interactive PTY and non-interactive `plugin.Confirm`, structured `clierr` envelopes, and `sdk/httpc` against a local loopback server.
