---
name: verify
description: Drive the real lfed CLI binary to prove plugin management and SDK plugins work the way a user sees them, covering `lfed plugin install` (local path, catalog name, OCI ref), `plugin list`, running plugins, `plugin remove`, `plugin upgrade`, `plugin info`, and `sdkfixture` (piped stdin, structured output, PTY prompts, `clierr` envelopes, and `httpc`). Use after changing anything under internal/cmd/plugin, internal/pluginmgr, or sdk/, or whenever a claim about plugin or SDK behavior needs evidence from the built binary rather than unit tests.
---

# Verify lfed plugin management

The surface is a short-lived Go CLI, `bin/lfed`. There is no server. Every command runs in an isolated set of directories so a run never reads or writes the user's real plugin dir, config, credentials, or caches. `make test` covers units; this skill proves the built binary.

All steps go through the helper `.agents/skills/verify/lfed-verify` (run from the repo root). Read [features/README.md](features/README.md) before driving, then use the matching feature file as the recipe.

## Launch

```sh
.agents/skills/verify/lfed-verify launch [<run-id>]
```

It runs `make build` (writes `bin/lfed`), builds the test plugins `internal/pluginmgr/testdata/helloplugin` to `<scratch>/src/lfed-hello` and `internal/pluginmgr/testdata/sdkfixture` to `<scratch>/src/lfed-sdkfixture`, and creates the scratch dir `${TMPDIR:-/tmp}/lfed-verify-<run-id>`. Ready is the final line `ready`; the lines above it print the run id, scratch dir, evidence dir, and test plugin paths. Omit the run id to get a timestamped one. Launch refuses a run id whose scratch dir exists, so two runs never share state; parallel runs are safe with distinct ids.

Isolation, applied by `run`, `tty`, `pty`, `snapshot`, and `doctor`:

- `LFED_PLUGIN_DIR=<scratch>/plugins`, `LFED_CONFIG_DIR=<scratch>/config`, `LFED_STATE_DIR=<scratch>/state`.
- `XDG_CACHE_HOME=<scratch>/cache`. lfed keeps the verified catalog cache and the Sigstore TUF root under `os.UserCacheDir()`, which reads this variable on Linux. On macOS `os.UserCacheDir()` ignores it and uses `~/Library/Caches`, so a networked journey there writes the real cache.
- `XDG_DATA_HOME`, `XDG_CONFIG_HOME`, `XDG_STATE_HOME` also point into scratch. `LFED_CATALOG` and `LFED_CONTEXT` are unset.
- The working directory is the scratch dir, so `./src/lfed-hello` and `./src/lfed-sdkfixture` name the built test plugins.

## Doctor

```sh
.agents/skills/verify/lfed-verify doctor <run-id>
```

Read-only. Checks `bin/lfed` runs, no `.go` file under `cmd`, `internal`, or `sdk` is newer than `bin/lfed` (a stale binary proves nothing about your change; rerun `make build`), the scratch dir and both test plugins exist, and the evidence dir exists. It prints how many plugins the isolated plugin dir holds. Exit 0 and `doctor: ok` means drive.

## Drive

```sh
.agents/skills/verify/lfed-verify run <run-id> <label> [--stdin <file>] [--bin <path>] -- <args...>
.agents/skills/verify/lfed-verify tty <run-id> <label> [--bin <path>] -- <args...>
.agents/skills/verify/lfed-verify pty <run-id> <label> [--input <file>] [--bin <path>] [--all-streams] -- <args...>
.agents/skills/verify/lfed-verify snapshot <run-id> <label>
```

- `run` executes `bin/lfed <args>` (or `<path>` when `--bin` is given) with stdin from `/dev/null` (or `<file>` when `--stdin` is given, also copied to `<label>/stdin`) and stdout to a file, so stdout is not a terminal. lfed then prints a list as one record per line, tab-separated, with no header, and a single-record view such as `plugin info` as `KEY<TAB>value` lines. An empty list prints nothing on stdout. `run` prints and records the command, stdout, stderr, and exit code.
- `tty` runs the same command under a PTY with `script -qefc` from util-linux. Use it to observe the table a user sees on a terminal: a header row and aligned columns. Under `tty`, stdout and stderr arrive merged in `stdout`, with ANSI colors and CRLF line ends.
- `pty` runs the command under a Python 3 stdlib `pty` for interactive prompts. By default it attaches the PTY to stdin and stderr while capturing stdout on a separate pipe so structured output is not mixed with prompt text; pass `--all-streams` to attach stdout to the PTY as well. Pass `--input <file>` to feed interactive lines (also copied to `<label>/input`).
- `snapshot` records the isolated plugin dir tree and every `<name>/lfed-plugin.json`.

A command that changes state prints a one-line receipt on stderr, with or without a terminal, and nothing on stdout: `installed <name> <version> from <source>`, `removed plugin <name>`, `plugin <name> is not installed (unchanged)`. `--quiet` suppresses the receipt. With `--json` the receipt is not printed and stdout carries a JSON result. A receipt is not proof. Prove an install with all three of the exit code, `plugin list --json`, and a `snapshot` showing `<name>/lfed-<name>` and `<name>/lfed-plugin.json`.

An error is `lfed: <message>` on stderr, then a second line `run: <command>` when a command fixes it. With `--json` an error is one JSON line on stderr: `{"error":{"code":"NOT_FOUND","exit_code":4,"message":"...","run":"...","retryable":false}}`. Exit codes: `0` ok, `1` general error, `2` usage, `3` auth, `4` not found, `5` conflict, `6` untrusted, `130` SIGINT, `143` SIGTERM. A plugin's own exit code passes through.

Labels become evidence subdirectories. Use `<feature>-<step>`, for example `install-path-list`.

## Evidence

Evidence lives at `.verify-evidence/<run-id>/` in the repo root, which `.gitignore` excludes. Each `run`, `tty`, or `pty` writes `<label>/cmd`, `stdout`, `stderr`, `exit` (plus `stdin` for `run --stdin` and `input` for `pty --input`). Each `snapshot` writes `<label>/plugin-dir.txt`. Launch writes `version` and `revision` (the git HEAD).

Proof standards:

- Drive the CLI as a user types it. No calls into Go packages, no hand-written plugin dirs.
- Capture the action and the resulting state. An install proof is the install's exit code plus a second, read-only view: `plugin list --json` and a snapshot, and ideally running the plugin.
- A failing journey is a result. Record it with its stderr and exit code; never loosen the expected outcome to make it pass.
- Networked journeys hit ghcr.io and the Sigstore TUF root for real. Do not swap in `--allow-unsigned` to get past a verify failure; that skips the check under test.

## Cleanup

```sh
.agents/skills/verify/lfed-verify cleanup <run-id>
```

Removes only `${TMPDIR:-/tmp}/lfed-verify-<run-id>`. The evidence dir stays. Nothing long-running is started, so there are no processes to kill, except `lfed hello wait`, which sleeps for an hour; if you drive it, kill the PID you started, never by name. Run cleanup after a failed attempt too. Delete `.verify-evidence/<run-id>` by hand once the proof is no longer needed.

## Helpers

- `.agents/skills/verify/lfed-verify` is the only helper. Run it with no arguments for usage. It needs bash, go, make, python3 (doctor's count and `pty`), and `script` from util-linux (only for `tty`).
