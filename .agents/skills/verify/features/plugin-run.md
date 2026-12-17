# Run an installed plugin

An installed plugin becomes a top-level command: `lfed <name> [args]` runs the plugin binary with lfed's environment. This is the strongest proof an install worked, since it is what the user installed it for.

## Sub-features

- `run-args` passes arguments through to the plugin.
- `run-env` hands the plugin lfed's own `LFED_*` variables and passes inherited environment variables through.
- `run-json` returns the plugin's arguments and environment as JSON.
- `run-exit` propagates the plugin's exit code.
- `run-unknown` errors for a name that is not installed.

## How to get to it (user POV)

- `lfed hello a b` after installing the hello plugin.
- `lfed monkeysay hi` after installing monkeysay.

## Driving it with lfed-verify

Preconditions:

- install-path has run on this run id, so `hello` is installed.

- **run-args.** `lfed-verify run <id> run-args -- hello a b`. Exit `0`, empty stderr, last stdout line `args: a b`.
- **run-env.** Same output. Stdout includes lfed-injected variables (`LFED_CLI_VERSION=<version>`, `LFED_REEXEC=<repo>/bin/lfed`, and `LFED_OUTPUT=table`) plus inherited isolation variables from `lfed-verify` (`LFED_PLUGIN_DIR=<scratch>/plugins` and `LFED_CONFIG_DIR=<scratch>/config`).
- **run-json.** `lfed-verify run <id> run-json -- hello --json`. Exit `0`, indented JSON object with `"args": []` and `"env"` containing `"LFED_REEXEC=<repo>/bin/lfed"` and `"LFED_PLUGIN_DIR=<scratch>/plugins"`.
- **run-exit.** `lfed-verify run <id> run-exit -- hello fail`. Exit `3`, empty stdout and stderr.
- **run-unknown.** `lfed-verify run <id> run-unknown -- nosuchplugin`. Exit `2`, empty stdout, stderr `lfed: unknown command "nosuchplugin" for "lfed"` then `run: lfed --help`.

## Gotchas

- `lfed hello wait` prints `ready` and sleeps for an hour. Do not drive it through `run`, which waits for exit. If you need it, start it yourself, record its PID, and kill that PID.
- `lfed hello --json` returns `{"args": [...], "env": [...]}` for stable assertions.
- Exit `3` from `hello fail` is the plugin's own code passing through. It does not mean an lfed auth error.
- After `plugin remove hello`, `lfed hello` is `run-unknown`. That is the remove proof.
- A near name adds a suggestion to the first stderr line: `; did you mean "<name>"?`.
