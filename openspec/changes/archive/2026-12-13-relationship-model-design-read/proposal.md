# Design read: SemSource's code-graph relationship model

Approved-by: Coby Leuschke (2026-12-13) sha256:cf544c819b09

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

- **When a list says it is whole.** When a code tool lists what depends on a symbol, it calls the list whole only if the read worked and the index is known to record every kind of use for that language and kind of symbol. Most lists will say they may be partial at first.
- **Where code structure comes from.** For Go, SemSource builds its who-uses-what links with the language's own type checker while indexing and stores them beside today's links, which stay as the fallback. A trial measures seed time, image size and offline behaviour before any paused issue is closed into it.
- **How the Go links are built.** The trial runs the checker inside SemSource, so the image gains the Go toolchain and indexing needs each repository's dependencies from the network or a cache. Without them, answers fall back to today's links and say they may be partial.
- **What the v1 pass mark counts.** Key entries that neither SemSource nor search plus a language server can find are reported apart and leave the pass mark. Code structure inside one repository still counts.
- **Text inside code.** Quoted strings and field tags in code become findable by exact match, so a message subject, a route or a config key leads to the code that holds it.
- **The inventory's doc question.** The inventory asks the doc tool for a longer list of headings. The default size every other caller gets does not change.

## Non-goals

- Code, reseeds or scorecard runs in this change.
- gopls parity inside one repository for its own sake (parity triage rule); SemEngine substrate changes (filed
  upstream if the design needs them).

## Consumers

SemTeams and SemDragon agents through `code_impact`, `code_context`, `code_search` and `doc_context`.
