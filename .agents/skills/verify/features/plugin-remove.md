# Remove a plugin

`lfed plugin remove <name>` deletes an installed plugin's dir so the name is no longer a command. Success prints the receipt `removed plugin <name>` on stderr and nothing on stdout. Removing a name that is not installed changes nothing and also exits `0`.

## Sub-features

- `remove-installed` removes a plugin that is installed.
- `remove-missing` leaves the plugin dir unchanged for a name that is not installed.
- `remove-json` reports the outcome as JSON.

## How to get to it (user POV)

- `lfed plugin remove hello`
- `lfed plugin remove hello --json`

## Driving it with lfed-verify

Preconditions:

- install-path has run on this run id.

- **remove-installed.** `lfed-verify run <id> remove -- plugin remove hello`. Exit `0`, empty stdout, stderr `removed plugin hello`. Then `lfed-verify run <id> remove-list -- plugin list --json` gives `[]`, `lfed-verify snapshot <id> remove-snapshot` shows an empty plugin dir, `lfed-verify run <id> remove-exec -- hello` exits `2` with stderr `lfed: unknown command "hello" for "lfed"` then `run: lfed --help`, and `lfed-verify run <id> remove-info -- plugin info hello` exits `4` with stderr `lfed: plugin "hello" is not installed` then `run: lfed plugin list`.
- **remove-missing.** `lfed-verify run <id> remove-missing -- plugin remove hello` when nothing is installed. Exit `0`, empty stdout, stderr `plugin hello is not installed (unchanged)`.
- **remove-json.** `lfed-verify run <id> remove-json -- plugin remove hello --json`. Exit `0`, empty stderr. Stdout is indented JSON equal to `{"name": "hello", "outcome": "removed"}` when `hello` is installed and `{"name": "hello", "outcome": "unchanged"}` when it is not.

## Gotchas

- Remove takes the plugin name, not the path or the source it was installed from. Passing a path or invalid name such as `./hello` exits `0` and reports `unchanged` without deleting anything.
- Removing a plugin is the only way to install the same name from a different catalog.
- Exit `0` does not say a plugin was removed. Read the receipt or the `outcome` key, and add the list and snapshot views.
- `-q` suppresses the receipt: exit `0`, empty stdout and stderr.
- `plugin remove` with no argument is exit `2`, stderr `lfed: missing argument; usage: lfed plugin remove <name> [flags]` then `run: lfed plugin remove --help`.
