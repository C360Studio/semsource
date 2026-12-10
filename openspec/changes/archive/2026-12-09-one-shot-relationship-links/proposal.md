# One-shot sources get K's relationship links

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:44a56f63c81d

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
  installs during its seed; they coalesce into one walk, and a lone path completes in one walk. The re-link
  republishes only files whose resolved calls changed, and only when its file set and contents, and every module,
  workspace and package input it consumed, match the seed's; otherwise it publishes nothing, and the Go function
  note admits that case.
- A frozen AST or document source, once its seed has settled, lists its own system until the graph shows every
  link-relevant statement it offered, then sends one links-only request carrying only the org. Its pass bypasses
  every marker decision (a frozen source still never goes stale) and runs the authority-wide doc linker.
- Visibility is retried every 30 seconds for up to 30 minutes; running out is a WARN and degraded health, and no
  request is sent.
- Accepted links-only requests share one retry in the staleness service; a success covers every request accepted
  before its pass left the queue. Failure signals, alarm and stop are under the decisions below.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Fix both links (ruled; judge on PR #661).** Snapshots answer K's two questions like watched sources.
- **A re-link compares the inputs it used with the seed's (ruled).** An unread key or a different value refuses it
  before any publication or view replacement; an unrelated excluded checkout has no effect.
- **The Go function note gains the judge's sentence (ruled).** "A caller indexed once may be missing if its walk
  began before the target repository’s declarations were available and its original checkout could not be verified
  for re-linking."
- **Links wait for evidence, not time (ruled).** A frozen source sends its links-only request only once its own
  offered facts are listed in the graph; a pass that runs early is never counted as covering them.
- **A failed links-only pass leaves the work owed (ruled, 1(a)).** A lookup error or other failure besides index lag
  warns and degrades health immediately; index lag alone gets the grace period. Either way it is retried 30 seconds
  later: about 60 listings per 30 minutes on a permanent failure, so a transient one cannot lose a link.
- **Alarm 30 minutes after the oldest uncovered request; retries stop 30 minutes after the newest (ruled, 2(a)).**
  A later request cannot postpone the alarm, and one accepted just before it keeps its full 30 minutes.
- **One shared retry in the staleness service (ruled, option B).** One record of what is owed, one clock, no
  retry owned by a request. Sources, request and queue unchanged; ordinary requests keep their three attempts.
- **30 seconds between tries, 30 minutes for each bound (recommended),** for the visibility wait and the service's
  alarm and stop. Alternative: today's three attempts two seconds apart, which the #657 run's index lag outlasted.

## Non-goals

- Watched or periodically swept sources' triggers; their sweeps already re-pass.
- Re-linking frozen callers when a peer's *later* view changes (a frozen caller links to the first view it sees).
- Release notes; non-Go callers; a graph-ingest "applied through" signal (SemEngine's).

## Consumers

SemTeams and SemDragon agents through `code_impact`, `code_context` and `doc_context` (MCP); the scorecard.
