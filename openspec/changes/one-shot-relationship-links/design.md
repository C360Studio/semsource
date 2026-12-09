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
- **Resolution inputs beyond `.go` bytes.** The walk routes files by extension (`component.go:1126`), but peer
  resolution also reads module and workspace state: `go.mod` presence and `replace` lines per module directory, a
  `go.work` in or above any directory, the root's resolved location, and whole package directories through package
  scans (`source/ast/golang/peers.go:401-423`, `:482-528`, `:585`; `imports.go:97`). A `go.mod`-only edit can change
  an edge while every `.go` file is byte-identical.
- **Graph application.** Publisher settlement means the stream accepted every write
  (`internal/entitypub/publisher.go:431`, `:576`); graph-ingest applies them later, in 8 lanes keyed by entity, so no
  one write's application implies the others'. A lifecycle attempt fences at the `ENTITY_STATES` head it reads
  (`processor/supersession/lifecycle.go:177-184`), so a pass that runs before a passage is applied succeeds without it.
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
Covered: a lone path (one walk), sibling paths of one component whose walks overlap or run in sequence, and
separate components, in either completion order. Rejected: a generation counter (it counts the caller's own first
install, so a lone path walks twice); re-linking on every install (watched peers reinstall each sweep).

### D2 Re-link using the seed's resolution inputs, or refuse before publication (recommended)

Re-link using the seed's resolution inputs, or refuse before publication or view replacement if their equivalence
cannot be established. A frozen path's seed records a resolution-input digest: the path and content hash of every
`*.go`, `go.mod` and `go.work` file under the root (the walk's excludes not applied, since package scans read whole
directories), whether a `go.work` lies above the root (as configured and as resolved), and the root's resolved path.
The re-link recomputes it before its walk and again after it; any difference, or any read error, abandons the
re-link with one WARN naming the path, before anything is published and before the view is replaced. The existing
file-set and content-hash comparison stays as well. A `go.mod`-only change, such as removing a covering `replace`,
refuses. No copy of the checkout is kept. Rejected: comparing only parse results (misses manifests).

### D3 The Go function note admits the refused case (ruled)

`goCrossRepoNote` (`processor/code-context/dependents.go:207`) ends with one space and: "A caller indexed once may be missing if its walk began before the target repository’s declarations were available and its original checkout could not be verified for re-linking." The design,
the `fusion-gateway` delta and the exact-JSON oracle in code-context and the MCP projection carry that sentence
verbatim. It stays static, as the other notes are.

### D4 Frozen AST and document sources send a links-only request after their seed settles (ruled)

`graph.LifecycleRunRequest` gains `LinksOnly bool` (`links_only`, omitempty). The staleness service accepts a
links-only request carrying only `org`; a `reason`, `systems`, `root_path`, `absent`, `owner` or `deleted` refuses
it. Identical waiting links-only requests merge under the existing rule (`lifecycle_queue.go:67`). A links-only
attempt bypasses every marker decision (no scope, no oracle, no omitted-stale reads, no mark, no clear) and runs the
authority-wide linker over the listing (`reconcileDocLinks`). Each frozen ast-source and doc-source sends one from a
worker after `publisher.WaitSettled` following its seed. A successful final pass covers the settled seeds'
graph-applied facts; D5 supplies the pass that follows facts graph-ingest applies after the request was sent.
Rejected: today's no-oracle request (`graph/lifecycle.go:60-70` marks everything in scope); a stat-oracle request
(marks a kept store's vanished files, against D5 of staleness-and-retraction); an `ENTITY_STATES` fence per entity
(thousands of reads per seed); a graph-ingest consumer read (SemEngine's internals).

### D5 A links-only request stays armed for 30 minutes (recommended)

After each links-only pass the service keeps the request armed until 30 minutes after the latest one arrived.
Every 30 seconds while armed, it queues the request again, releasing the run gate meanwhile, when the last pass
failed only because the index was behind (`isIndexBehind`, after its three attempts), or when the `ENTITY_STATES`
head now exceeds the head the last successful pass fenced at. So a pass held back past settlement, or one that ran
before graph-ingest applied a seed's facts, is followed by one that sees them once they apply. A pass's own link
writes move the head, which costs one more pass that writes nothing. Stop cancels the timer and discards the
request (the queue is sealed). If the last pass at expiry failed, the service logs a WARN and enters its
`lifecycleFailing` condition (`processor/supersession/component.go:80`), cleared by the next successful pass.
Other requests keep today's three attempts. Rejected: holding the gate while waiting (blocks watched sources'
passes); no re-run after a success (misses facts applied late).

## Risks / Trade-offs

- A peer added at runtime makes every frozen Go path that missed it re-parse once; a re-link with nothing new
  publishes nothing. The resolution-input digest hashes the frozen path's Go files and manifests once per seed and
  twice per re-link.
- A frozen caller links to the first view it sees; a watched peer's later renames leave it as a snapshot would be.
- While armed, a links-only request re-runs every 30 seconds on an instance whose watched sources keep writing (at
  most 60 authority-wide passes per burst; shortcut, upgrade to an applied-through signal if SemEngine offers one),
  and links depend on graph application finishing within the 30 minutes.

## Migration Plan

Additive: a new optional request field, a note sentence, and new triggers on frozen sources. No identity change, no
reseed. A kept frozen store gets its links on the first boot of the release. Rollback is a revert.

## Open Questions

- D2 guard: recommended refuse when the resolution inputs differ; alternative re-link whatever is on disk.
- D5 bounds: recommended 30 seconds between runs, armed 30 minutes; alternative today's three attempts.

## Verification

Component path (ast-source and doc-source with a static config) and the spawned `add_source` path
(`watch: false`), both exercised. Convergence: graph application held past settlement, then released, links.
Live: an isolated compose project on the mini with the #657 `rel.json` one-shot config, never touching the
`dogfood-*` stack; R01 lists `buildBodyResolver` with `linked_by`, R07 shows `mentioned_in`.
