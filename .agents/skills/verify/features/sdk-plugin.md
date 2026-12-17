# Exercise SDK plugin primitives

The `sdkfixture` plugin exercises the shared lfed plugin SDK end-to-end: piped stdin and structured output (`--json`, `--jq`, and TSV/table views via `plugin.Printer` and `sdk/output`), interactive and non-interactive confirmation prompts (`plugin.Confirm` and `sdk/iostreams`), structured error envelopes and exit codes (`sdk/clierr`), and authenticated JSON HTTP requests (`sdk/httpc`) against a local loopback stub server.

## Sub-features

- `echo-arg` prints an argument in TSV, `--json`, and `--jq` forms via `plugin.Printer` and `output.PrintOne`.
- `echo-stdin` reads a line from piped stdin when passed `-`, proving stdin flows through `lfed` to a plugin.
- `confirm-noninteractive` refuses to prompt without a terminal on stdin (exit `2` naming `--yes`), and succeeds when `--yes` is passed.
- `confirm-pty` drives `plugin.Confirm` under a PTY with `y` (exit `0`, prompt on stderr, clean result on stdout) and `n` (exit `1`, aborted on stderr).
- `prompt-noninteractive` refuses to prompt for missing required flags without a terminal, under `CI=true`, with `--no-input`, or under `--json`/`--jq` (exit `2` naming the missing flag(s)), and succeeds when all required flags are supplied.
- `prompt-pty` drives `plugin.RequireFlags` under a PTY: prompts on stderr for missing flags only, re-prompts on empty or invalid input, prints a shell-quoted `run:` hint on stderr, keeps stdout clean, and aborts on EOF (exit `1`).
- `fail-envelope` proves `clierr.New(clierr.NotFound, ...).WithRun(...)` prints plain `run:` guidance and a single-line `--json` error envelope on stderr with exit code `4`.
- `fetch-loopback` exercises `httpc.Client.Do` against a local loopback HTTP stub server (both standalone via `--bin` and dispatched through `lfed`), proving Bearer auth, JSON array rendering, and HTTP status-to-exit-code mapping.

## How to get to it (user POV)

- `lfed plugin install ./src/lfed-sdkfixture`
- `lfed sdkfixture echo hello --json`
- `printf 'from-pipe\n' | lfed sdkfixture echo -`
- `lfed sdkfixture confirm` (interactive) or `lfed sdkfixture confirm --yes --json`
- `lfed sdkfixture prompt` (interactive) or `lfed sdkfixture prompt --name alpha --count 3 --json`
- `lfed sdkfixture fail --json`
- `lfed sdkfixture fetch http://127.0.0.1:<port> --json` or `./src/lfed-sdkfixture fetch http://127.0.0.1:<port> --json`

## Driving it with lfed-verify

Preconditions:

- Baseline from the README. `S` below is the scratch dir that launch prints.
- Install the fixture plugin once: `lfed-verify run <id> sdk-install -- plugin install ./src/lfed-sdkfixture`, then `lfed-verify snapshot <id> sdk-install-snap`.

- **echo-arg.** `lfed-verify run <id> sdk-echo-tsv -- sdkfixture echo hello` (exit `0`, stdout `MESSAGE<TAB>hello` and `SOURCE<TAB>arg`), `lfed-verify run <id> sdk-echo-json -- sdkfixture echo hello --json` (exit `0`, indented JSON equal to `{"message": "hello", "source": "arg"}`), and `lfed-verify run <id> sdk-echo-jq -- sdkfixture echo hello --jq .message` (exit `0`, stdout `hello`).
- **echo-stdin.** Write a stdin file: `printf 'piped line\n' > "$S/echo.in"`. Run `lfed-verify run <id> sdk-echo-stdin --stdin "$S/echo.in" -- sdkfixture echo - --json`. Exit `0`, empty stderr, indented JSON equal to `{"message": "piped line", "source": "stdin"}`, and `.verify-evidence/<id>/sdk-echo-stdin/stdin` holds `piped line`.
- **confirm-noninteractive.** `lfed-verify run <id> sdk-confirm-notty -- sdkfixture confirm`: exit `2`, empty stdout, stderr `lfed sdkfixture: confirmation required; pass --yes`. With `--json`: `lfed-verify run <id> sdk-confirm-notty-json -- sdkfixture confirm --json` exits `2` and stderr is the single line `{"error":{"code":"USAGE","exit_code":2,"message":"confirmation required; pass --yes","retryable":false}}`. With `--yes`: `lfed-verify run <id> sdk-confirm-yes -- sdkfixture confirm --yes --json` exits `0`, empty stderr, indented JSON equal to `{"confirmed": true}`.
- **confirm-pty.** Create input files: `printf 'y\n' > "$S/yes.in"` and `printf 'n\n' > "$S/no.in"`.
  - Accept: `lfed-verify pty <id> sdk-confirm-pty-yes --input "$S/yes.in" -- sdkfixture confirm`. Exit `0`, stderr contains `Proceed? [y/N]: `, stdout is TSV `CONFIRMED\ttrue` (unmixed with the prompt), and `input` is saved in the evidence dir.
  - Decline: `lfed-verify pty <id> sdk-confirm-pty-no --input "$S/no.in" -- sdkfixture confirm`. Exit `1`, empty stdout, stderr contains `Proceed? [y/N]: ` and `lfed sdkfixture: aborted`.
  - Structured output without `--yes`: `lfed-verify pty <id> sdk-confirm-pty-json --input "$S/yes.in" -- sdkfixture confirm --json`. Exit `2`, empty stdout, stderr is the single JSON line `{"error":{"code":"USAGE","exit_code":2,"message":"confirmation required; pass --yes","retryable":false}}`.
