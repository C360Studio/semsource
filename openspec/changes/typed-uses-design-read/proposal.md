# Design read: type-checked uses for Rust and TypeScript, and whether Java and Python follow

Approved-by:

Track: design (a design read across `code-call-graph`, `code-reference-resolution` and `fusion-gateway`; its
recommendation may add Requirements, a runtime-image dependency or a boot-path step). Scope set by #717, filed on
the owner's instruction of 2026-12-13. `design.md` is written by a Fable architect.

## Why

The #709 design read chose a type-checked uses index built at ingest for Go, with the hand resolvers as the
fallback, and #712 trialled it. It decided nothing for the other v1 languages. Rust (#681) has no parser yet, and
cross-repository linking for Java and TypeScript (#682) would build on whatever relationship model those languages
get, so that model is decided here, before their code lands.

## The question

1. For Rust and TypeScript, should SemSource build a type-checked uses index at ingest as it does for Go, improve
   the hand resolvers, or do something else? What does each option cost in image size, seed time and offline
   behaviour, against #712's trial report?
2. Do Java and Python follow the same answer, or does their recommendation differ? This includes the seven
   signature-binding cases moved here from #718 (owner ruling "#718: option A"), which must be fixed before the
   receiver, parameter and return roles are walked for those languages.
3. Which of #681, #682 and #704 does the recommendation absorb, reshape or leave as they are? #796 (TypeScript
   and Svelte string literals) is read alongside.

## What Changes

- `design.md` answers the three questions with file:line evidence and one recommendation per decision.
- No code. Follow-on work is filed or re-scoped from the approved design.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- The architect's read adds one bullet per decision here.

## Non-goals

- Product code, reseeds, image builds or scorecard runs in this change.
- The Go trial (#712), except as evidence; value tracing through tables and struct fields (#715).
- Language-server parity inside one repository for its own sake (parity triage rule); SemEngine substrate changes
  (filed upstream if the design needs them).

## Consumers

SemTeams and SemDragon agents through `code_impact`, `code_context` and `code_search`.
