# Doc passages link to the code symbols they mention

Approved-by:

Track: design (adds Requirements in a new `doc-code-links` capability and touches `doc-passage-chunking`,
`entity-staleness` and `fusion-gateway` behaviour). Scope: #608, design only; implementation is filed from it.

## Why

"Which ADRs and specs govern this package or symbol" is answered today only by search: no predicate links a doc
passage to a code entity (`source/ast/predicates.go:39-64`, `handler/doc/entities.go:206-232`). The SemEngine
dogfood trial found doc lookup the most reliable use of SemSource and named doc-to-code links as untested because
there is nothing to test. It is the relationship question #610's inventory question asks.

## What Changes

- A passage records the code it names in inline code spans and links (`Foo`, `pkg.Foo`, `(*T).M`,
  `processor/supersession`), as plain strings it owns.
- The staleness pass, which already lists every entity on each run, links each recorded mention to exactly one live
  code entity, preferring the passage's own repository, and writes the passage's link edges as a group only it
  rewrites. Order of ingestion does not matter, and a link goes when its passage or symbol goes stale.
- `doc_context` shows a passage's linked code and the mentions that did not link; `code_context` shows the passages
  that mention a symbol, package or file.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Links are worked out after ingest, by the pass that already marks stale entities.** Docs and code can be
  indexed in any order, and a code change relinks every doc on the next pass, usually seconds later. A document
  never resolves names itself.
- **Only text written as code counts as a mention.** Backticked names and paths, and links to source files, are
  read; ordinary prose and code blocks are not, so a word like "start" in a sentence never links.
- **A name links only when exactly one live symbol fits.** The doc's own repository wins if it has exactly one;
  otherwise exactly one across every indexed repository. Two fits give no link, never a guess.
- **A mention that did not link is shown as unlinked, without a reason.** The reply lists it so the reader knows it
  was read; it does not say whether nothing or too much matched.
- **A link disappears when its passage or its symbol does.** Removed, deleted and replaced passages and symbols stop
  showing links at once, and the next pass removes the edge. Nothing new is stored to decide it.
- **Doc answers show the code a passage names, and code answers show the passages naming it.** The impact answer is
  unchanged: docs are not counted as dependents.

## Non-goals

- LLM-inferred or similarity-based links; links from prose words or code blocks.
- Rolling a package's member mentions up to the package; docs in `code_impact`; a reason per unlinked mention.
- Any entity-ID change, reseed or new entity type. URL pages, config and media as link sources.

## Consumers

SemTeams and SemDragon agents through `doc_context` and `code_context`; the scorecard relationship band (#610).
