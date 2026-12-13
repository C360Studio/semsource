# Design read: SemSource's code-graph relationship model

Approved-by:

Track: design (a design read across `code-call-graph`, `code-reference-resolution` and `fusion-gateway`; its
recommendation may add Requirements or a language-server boot dependency). Scope set by the owner's decision of
2026-12-13 in the coordinator's session, "L: option 1", recorded on #709. `design.md` is left for a Fable architect.

## Why

Milestone L measured SemSource against grep+gopls on agent questions and lost badly, often while claiming to be
complete. Patching one question at a time (#655, #671, #702-#704) is paused until an outside read says what the
relationship model should be.

Evidence (all on beta.17):

- Inventory question: 2/11 with 2 wrong assertions (`scripts/scorecard/results/SUMMARY-beta17-regrade.md`); 3/11
  with Tier 1 (#667, PR #688).
- Six-question set (version 2002, PR #695): SemSource 10/52 settled with 6 wrong; grep+gopls 43/52 with 0 wrong;
  single-repository cross-kind 3/26 against 23/26.
- Relationship band 4/7 settled (#663, PR #666).
- Miss causes #702-#708; #655 (Go `parameter`/`returns`/`receiver` edges recorded, never walked); #671 (uses in
  function bodies give no edge); #672 / PR #699 (`doc_context`'s 20-node default cuts off ranks 24 and 37).

## The question

1. Which relationships does SemSource store per language, and which does the code lens walk for `code_impact` and
   `code_context`?
2. How does an answer decide `complete: true`, and why is it asserted beside known gaps (#670, #702-#704)?
3. Should `code_impact` use a language-server index (Go, TypeScript) instead of, or beside, its own edges? At what
   cost to boot, reseed, identity and deployment, and what stays SemSource's own (cross-repository, cross-kind)?
4. What would reaching 43/52 with 0 wrong take within v1 (agent question-answering, `ROADMAP.md` v1 gate)?

## What Changes

- `design.md` (architect) answers the four questions with file:line evidence and one recommendation, and maps
  #655, #671 and #702-#708 to absorbed, reshaped or dropped.
- No code. Follow-on work is filed or re-scoped from the approved design.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **To be written by the architect in `design.md` § Open Questions**, each with a recommended option; this section
  then lists them in plain words before the owner approves.

## Non-goals

- Code, reseeds or scorecard runs in this change.
- gopls parity inside one repository for its own sake (parity triage rule); SemEngine substrate changes (filed
  upstream if the design needs them).

## Consumers

SemTeams and SemDragon agents through `code_impact`, `code_context`, `code_search` and `doc_context`.