- **prompt-noninteractive.**
  - Missing flags off a TTY: `lfed-verify run <id> sdk-prompt-notty -- sdkfixture prompt`: exit `2`, empty stdout, stderr `lfed sdkfixture: missing required flags: --name, --count` and `run: lfed sdkfixture prompt --help`.
  - Missing single flag with `--json`: `lfed-verify run <id> sdk-prompt-notty-json -- sdkfixture prompt --name alpha --json`: exit `2`, empty stdout, stderr is the single JSON line `{"error":{"code":"USAGE","exit_code":2,"message":"missing required flag: --count","run":"lfed sdkfixture prompt --help","retryable":false}}`.
  - All required flags supplied: `lfed-verify run <id> sdk-prompt-flags -- sdkfixture prompt --name alpha --count 3 --json`: exit `0`, empty stderr, indented JSON equal to `{"name": "alpha", "count": 3}`.
- **prompt-pty.**
  - Interactive prompt with empty and invalid retry: `printf '\nmy item\nnotanint\n3\n' > "$S/prompt.in"`, then `lfed-verify pty <id> sdk-prompt-pty --input "$S/prompt.in" -- sdkfixture prompt`. Exit `0`, stderr prompts for `Name: ` and `Count: `, reports `--name is required` and `invalid argument "notanint" for "--count" flag:`, ends with `run: lfed sdkfixture prompt --count 3 --name 'my item'`, and stdout is TSV `NAME\tmy item` and `COUNT\t3` (unmixed with prompts).
  - Prompt only missing flag when one is already set: `printf '2\n' > "$S/count.in"`, then `lfed-verify pty <id> sdk-prompt-pty-partial --input "$S/count.in" -- sdkfixture prompt --name alpha`. Exit `0`, stderr prompts only for `Count: ` and prints `run: lfed sdkfixture prompt --count 2 --name alpha`, stdout is TSV `NAME\talpha` and `COUNT\t2`.
  - Structured output (`--json`/`--jq`), `CI=true`, and `--no-input` under PTY: `lfed-verify pty <id> sdk-prompt-pty-json -- sdkfixture prompt --json` and `lfed-verify pty <id> sdk-prompt-pty-jq -- sdkfixture prompt --jq .name` exit `2` with the single JSON `USAGE` envelope and never prompt; `CI=true lfed-verify pty <id> sdk-prompt-pty-ci -- sdkfixture prompt` and `lfed-verify pty <id> sdk-prompt-pty-noinput -- sdkfixture prompt --no-input` exit `2` naming `--name, --count` without prompting.
  - EOF under PTY: `printf '\x04' > "$S/eof.in"`, then `lfed-verify pty <id> sdk-prompt-pty-eof --input "$S/eof.in" -- sdkfixture prompt`. Exit `1`, empty stdout, stderr contains `Name: ` and `lfed sdkfixture: aborted`, and does not print a `run:` hint.
- **fail-envelope.** `lfed-verify run <id> sdk-fail-plain -- sdkfixture fail`: exit `4`, empty stdout, stderr `lfed sdkfixture: item not found` then `run: lfed sdkfixture echo ok`. `lfed-verify run <id> sdk-fail-json -- sdkfixture fail --json`: exit `4`, empty stdout, stderr one JSON line `{"error":{"code":"NOT_FOUND","exit_code":4,"message":"item not found","run":"lfed sdkfixture echo ok","retryable":false}}`.
- **fetch-loopback.** Start a short-lived Python loopback stub server in scratch on `127.0.0.1` (ephemeral port `0`, recording its PID and port, returning `[{"id":"1","name":"alpha"},{"id":"2","name":"beta"}]` for `GET /items` when `Authorization: Bearer test-token` is present, or `401`/`403`/`404` on error paths). Drive the standalone binary with `lfed-verify run <id> sdk-fetch-standalone --bin "$S/src/lfed-sdkfixture" -- fetch "http://127.0.0.1:$PORT" --json` and the installed plugin with `lfed-verify run <id> sdk-fetch-tsv -- sdkfixture fetch "http://127.0.0.1:$PORT"`. Exit `0` each: standalone JSON returns the two-item array, TSV prints `1<TAB>alpha` and `2<TAB>beta` with no header off a terminal. Also drive `401` (exit `3` with `run: lfed auth login`), `403` (exit `3` with no `run:` line), and `404` (exit `4`). Kill the stub server PID when done.

## Gotchas

- `lfed-verify pty` attaches the PTY to stdin and stderr while capturing stdout on a pipe so stdout stays unmixed with interactive prompts. Pass `--all-streams` only if you want stdout inside the PTY too.
- `plugin.Confirm` / `plugin.ConfirmCmd` print the prompt to stderr, not stdout, and prompt only when both stdin and stderr are terminals, `CI` is unset, and structured output (`--json`/`--jq`) is off; under `lfed-verify run` (even with `--stdin`), stdin is a regular file, not a TTY, so `confirm` rejects without `--yes`. It also accepts `-y` and `yes` (case-insensitive).
- `httpc.New` rejects plain `http://` for non-loopback hosts. Bind the Python stub server strictly to `127.0.0.1` (or `localhost`), record its PID, and kill that exact PID after the fetch steps so nothing lingers.
- Standalone invocations (`--bin "$S/src/lfed-sdkfixture"`) format plain errors with the binary prefix `lfed-sdkfixture:`, while invocations through `lfed` (`lfed sdkfixture ...`) format them with `lfed sdkfixture:`.
- `plugin.Serve` recovers panics as crash reports (exit `1`), but `sdkfixture` does not expose a panic subcommand yet. Crash recovery is currently covered by unit tests in `sdk/plugin/serve_test.go`.
