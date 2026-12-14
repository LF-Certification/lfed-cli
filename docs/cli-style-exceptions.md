# cli.style Exceptions

`lfed` follows [cli.style](https://cli.style/docs/) as its single primary CLI
design standard (see [ADR 0002](adr/0002-follow-cli-style-with-explicit-exceptions.md)).
This file lists every agreed departure from that guide.

To propose a new exception, open a pull request adding an entry below with the
`cli.style` rule, what `lfed` does instead, and the rationale (citing precedent
CLIs such as `gh`, `kubectl`, or `stripe` where relevant). Adding an exception
requires maintainer quorum as defined in ADR 0002.

## Agreed exceptions

### 1. Package manager verbs for plugin commands

- **cli.style rule:** Use standard CRUD resource verbs (`create`, `delete`,
  `get`).
- **lfed behavior:** `lfed plugin` uses `install`, `remove`, `upgrade`,
  `search`, and `info`.
- **Rationale:** Plugins behave like installed packages. Users expect package
  manager verbs from tools such as `apt`, `brew`, and `gh extension`.

### 2. `--dry-run` instead of `--preview`

- **cli.style rule:** Name the no-op / simulation flag `--preview`.
- **lfed behavior:** Commands and plugins that support a no-op mode MUST name
  the flag `--dry-run`.
- **Rationale:** "Preview" is a platform term: a preview attempt provisions an
  environment. Reusing `--preview` for a read-only flag would be misleading,
  and `--dry-run` is well established across tools such as `kubectl`, `git`,
  and `rsync`.

### 3. Cosign certificate verification flag names

- **cli.style rule:** Prefer single-word flag names.
- **lfed behavior:** Signature verification flags keep the multi-word names
  `--certificate-identity-regexp` and `--certificate-oidc-issuer`.
- **Rationale:** These flags mirror `cosign` directly so operators can reuse
  existing Sigstore verification flags without translating names.
