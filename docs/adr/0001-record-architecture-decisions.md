# ADR 0001: Record architecture decisions in the repository

Status: Accepted

## Context

Code and tests show what the CLI does. They rarely explain why we chose one
contract over another or which changes would break a plugin or a user workflow.
Contributors need that context when they revisit a decision.

## Decision

We use short Markdown architecture decision records (ADRs) based on
[Michael Nygard's format](https://cognitect.com/blog/2011/11/15/documenting-architecture-decisions).
Write an ADR for a choice that changes a public contract, assigns responsibility
between components, or introduces a dependency that would be costly to replace.
Use a commit message for routine implementation choices.

Record one decision per file in `docs/adr/`. Use the next four-digit number
and a short, lowercase, hyphenated name, such as `0001-record-architecture-decisions.md`.
Keep the number and filename stable so links continue to work.

Use this structure:

```markdown
# ADR NNNN: State the decision in a short title

Status: Proposed

## Context

Describe the problem and constraints that existed before the proposal.

## Decision

State what we propose to do, why, and where the commitment ends.

## Alternatives considered

Explain why we set aside other plausible choices. Omit this section if unnecessary.

## Consequences

Describe the benefits, costs, and effects on existing users.
```

Write for someone who did not take part in the discussion. Define unfamiliar
terms and use examples that readers can understand from this repository alone.
Aim for one or two pages.

Start with `Proposed`. Merging the document does not accept the proposal.
Change its status to `Accepted` when the maintainers explicitly adopt it,
or `Rejected` if they decide against it.

Clarify wording in place. To change an accepted decision, write a new ADR.
When the maintainers accept the new ADR, link the two records and mark the
old one `Superseded by` the new ADR.

## Consequences

Contributors can distinguish proposals from commitments and see why earlier
decisions changed. Maintainers must update both records when one decision
replaces another.
