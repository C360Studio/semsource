# One-shot sources get K's relationship links

Approved-by:

Track: design (adds Requirements to `code-call-graph`, `doc-code-links`, `entity-staleness` and `fusion-gateway`,
modifies two `fusion-gateway` note Requirements, and touches the seed path and the lifecycle request contract).

## Why

#660, found in the #657 regrade of the released beta.16 image (PR #659). A source indexed once (`watch: false`, no
`index_interval`; `internal/sourcespawn/components.go:104-117`) never gets either link milestone K shipped:

- **Cross-repository Go callers.** A walk reads the other repositories' views once, when it starts
  (`processor/ast-source/component.go:1055`, `peers.go:106`). In the regrade's one-shot run all three walks began
  before any finished, so no caller linked across repositories, and none ever will: a frozen source has no second
  pass. `code_impact` on `NewBodyResolver` then lists 34 SemEngine callers with `complete: true` and no SemSource
  caller, and nothing in the note covers it. Which callers appear depends on start order.
- **Doc-to-code links.** Only the lifecycle pass writes them (`processor/supersession/doclinks.go`), and a frozen
  source asks for none. Passages keep their mentions as `unlinked_mentions`; code nodes never get `mentioned_in`.

Who hits it: anyone indexing pinned repositories as snapshots, `add_source` with `watch: false`, and the
scorecard's relationship and Tier 0 configs. Watched sources are unaffected: their sweeps re-pass.

## What Changes

- A frozen Go path re-links once another path's first view installs after its walk began: it re-parses its unchanged
  checkout and republishes only files whose resolved calls changed. A checkout that changed or vanished since the
  snapshot is not re-linked, and the Go function note admits that case.
- A frozen AST or document source, once its seed has settled, asks for one links-only lifecycle pass: it marks and
  clears nothing (a frozen source still never goes stale) and only runs the doc linker over the authority.
- A links-only pass that fails because the graph index is behind is queued again later, for up to 30 minutes.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Fix both links rather than disclose them (recommended).** Snapshots answer K's two questions like watched
  sources. Alternative: replies admit the gap (a note sentence on Go functions; a doc-link note on code answers),
  which documents a supported use as not getting K's links and needs a milestone issue for the fix.
- **A frozen re-link never publishes a different checkout (recommended).** If any file is missing, added or changed
  since the seed, the path is not re-linked and logs a WARN. Alternative: re-link whatever is on disk, which breaks
  D5's "a snapshot is a point-in-time truth" for the ephemeral-worktree sidecar.
- **The Go function note gains one sentence for that refused case (recommended).** "A source indexed once can also
  miss callers in another repository that finished indexing after it, if its checkout changed before then."
- **Links-only requests retry while the index is behind, up to 30 minutes (recommended),** without holding the
  queue between tries. Alternative: today's three attempts two seconds apart, which a seed's index lag outlasts.

## Non-goals

- Watched or periodically swept sources' triggers; their sweeps already re-pass.
- Re-linking frozen callers when a peer's *later* view changes (a frozen caller links to the first view it sees).
- The index stall the #657 diagnostic saw (`indexed_revision` 8445 for 5+ minutes); release notes; non-Go callers.

## Consumers

SemTeams and SemDragon agents through `code_impact`, `code_context` and `doc_context` (MCP); the scorecard.
