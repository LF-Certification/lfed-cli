# AGENTS.md

`lfed` is a host CLI and published Go plugin SDK.

## Repo & Modules

This repository has two Go modules:

- `.` — host CLI (`go.ed.linuxfoundation.org/lfed`: `cmd/`, `internal/`)
- `sdk/` — plugin SDK (`go.ed.linuxfoundation.org/lfed/sdk`)

`go test ./...` at the repo root silently skips `sdk/`. Always run checks across both modules:

```sh
devbox run -- make lint test tidy-check
devbox run -- make sdk-apidiff   # also run when touching sdk/
```

## CLI & SDK Design Contract

- Read `docs/cli-style-guidelines.md` before adding or changing any command, flag, output format, or exit code. Exceptions require maintainer quorum per `docs/adr/0002-follow-cli-style-with-explicit-exceptions.md`.
- New `sdk/` helpers must route I/O through `*iostreams.IOStreams` (no raw `os.Stdin`, `os.Stdout`, or `os.Stderr`), avoid new package-global mutable state, and preserve additive-only API compatibility.

## Verification & PR Evidence

- Prove CLI, plugin, and SDK changes against the built binary using `.agents/skills/verify/lfed-verify` (see `.agents/skills/verify/SKILL.md`), not unit tests alone.
- Put concrete verification evidence (commands run and observed output) in the `## ✅ Testing` section of the org-wide pull request template.

## Un-lintable Invariants

- **Pinned Sigstore identities:** Never rename `.github/workflows/release.yml`, `.github/workflows/catalog-publish.yml`, or the `main` branch. Released binaries pin those identities for self-update and catalog verification.
- **Compatibility:** Never renumber `sdk/clierr` exit codes. Treat `--json` output schemas and exported `sdk/` symbols as additive-only. Before cutting `sdk/v1.0.0`, switch `Makefile`'s `sdk-apidiff` default and `.github/workflows/pr.yml`'s `sdk-apidiff` step from diffing `origin/main` to diffing the latest `sdk/v1.*` tag so breaking changes can never land on `main` post-1.0.
- **Conventional Commits:** Use Conventional Commits for all commits. `scripts/create-release.sh` derives separate `cli` (outside `sdk/`) and `sdk` (`sdk/**`) changelogs and semver tags from commit history.
- **Linter suppressions:** Never add a bare `// #nosec` or linter suppression without an inline `-- <reason>` justification.

## Trust Loop

When a review correction repeats, move it as high up the pyramid as possible:

1. Code or API design (make the mistake unrepresentable)
2. Static check or test
3. `.agents/skills/verify/` recipe
4. `AGENTS.md` (last resort)

Periodically ablate rules in `AGENTS.md` that no longer change agent behavior.
