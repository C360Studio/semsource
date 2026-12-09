# Design

## Context

- **Frozen sources.** `sourcespawn` leaves `index_interval` empty when `watch` is false
  (`internal/sourcespawn/components.go:104-117`, staleness-and-retraction D5). ast-source then starts no watcher, no
  sweep and no 30-minute recovery (`processor/ast-source/component.go:530-549`); doc-source asks for a pass only on a
  watched delete or a dropped passage count (`processor/doc-source/component.go:408`, `:523`).
- **Peer views.** A walk reads the registry once, at its start (`walkPass` → `passPeers`, `component.go:1055`;
  `peerRegistry.lookup`, `peers.go:106`), and installs its own view only after publishing (`installView`,
  `peers.go:162`). With parallel seeds every walk starts before any view exists, so no seed links across
  repositories. A sweep re-walks; a frozen source never does.
- **Re-publishing on new targets.** A file's fingerprint is its content hash plus a hash of its resolved targets
  (`parseFingerprint`, `resolution.go:58`); `reindexPath` republishes, reconciled, each file whose fingerprint differs
  from the one this process recorded (`component.go:823-890`), so an `external:` target gives way to the linked one.
- **Resolution inputs beyond `.go` bytes.** Peer resolution also reads `go.mod`, `go.work` and package directories
  (`source/ast/golang/peers.go:401-423`, `:482-528`; `imports.go:97`), so a `go.mod`-only edit can change an edge.
- **Graph application.** Settlement means the stream accepted every write (`internal/entitypub/publisher.go:431`);
  graph-ingest applies them later, in 8 lanes keyed by entity. A pass fences at the head it reads
  (`lifecycle.go:177-184`), so a pass before a passage is applied succeeds without it.
- **Doc links.** Every successful lifecycle attempt links every passage in the authority-wide listing, whatever
  the request's scope (`lifecycle.go:177-250`, `doclinks.go:343`). An index behind the head re-runs an attempt at
  most three times, two seconds apart (`lifecycle.go:136-160`); the reply means queued, not linked.

## Goals / Non-Goals

Goal: on an all-frozen store, cross-repository Go callers link whatever order the seeds ran in, and passages link
to the code they mention, with no frozen entity marked. Non-goals: see the proposal.

## Decisions

### D1 Coalesce first installs by other paths that this caller's last peer read missed (ruled)

