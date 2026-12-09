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
- **Doc links.** The linker runs inside every successful lifecycle attempt over every passage the authority-wide
  listing holds (`processor/supersession/lifecycle.go:177-250`, `doclinks.go:343`), whatever the request's scope.
  A request with neither `root_path` nor `absent` marks everything in scope (`graph/lifecycle.go:60-70`), so a frozen
  source cannot send today's shape without breaking D5. A lookup behind the head re-runs an attempt at most three
  times, two seconds apart (`lifecycle.go:136-160`); the request reply means queued, not linked
  (`entity-staleness` "A lifecycle request is accepted and queued").

## Goals / Non-Goals

Goal: on a store whose sources are all frozen, `code_impact` lists cross-repository Go callers whatever order the
seeds ran in, and passages link to the code they mention, without any frozen entity being marked. Non-goals: see the
proposal.

## Decisions

### D1 Frozen Go paths re-link once a peer's first view installs after their walk began (recommended)

The registry keeps, per authority, a generation counter raised by an install that adds a registration (a path's
first view; a replacement component's paths count as new). `passPeers` records the generation it read on the
`pathWatcher`. On such an install the registry notifies every open owner in the authority outside its lock. A
frozen component (`!WatchEnabled && IndexInterval == ""`) that has finished its seed starts one coalesced relink
worker (the `triggerLifecycleAfterSettle` dirty-flag pattern, on `c.workers` so Stop waits); `runSeed` runs the same
check once after its last path. The worker re-links each Go path whose recorded generation is below the current one,
and loops while a newer install arrived meanwhile. Generations only grow with new registrations, so it terminates.

A relink is `reindexPath` behind a snapshot guard (D2), so it shares the seed's fold, hierarchy and reconcile code.
A watched or swept source ignores the notification: its next sweep re-walks. Rejected: re-linking on every install
(watched peers reinstall each sweep, so every frozen path would re-parse every minute); waiting at seed start for
all configured Go paths (a source added at runtime, or one that never seeds, would hold the others).

### D2 A relink refuses a checkout that differs from the snapshot (recommended)

Before publishing anything, the relink compares the walk with what the seed recorded: the same file set and, per
file, the same content hash (the fingerprint's part before `:`). Any difference, or a walk error, abandons the
relink for that path with one WARN naming it; nothing is published and the view is not replaced. So a frozen source
never publishes, reconciles or removes anything a different checkout implies (D5, the ADR-0007 ephemeral worktree).
Rejected: re-linking whatever is on disk.

### D3 The Go function note admits the refused case (recommended)

`goCrossRepoNote` (`processor/code-context/dependents.go:207`) gains a last sentence: "A source indexed once can also
miss callers in another repository that finished indexing after it, if its checkout changed before then." It stays
static, as the other notes are. Rejected: no sentence (the sidecar case stays confidently empty).

### D4 Frozen AST and document sources ask for one links-only pass after their seed settles (recommended)

`graph.LifecycleRunRequest` gains `LinksOnly bool` (`links_only`, omitempty). The staleness service accepts it only
with `org` and `reason` and no `systems`, `root_path`, `absent`, `owner` or `deleted`; it normalizes nothing else, so
identical waiting links-only requests merge under the existing rule. A links-only attempt judges no entity (no
mark, no clear, no omitted-stale reads) and runs the linker over the listing. Each frozen ast-source and doc-source
sends one, from a worker, after `publisher.WaitSettled` following its seed. Every source asks because the last seed
to settle is the one whose pass sees every passage and every code entity. Rejected: today's stat-oracle request (it
marks a kept store's vanished files, against D5); the staleness service linking on the aggregate `ready` phase (it
would need a new readiness subscription in supersession, and `ready` excludes in-flight entities).

### D5 A links-only pass waiting on the index is queued again (recommended)

When a links-only request's pass ends with only index-behind failures (`isIndexBehind`) after its attempts, the
service pushes it again after 30 seconds, releasing the run gate meanwhile, until a pass succeeds or 30 minutes
have passed since it was first queued; then it logs a WARN. Other requests keep today's three attempts. Stop discards
a scheduled re-push (the queue is sealed). Rejected: holding the gate while waiting (blocks watched sources' passes).

## Risks / Trade-offs

- A peer added at runtime makes every frozen Go path in the authority re-parse once (725 files took seconds in the
  regrade). A no-op relink publishes nothing.
- A frozen caller links to the first view it sees; a watched peer's later renames leave it as a frozen snapshot
  would be (non-goal; the existing reconcile scenarios still hold for swept callers).
- A pass serving several sources' links-only requests reads the whole authority each time; identical waiting
  requests merge, so a burst of seeds settling together costs one pass.
- The index stall seen in the #657 diagnostic would exhaust D5's 30 minutes; it is logged, not fixed here.

## Migration Plan

Additive: a new optional request field, a note sentence, and new triggers on frozen sources. No identity change, no
reseed. A kept frozen store gets its links on the first boot of the release. Rollback is a revert.

## Open Questions

- Fix or disclose (proposal, first decision): recommended fix both; alternative disclose both.
- D2 snapshot guard: recommended refuse a changed checkout; alternative re-link whatever is on disk.
- D5 bound: recommended 30 seconds between tries, 30 minutes in all; alternative today's three attempts.

## Verification

Component path (ast-source and doc-source with a static config) and the spawned `add_source` path
(`watch: false`), both exercised. Live: an isolated compose project on the mini with the #657 `rel.json` one-shot
config, never touching the `dogfood-*` stack; R01 lists `buildBodyResolver` with `linked_by`, R07 shows
`mentioned_in`.
