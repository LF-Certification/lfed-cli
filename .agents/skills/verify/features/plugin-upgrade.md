# Upgrade plugins

`lfed plugin upgrade [<name>...]` resolves each installed plugin against the source recorded at install time and installs a newer compatible version. Local and pinned plugins are listed and left alone. It proves an install recorded its source correctly.

## Sub-features

- `upgrade-local-note` reports a path-installed plugin as not upgradable, with the reinstall command.
- `upgrade-dry-run` prints the plan without installing.
- `upgrade-catalog` checks a catalog-installed plugin against the catalog.
- `upgrade-pinned` leaves a `name@version` install alone.

## How to get to it (user POV)

- `lfed plugin upgrade`
- `lfed plugin upgrade --dry-run`
- `lfed plugin upgrade hello`

## Driving it with lfed-verify

Preconditions:

- install-path has run on this run id. Networked sub-features also need install-catalog.

- **upgrade-local-note.** `lfed-verify run <id> upgrade-local -- plugin upgrade --json`. Exit `0`, empty stderr, an array of one object `"name": "hello"`, `"from": "0.0.1"`, `"upgraded": false`, `"note": "installed from <scratch>/src/lfed-hello; reinstall with \"lfed plugin install <scratch>/src/lfed-hello\""`. Without `--json`, `lfed-verify run <id> upgrade-local-piped -- plugin upgrade` exits `0` with one tab-separated line and no header: `hello<TAB>0.0.1<TAB>-<TAB>installed from <scratch>/src/lfed-hello; reinstall with "lfed plugin install <scratch>/src/lfed-hello"`.
- **upgrade-dry-run.** `lfed-verify run <id> upgrade-dry -- plugin upgrade --dry-run --json`. Exit `0`, the same array as upgrade-local-note. A snapshot before and after shows the same `lfed-plugin.json`.
- **upgrade-catalog.** After install-catalog, `lfed-verify run <id> upgrade-catalog -- plugin upgrade monkeysay --json`. Exit `0`. When `monkeysay` is already newest, `upgraded` is `false` and `note` is `"current"`. On a `--dry-run` that would upgrade, `note` is `"dry run"`.
- **upgrade-pinned.** Install `monkeysay@<version>` (pick an older published version), then run `lfed-verify run <id> upgrade-pinned -- plugin upgrade --json`. Exit `0`, `upgraded` is `false`, and `note` is `"pinned to <version>; reinstall to change"` (or the digest for a digest pin).

## Gotchas

- One plugin's failure does not stop the others. The command prints every result, then exits non-zero with the wrapped `clierr` exit code (for example `4` when a named plugin is not installed, or `1` for a general error). Read every row.
- `--dry-run` on a catalog plugin still contacts the registry to compute the plan. It skips the install, not the network.
- The header `NAME  FROM  TO  RESULT` exists only on a terminal. Use `lfed-verify tty` to see it.
