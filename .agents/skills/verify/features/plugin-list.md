# List plugins

`lfed plugin list` shows each installed plugin with its version, compatibility status, catalog, source, and summary. It is the read-only view that proves an install or removal took effect. On a terminal it is a table with a header and aligned columns. When stdout is not a terminal it is one tab-separated line per plugin with no header.

## Sub-features

- `list-empty` shows no plugins in a fresh plugin dir.
- `list-json` returns one object per plugin with manifest fields, `source`, and `compatible`.
- `list-piped` shows the tab-separated lines that `run` records.
- `list-table` shows the human table on a terminal.

## How to get to it (user POV)

- `lfed plugin list`
- `lfed plugin list --json`

## Driving it with lfed-verify

Preconditions:

- Baseline from the README.

- **list-empty.** On a fresh run, `lfed-verify run <id> list-empty -- plugin list --json`. Exit `0`, stdout `[]`, empty stderr. Then `lfed-verify run <id> list-empty-plain -- plugin list`. Exit `0`, empty stdout, stderr `No plugins installed. Run "lfed plugin search <text>" to find one.`.
- **list-json.** After install-path, `lfed-verify run <id> list-json -- plugin list --json`. Exit `0`, one object, `"name": "hello"`, `"version": "0.0.1"`, `"summary": "Test plugin for pluginmgr"`, `"requires_lfed": ">=0.1.0 <1"`, `"source": {"type": "path", ...}`, `"compatible": true`.
- **list-piped.** `lfed-verify run <id> list-piped -- plugin list`. Exit `0`, empty stderr, stdout exactly one line with six tab-separated fields and no header: `hello<TAB>0.0.1<TAB>ok<TAB>-<TAB>path:<scratch>/src/lfed-hello<TAB>Test plugin for pluginmgr`.
- **list-table.** `lfed-verify tty <id> list-table -- plugin list`. Exit `0`, header `NAME   VERSION  STATUS  CATALOG  SOURCE  SUMMARY` with the columns aligned to the rows, then row `hello  0.0.1    ok      -        path:<scratch>/src/lfed-hello  Test plugin for pluginmgr`.

## Gotchas

- An empty list prints nothing on stdout, with or without a terminal. The hint goes to stderr. Assert on `--json`, which prints `[]`.
- The header exists only on a terminal. Under `run` the first stdout line is already a plugin.
- `<TAB>` stands for one tab character.
- `compatible` depends on the running lfed version. A dev build's version comes from `git describe`; the hello plugin requires `>=0.1.0 <1`, which a `0.1.x` build satisfies.
- The catalog column is `-` for path and OCI installs. Only catalog installs fill it.
