# Design: the doc source sweeps for stale documents

## Context

Read at `5f26bc6`.

- Triggers today: a watch delete (`processor/doc-source/component.go:425-434`) and a passage-count drop (`:576-587`).
  A create only republishes. The settled-seed hook only reports status (`:736-742`).
- An accepted request clears the failure flag (`:656-663`); nothing re-sends a refused one, or one whose pass failed.
  Stop discards what is queued (`processor/supersession/lifecycle_queue.go:119-134`), and the pass's failure is
  reported only by supersession (`processor/supersession/links_deadlines.go:269-274`).
- cfgfile sweeps each root after the settled seed when watching (`processor/cfgfile-source/component.go:490-509`).
  AST sweeps on change, retries a refusal, and runs a pass every 30 minutes (`processor/ast-source/component.go:317`,
  `:1097`, `:1140`).
- The pass stats every path of the root it is sent for and decides marks and clears from that, not from the event
  (`processor/supersession/lifecycle.go:468-489`, `:704-753`). So one later pass repairs any number of missed events.
- It judges only entities whose system and owner match the request (`lifecycle.go:453-458`).
- `rootsForPath` makes roots absolute but not the event path (`component.go:618-632`); the watcher reports paths
  under the root as configured (`handler/doc/watcher.go:47`, `internal/inroot/inroot.go:79`). Probe: root `docs`
  gave event path `docs/a.md`, which no absolute root contains.
- `triggerLifecycleRun` derives the system from the absolute root (`component.go:638`); entities use the configured
  one (`handler/doc/handler.go:100-105`). This is #457.
- `fswatcher.Start` calls `MkdirAll` on the root (`handler/internal/fswatcher/fswatcher.go:178`), which fails for a
  file, and `Watch` then fails for every root. `startWatching` logs it and returns nil (`component.go:383-390`).
- A single file's path fact is `.` (`handler/doc/entities.go:374`); joined to its root it stats the file itself, so a
  sweep does not mark a live single-file root.
- The ingest walk and its exclusions are at `handler/doc/entities.go:311-330`.
- Cost: a pass lists the whole deployment, about 3 minutes on the mini, and 25 ran in the first 100 minutes (#733).
  #438 removed idle AST passes because they cost about 1.7 cores.

## Goals / Non-Goals

Goals: both directions converge after a missed, refused, discarded or failed request, and across a restart; an idle
source sends nothing. Non-goals: in the proposal.

## Decisions

### D1 What decides that a pass is needed

- **A (recommended): compare the root's document paths once a minute.** A handler method walks a root with the
  ingest walk's exclusions and returns the paths, reading no file content. A changed set sends one request. Cost: one
  directory walk per root per minute, which AST already does with parsing. Blast radius: doc source only. It
  forecloses nothing; it also covers a directory recreated before its watch was added, which produces no event.
- **B: a pass per root every 30 minutes**, AST's recovery pattern. Less code, but six more 3-minute passes per half
  hour on the mini, nearly all changing nothing. Reconsider after #733.
- **C: trigger on watch creates only**, as cfgfile does. Misses dropped events and does nothing when the watcher
  failed to start.

The walk is taken before its request is sent, so a change after the walk differs at the next look. The first walk,
before the seed sweep, is the baseline. The watch delete trigger stays, for promptness.

### D2 Repairing a request that was refused, or accepted and then failed

- **A (recommended): one due time per root.** A refusal makes the root due at the next minute. An accepted request
  makes it due in 30 minutes. The accepted follow-up itself sets no due time, so an idle root goes quiet.
- **B: supersession retries failed passes.** Covers every source, but changes the shared queue's ordering rules
  (`lifecycle_queue.go:55-95`), which Absent and Deleted requests depend on. Larger than #456 needs.

Sent with reason `path_missing`; a watch delete keeps `file_deleted`.

### D3 A root that cannot be walked

- **A (recommended): send nothing, keep the last list and due time, and warn on the transition.** A missing directory
  may be an unmounted disk, and a pass would mark every document under it. A root last seen as a regular file whose
  parent directory exists lists as empty instead, so its deletion is marked.
- **B: treat a missing root as deleted.** Marks a whole corpus on a mount failure.

A watch delete inside a root that has since vanished can still trigger a pass, as today.

### D4 Request scope (#457)

- **A (recommended): build the request from the root as configured**, through one helper like cfgfile's
  `lifecycleRequest` (`processor/cfgfile-source/component.go:558-570`): system from the configured root, `RootPath`
  and owner from its absolute form. `rootsForPath` returns configured roots and makes the event path absolute.
- **B: leave #457 to its own PR.** The sweep would then judge nothing for `docs/guides` and report success.

**Adopter seam.** Nothing to configure and no new surface. Someone who does nothing gets correct markers on the first
boot of the release: documents deleted long ago become marked, so they drop in rankings. A `watch: false` source is
unchanged.

## Risks / Trade-offs

- A new document also changes the list and costs one pass; a burst within a minute costs one, not one per file.
- A watch delete costs up to three passes: at once, at the next look, and the follow-up.
- Settled means published, not yet applied to the graph, so a seed sweep can read an old passage count. The follow-up
  repairs that.
- Documents published before owner facts existed (#286) carry none and are never judged, until reseeded.

## Migration Plan

No storage change or reseed. Rolling back leaves markers that the next sweep or reseed would judge again.

## Open Questions

None beyond the recommended options above.
