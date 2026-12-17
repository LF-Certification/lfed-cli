# ADR 0002: Follow cli.style as the primary CLI standard

Status: Accepted

## Context

`lfed` is a host CLI with an extensible plugin ecosystem. Every command and
plugin exposes verbs, flags, output formats, exit codes, and error messages to
both humans and scripts.

Without one default design standard, commands and plugins drift into a mix of
incompatible conventions and pull requests turn into recurring style debates.
At the same time, no single style guide fits every case: a rule can clash with
domain terminology (such as `--preview`, where "preview" names a platform
attempt) or feel awkward compared to widely used CLIs (such as deep subcommand
nesting compared to `gh`).

## Decision

We adopt [cli.style](https://cli.style/docs/) as the single primary design
standard for `lfed`, its plugin SDK (`sdk/`), and first-party plugins.

1. **Comply by default.** Contributors make a genuine effort to follow
   `cli.style` before proposing a departure.
2. **One primary standard, not a blend.** We do not combine multiple CLI style
   guides as co-equal authorities. Established CLIs such as GitHub (`gh`),
   Kubernetes (`kubectl`), and Stripe (`stripe`) may be cited as precedent to
   justify a specific exception, not as alternative standards.
3. **Explicit exceptions require a strong argument and quorum.** A departure
   from `cli.style` is allowed only when a contributor presents a concrete
   argument for why `cli.style` is a poor fit and a quorum of active
   maintainers approve it on the pull request that records the exception.
4. **Maintain one guidelines digest and exception list.** Approved departures
   and a concise summary of common `cli.style` rules live together in
   [`docs/cli-style-guidelines.md`](../cli-style-guidelines.md), not ad hoc in
   individual commands. Each exception records the `cli.style` rule, what
   `lfed` does instead, and the rationale or precedent. A broad structural
   exception that changes command design across the CLI may also carry its own
   ADR linked from that file.

This decision governs CLI interface style. It does not dictate internal code
architecture or third-party plugins distributed outside our catalogs.

## Alternatives considered

- **Blend multiple CLI guides.** Adopting rules from `cli.style`, `gh`,
  `kubectl`, and `stripe` side by side leaves contributors guessing which guide
  wins when two rules conflict.
- **Strict `cli.style` compliance with no exceptions.** Eliminates debate, but
  forces awkward ergonomics where `cli.style` collides with domain terms or
  established user expectations (such as package-manager verbs for plugins or
  `--dry-run` instead of `--preview`).
- **Case-by-case review with no standard.** Forces maintainers to relitigate
  naming, flags, and output behavior on every pull request and leads to drift
  between the host binary and plugins.

## Consequences

- Contributors and coding agents have one local reference
  (`docs/cli-style-guidelines.md`) covering common `cli.style` rules and every
  approved exception, with `cli.style` as the full upstream standard.
- Style discussions narrow to a concrete question: does this case justify adding
  an exception to `docs/cli-style-guidelines.md`?
- Maintainers must keep the exception list short and require quorum for every
  addition. If the list grows long enough to rival the primary standard, we
  should revisit whether `cli.style` is still the right default.
- Changing this policy requires a new ADR that supersedes this one.
