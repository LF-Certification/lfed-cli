# CLI Style Guidelines

This document defines CLI design rules for `lfed`, its plugin SDK (`sdk/`), and first-party plugins. Read this digest before you add or change a command, flag, output format, or exit code.

## Baseline

- Follow [cli.style](https://cli.style/docs/) as the single primary CLI design standard (see [ADR 0002](adr/0002-follow-cli-style-with-explicit-exceptions.md)).
- Apply this document first when an agreed exception overrides `cli.style`.
- Do not load the full `cli.style` guide unless this digest does not cover your case.
- To propose a new exception, open a pull request that adds an entry under `House overrides` with the `cli.style` rule, the `lfed` behavior, and the rationale. Cite precedent CLIs such as `gh`, `kubectl`, or `stripe` where relevant. Adding an exception requires maintainer quorum as defined in ADR 0002.

## House overrides

1. **Package manager verbs for plugin commands (overrides cli.style #05).**
   - **cli.style rule:** Reuse standard CRUD resource verbs (`create`, `get`, `list`, `describe`, `update`, `delete`, `run`, `preview`).
   - **lfed behavior:** `lfed plugin` uses `install`, `remove`, `upgrade`, `search`, and `info`.
   - **Rationale:** Plugins behave like installed packages. Users expect package manager verbs from tools such as `apt`, `brew`, and `gh extension`.
2. **`--dry-run` instead of `--preview` (overrides cli.style #09, #16, #17).**
   - **cli.style rule:** Name the no-op simulation flag `--preview`.
   - **lfed behavior:** Commands and plugins that support a no-op mode MUST name the flag `--dry-run`.
   - **Rationale:** "Preview" is a platform term. A preview attempt provisions an environment. Reusing `--preview` for a read-only flag would mislead users, and `--dry-run` is well established across tools such as `kubectl`, `git`, and `rsync`.
3. **Multi-word flag names matching domain attributes or upstream tools (overrides cli.style #17).**
   - **cli.style rule:** Prefer single-word flag names.
   - **lfed behavior:** Prefer kebab-case multi-word flag names when a flag maps to a multi-word domain model attribute (for example, `--candidate-username`, `--candidate-timezone`, `--assessment-code`) or mirrors an established upstream tool's flags (such as `cosign`'s `--certificate-identity-regexp` and `--certificate-oidc-issuer`). Use single-word names when no multi-word domain attribute or upstream convention applies.
   - **Rationale:** Matching domain model attributes avoids ambiguous abbreviations (such as shortening `candidate_username` to `--candidate` alongside `candidate_name` and `candidate_timezone`, or `assessment_code` alongside `assessment_track`) and keeps CLI flags predictable for humans, scripts, and agents working against service APIs. Preserving upstream flag names lets operators reuse flags from tools such as `cosign` without translating names.
4. **`init` for scaffolding local workspace directories (overrides cli.style #05).**
   - **cli.style rule:** Reuse standard CRUD resource verbs (`create`, `get`, `list`, `describe`, `update`, `delete`, `run`, `preview`).
   - **lfed behavior:** Commands and plugins that scaffold a new local workspace or item directory MAY use `init` instead of `create`.
   - **Rationale:** Scaffolding local files on disk differs from creating a remote platform resource. `init` is the established convention across developer tools such as `git init`, `go mod init`, `npm init`, and `terraform init`, and avoids confusion with creating remote records.

## Grammar and naming

- Structure commands as `lfed <noun> <verb> <target> --<modifier>` (cli.style #01).
- Use subcommands instead of mode flags (cli.style #02).
- Split conflicting actions into separate subcommands so invalid flag combinations cannot be expressed (cli.style #03).
- Reuse a small shared verb set (`create`, `get`, `list`, `describe`, `update`, `delete`, `run`) across nouns (cli.style #05).
- Pass the target as a positional argument and every other option as a named flag. Never put an optional positional argument before a required one (cli.style #06).
- Honor `--` as the end of flags (cli.style #07).
- Name flags after the user-visible outcome rather than internal mechanisms. Prefer kebab-case multi-word names when matching domain model attributes or upstream tool flags (House override #3), and single-word names otherwise (cli.style #16, #17).

## Flags, configuration, and precedence

- Make the common path work with no flags and no prior config file (cli.style #08, #14).
- Keep shared flag names consistent across the host CLI and plugins (cli.style #09): `--json`, `--jq`, `--dry-run`, `--yes` (`-y`), `--quiet` (`-q`), `--verbose` (`-v`, overrides `--quiet`), `--no-color`, and `--help` (`-h`).
- Reserve short flags for common interactive options. Use long flags in scripts and documentation (cli.style #10).
- Resolve configuration in strict precedence order: flags > environment > project > user > system > defaults (cli.style #11).
- Store config, state, data, and cache in standard XDG and platform directories. Never write credentials or state into the working directory or edit shell profiles unasked (cli.style #13, #56).
- Read stdin when no input file is given and write data to stdout so commands compose (cli.style #15; use `IOStreams.ReadArg` and `IOStreams.ReadArgs`).

## Output and streams

- Keep streams typed. Write pure data to stdout and everything else (progress, warnings, errors, prompts, debug logs) to stderr (cli.style #28).
- Print little by default and say little on success. Expand detail only under `--verbose` (cli.style #29, #31).
- Support `--json` (and `--jq` through the SDK) on every command that returns data, generated from the same values as human output (cli.style #30).
- Never rely on color alone to convey meaning. Disable color when the target stream is not a TTY, when `NO_COLOR`, `CLICOLOR=0`, or `TERM=dumb` is set, or when `--no-color` is passed (cli.style #32).
- Show spinners and progress bars only when stderr is a TTY. Without a TTY, print nothing or concise milestone lines (cli.style #33, #34).
- Treat an empty result as success (exit `0`). Print `[]` under `--json`, zero lines when piped as plain text, and a helpful message on a TTY (cli.style #35).
- Keep piped plain output line-oriented (one tab-separated record per line, no header or box drawing) and stream incremental output where possible (cli.style #36, #37).

## Interaction, safety, and help

- Give every prompt, confirmation, and editor input a non-interactive flag equivalent so commands work in scripts, CI, and agents (cli.style #38).
- Check TTY status independently for stdin, stdout, and stderr (cli.style #39).
- When interactive, prompt only for missing required values. Without a TTY, fail immediately with exit code `2` and name the missing flag (cli.style #40; use `plugin.RequireFlags`).
- Scale confirmation to recovery cost (cli.style #20):
  - Undoable changes run immediately.
  - Recoverable changes run by default and support `--dry-run`, showing the change diff rather than a summary (cli.style #18).
  - Unrecoverable deletions prompt `y/N` on a TTY or accept `--yes` (use `plugin.Confirm`).
  - Catastrophic or bulk destructive actions print what will be affected and require `--confirm <target>`.
- Make mutations idempotent or fail cleanly without partial state. Write files atomically and avoid hidden side effects in read-only commands (cli.style #19, #21, #48).
- Handle `SIGINT` and `SIGTERM` promptly, clean up temporary state, and exit `130` or `143` (cli.style #41).
- Generate help text, shell completions, and `help --json` from the Cobra command tree, and include concrete examples on every command (cli.style #22 to #26).

## Errors, exit codes, and compatibility

- Lead errors with one clear sentence on stderr. When a command fixes the failure, print a second `run: <command>` line. Put internal details behind `--verbose` (cli.style #43, #45).
- Under `--json`, print one JSON error line on stderr: `{"error":{"code":"...","exit_code":3,"message":"...","run":"...","retryable":false}}` (cli.style #46).
- Return shared exit codes from `sdk/clierr` and never renumber them (cli.style #44):

| Exit | Code | Meaning |
| --- | --- | --- |
| `0` | none | Success, including empty results |
| `1` | `ERROR` | General runtime or network error |
| `2` | `USAGE` | Invalid command, flag, or argument |
| `3` | `AUTH_REQUIRED` | Missing or expired login, or permission denied |
| `4` | `NOT_FOUND` | Named resource or plugin does not exist |
| `5` | `CONFLICT` | Current state blocks the command |
| `6` | `UNTRUSTED` | Signature or checksum check failed |
| `10+` | custom | Plugin-specific exit codes (`7` to `9` reserved by `lfed`) |
| `130` | none | Stopped by `SIGINT` |
| `143` | none | Stopped by `SIGTERM` |

- Preserve backward compatibility. Keep aliases for renamed commands and flags, warn on stderr with a removal date before deprecating, and treat `--json` output schemas as additive-only (cli.style #49 to #51).
- Never accept secrets as command-line arguments. Read them from the system keychain, stdin, a file path, or an environment variable (cli.style #54).