Coalesce first installs by other paths that this caller's last peer read missed, including installs during seed. A
lone path completes in one walk. `passPeers` records on the `pathWatcher` the set of registrations its lookup saw
(self excluded). An install that adds a registration (a path's first view, or a replacement component's path)
notifies every open owner in the authority outside the registry lock. A frozen component (`!WatchEnabled &&
IndexInterval == ""`) marks each of its other Go paths whose last read lacks that registration as owing a re-link;
its own install never marks itself. During the seed only the mark is kept; `runSeed` checks once after its last
path. After the seed, one coalesced worker (the `triggerLifecycleAfterSettle` dirty-flag pattern on `c.workers`, so
Stop waits) re-links each marked path and loops while new marks arrive. Each re-link reads the registry again, and
registrations only grow by first installs, so it terminates. Existing reconciliation is reused: a re-link is
`reindexPath` behind D2's guard. Watched and swept sources ignore the notification; their next sweep re-walks.
Rejected: a generation counter (counts the caller's own first install, so a lone path walks twice); re-linking on
every install (watched peers reinstall each sweep).

### D2 Verify the inputs actually used for re-linking against the seed (ruled)

Keep the seed file-set and content guard. Resolve against the seed's caller-side module, workspace and package
inputs, or verify the inputs actually used for re-linking against the seed before publishing or replacing its view.
Refuse when equivalence is unknown. The Go parser already caches, per parse, every such input it consumes
(`parseMemo`, `source/ast/golang/methods.go:213`): module directory and module path by directory, replace set by
module, `go.work` presence by directory, package and test scans, module origins and file admission. A walk collects
each parse's tables into a record keyed by table and key, with a digest of each value. The frozen seed keeps its
record. Before a re-link publishes or replaces its view, every key its own record holds must be in the seed's record
with an equal digest, and no key may carry two values within either walk; otherwise it refuses with one WARN. The
compared values are the ones the resolver used, so a `replace` removed during the walk and restored after refuses,
and an unrelated excluded checkout the parser never read has no effect. A key the seed never read is unknown
equivalence and refuses. Rejected: hashing every Go and manifest file under the root (reads inputs the resolver
does not use, and samples them apart from the reads it verifies).

### D3 The Go function note admits the refused case (ruled)

`goCrossRepoNote` (`processor/code-context/dependents.go:207`) ends with one space and: "A caller indexed once may
be missing if its walk began before the target repository’s declarations were available and its original checkout
could not be verified for re-linking." The design, the `fusion-gateway` delta and the exact-JSON oracle in
code-context and the MCP projection carry that sentence verbatim. It stays static, as the other notes are.

### D4 Frozen sources establish graph visibility, then send a links-only request (ruled)

`graph.LifecycleRunRequest` gains `LinksOnly bool` (`links_only`, omitempty). The staleness service accepts a
links-only request carrying only `org`; a `reason`, `systems`, `root_path`, `absent`, `owner` or `deleted` refuses
it. Identical waiting links-only requests merge (`lifecycle_queue.go:67`). A links-only attempt bypasses every
marker decision and runs the authority-wide linker over the listing (`reconcileDocLinks`).

Establish graph visibility of the settled seeds' link-relevant facts before treating a links-only pass as final.
If visibility cannot be established within the bound, report terminal failure. Once visibility is established,
reuse the linker and retry index lag under D5. A successful covering pass ends the work.

Evidence, tied to the writes as `entitypub`'s applied check is (`internal/entitypub/reconcile.go:246-284`): while
seeding, a frozen ast-source records, per entity its seed offered, a digest of its link-relevant statements (name
`dc.title`, `code.path`, `code.type`); a frozen doc-source records each offered passage's `source.doc.mention` set
(a write lost in delivery is never listed, so that seed, already degraded, ends at the bound). After
`publisher.WaitSettled`, a worker lists the source's own system prefix (`graph.query.prefix`, paged as
`processor/supersession/prefixquery.go:50` does) and checks that every recorded entity is listed with those
statements. A listing can omit a key overwritten while it runs, so a miss is retried, never read as absence. It
retries every 30 seconds; on success it sends one links-only request, whose pass then lists every recorded fact. If
30 minutes pass first, it logs a WARN naming the count still unseen, enters the source's `lifecycleFailing`
condition and sends nothing. The last frozen source to establish visibility sends the request whose pass sees both
sides of every link among frozen sources. No exact read per entity, no new SemEngine API. Rejected: today's
no-oracle request (`graph/lifecycle.go:60-70` marks everything in scope); repeating passes on graph-head advance
(unrelated writes buy scans without evidence, and a held write can still expire healthy).

### D5 A links-only pass retries index lag for 30 minutes (recommended)

A links-only pass that fails only because the index is behind (`isIndexBehind`, after its three attempts) is queued
again 30 seconds later, releasing the run gate meanwhile, until a pass succeeds or 30 minutes have passed since the
request arrived. A success ends it. At the bound the service logs a WARN and enters its `lifecycleFailing`
condition (`processor/supersession/component.go:80`), cleared by a later successful pass. Stop cancels the timer and
discards the request (the queue is sealed). Other requests keep today's three attempts.

## Risks / Trade-offs

- A peer added at runtime re-parses each frozen Go path that missed it once; seed records stay in memory.
- Visibility costs one listing of the source's own system per 30-second try, usually one; a write held past 30
  minutes leaves its links unwritten, reported as degraded.

## Migration Plan

Additive: an optional request field, a note sentence, new frozen-source triggers. No reseed; rollback is a revert.

## Open Questions

- D5 bounds: recommended 30 seconds between tries, 30 minutes in all, for visibility and index lag.

## Verification

Component and spawned `add_source` (`watch: false`) paths both exercised. A write held past settlement links when
released before the bound and reports degraded when held across it. Live: an isolated compose project on the mini
with the #657 one-shot `rel.json` (never `dogfood-*`); R01 lists `buildBodyResolver`, R07 shows `mentioned_in`.
