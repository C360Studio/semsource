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

- A frozen Go path re-links when another path's first view installs that its last peer read missed, including
  installs during its seed; such installs coalesce into one walk, and a lone path completes in one walk. The re-link
  re-parses the checkout and republishes only files whose resolved calls changed, and only when the seed's
  resolution inputs (file set, file contents, `go.mod`/`go.work` state) are unchanged; otherwise it publishes
  nothing, and the Go function note admits that case.
- A frozen AST or document source, once its seed has settled, sends one links-only lifecycle request carrying only
  the org and that intent. Its pass bypasses every marker decision (a frozen source still never goes stale) and runs
  the authority-wide doc linker.
- A links-only request stays armed for 30 minutes: every 30 seconds it runs again if its last pass failed because
  the index was behind, or the graph head has moved past the one its last successful pass read, so a pass also
  follows facts graph-ingest applied after the seeds settled. A pass still failing at the end is a visible failure.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Fix both links (ruled; judge on PR #661).** Snapshots answer K's two questions like watched sources.
- **A re-link uses the seed's resolution inputs or publishes nothing (recommended).** A changed, added or removed
  file, or a changed `go.mod`, `go.work` or root location, refuses the re-link before any publication or view
  replacement and logs a WARN. Alternative: re-link whatever is on disk, which can publish an edge the frozen
  checkout withheld and breaks D5's point-in-time snapshot for the ephemeral-worktree sidecar.
- **The Go function note gains the judge's sentence (ruled).** "A caller indexed once may be missing if its walk began before the target repository’s declarations were available and its original checkout could not be verified for re-linking."
- **A links-only request re-runs while the index is behind or the graph head moves, every 30 seconds for up to 30
  minutes (recommended),** releasing the queue between runs. Alternative: today's three attempts two seconds apart,
  which a seed's index lag outlasted in the #657 run, and no re-run after a success, which misses facts applied late.

## Non-goals

- Watched or periodically swept sources' triggers; their sweeps already re-pass.
- Re-linking frozen callers when a peer's *later* view changes (a frozen caller links to the first view it sees).
- Release notes; non-Go callers; a graph-ingest "applied through" signal (SemEngine's).

## Consumers

SemTeams and SemDragon agents through `code_impact`, `code_context` and `doc_context` (MCP); the scorecard.
