# Doc passages link to the code symbols they mention

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:345d3cef2469

Track: design (adds Requirements in a new `doc-code-links` capability and touches `doc-passage-chunking`,
`entity-staleness` and `fusion-gateway` behaviour). Scope: #608, design only; implementation is filed from it.

## Why

"Which ADRs and specs govern this package or symbol" is answered today only by search: no predicate links a doc
passage to a code entity (`source/ast/predicates.go:39-64`, `handler/doc/entities.go:206-232`). The SemEngine
dogfood trial found doc lookup the most reliable use of SemSource and named doc-to-code links as untested because
there is nothing to test. It is the relationship question #610's inventory question asks.

## What Changes

- A passage records, as plain strings it owns, the first 64 names and paths it writes as code: inline code spans
  (`Foo`, `pkg.Foo`, `(*T).M`, `processor/supersession`) and relative links, resolved within the indexed root.
- The staleness pass, already the writer of stale markers, becomes the only writer of doc-to-code links. It links a
  mention to exactly one live code entity, preferring the passage's own system, confirms uniqueness with a complete
  index lookup, and rewrites a passage's links as a group no source publish touches.
- `doc_context` shows a passage's linked code and the mentions that did not link; `code_context` shows the passages
  that mention a symbol, file or folder. Either direction hides a link as soon as an end is stale.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Links are worked out after ingest, by the pass that already marks stale entities, and by nothing else.** Docs
  and code can be indexed in any order, and a code change that makes a name ambiguous removes its link. A link is
  right after the next successful pass that sees both sides; no faster time is promised.
- **Only text written as code counts as a mention.** Backticked names and paths and relative links to files are
  read, up to 64 per passage; prose, code blocks and plain-text files are not, so "start" in a sentence never links.
- **A name links only when exactly one live symbol fits every qualifier written.** Exactly one live match in the
  passage's entity-ID system wins. Two or more there leave the mention unlinked. With zero there, exactly one live
  match across the authority wins. If the index cannot confirm the count, no new link is written and the pass
  reports a failure.
- **A mention that did not link is shown as unlinked, without a reason.** If the check could not finish, the answer
  says the list is incomplete instead of guessing.
- **Both tools hide the link while either endpoint is stale.** A successful pass reconsiders restored endpoints and
  links them when the match is still unique. Nothing new is stored to decide it.
- **Doc answers show the code a passage names, and code answers show the passages naming it.** The impact answer is
  unchanged: docs are not counted as dependents.

## Non-goals

- LLM-inferred or similarity-based links; links from prose words or code blocks.
- Rolling a package's member mentions up to the package; docs in `code_impact`; a reason per unlinked mention.
- Any entity-ID change, reseed or new entity type. URL pages, config and media as link sources.

## Consumers

SemTeams and SemDragon agents through `doc_context` and `code_context`; the scorecard relationship band (#610).
