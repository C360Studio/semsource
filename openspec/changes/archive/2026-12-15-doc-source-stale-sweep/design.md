# Design: the doc source sweeps for stale documents

## Context

Read at `5f26bc6`. `component.go` is `processor/doc-source/component.go` unless a path is given.

- Triggers today: a watch delete (`component.go:425-434`) and a passage-count drop (`:576-587`). A create only
  republishes. A refused request is not sent again (`:653-665`), and a pass that fails after acceptance is reported
  only by supersession (`processor/supersession/links_deadlines.go:269-274`).
- `runSeed` retries until every path is ready, about 4 minutes (`retry.Persistent`: 30 attempts, 10 s cap), then fails
  the whole source (`component.go:297-312`). The handler's walk also fails on a missing root
  (`handler/doc/entities.go:304-354`). A failed seed never reaches the settled hook or the watcher (`:319-323`); the
  phase stays `ingesting` with `last_error` set.
- cfgfile sweeps after the settled seed (`processor/cfgfile-source/component.go:490-509`) and triggers on create
  (`:383-385`). AST runs a pass on a 30-minute ticker (`processor/ast-source/component.go:1097-1123`) and retries a
  refusal on the next sweep (`:1140-1144`).
- A pass stats every path of its root and decides marks and clears from that
  (`processor/supersession/lifecycle.go:468-489`, `:704-753`), so one later pass repairs any number of missed events.
  It stats paths under a missing directory as absent, so it would mark them all.
- It judges only entities whose system and owner match (`lifecycle.go:453-458`). Entities take the system from the
  configured root (`handler/doc/handler.go:100-105`), requests from the absolute one (`component.go:638`): #457.
  `rootsForPath` compares an event path as reported with absolute roots (`:618-632`); a probe showed root `docs`
  reports `docs/a.md`, which matches none.
- A single-file root's document has the path fact `.` (`handler/doc/entities.go:374`), which no document under a
  directory root can have. `DocumentEntityID` (`:81-88`) gives its ID, and `ReadAuthoritative` reads one entity by ID;
  video-source already uses it (`processor/video-source/keyframes.go:24-26`).
- `FSWatcher.Start` first runs `MkdirAll` on its root (`handler/internal/fswatcher/fswatcher.go:178`): it recreates a
  root that vanished, empty, and fails on a file. One failure fails `Watch` for all its roots (#739). The recursive
  setup after it already returns a missing root's error (`:218-223`), but only logs a directory it could not add
  (`:235-238`). The config, image, video and audio handlers start the same watcher.
- Pass cost on the mini: about 3 minutes; 25 ran in the first 100 minutes after boot (#733).

## Goals / Non-Goals

Goals: markers converge both ways after any missed, refused, discarded or failed request, across a restart, and with a
sibling root unavailable. Non-goals: in the proposal.

## Decisions

### D1 A recurring sweep per available root

- **A (recommended): sweep after publication settles, then every 2 hours per root.** Check root availability once a
  minute. Each root's sender checks every 30 seconds for refused requests or a due two-hour sweep, allowing 20 seconds
  for the graph probe within the one-minute retry bound. Sweeps do not depend on the watcher, on a visible change or on
  an earlier pass's outcome. Only an accepted sweep restarts the 2 hours; an accepted trigger does not.
- **B: compare document paths and send on change.** Rejected by the ruling: a file removed and restored between two
  looks can be marked by a pass in between, with nothing left to clear it.

Budget, at 3 minutes a pass and 6 docs roots (18 minutes a cycle). "Now" is 60% from six code passes per 30 minutes,
and 75% from the measured 25 passes in 100 minutes:

| Interval | Added | Queue busy |
| --- | --- | --- |
| 30 min | 60% | 120 to 135% |
| 1 h | 30% | 90 to 105% |
| **2 h** | **15%** | **75 to 90%** |
| 4 h | 7.5% | 68 to 83% |

Two hours is the shortest of these that stays under 100% on the measured load. The constant carries a `shortcut:`
naming #733 as the point to shorten it. The estimate is arithmetic on #733's figures, not a measurement.

### D2 Prompt triggers

- **A (recommended): keep delete and shrink, add create**, sent after the document is handed to the publisher, as
  cfgfile does. Reason `path_missing`, so it merges with a waiting sweep. A refused trigger marks its root for the
  next tick.
- **B: no create trigger.** A live document restored by a branch switch stays demoted until the next sweep.

### D3 Unavailable roots

- **A (recommended): each root seeds on its own.** Within today's readiness wait, each root is indexed, watched and
  swept as soon as it is ready. After the wait:
  - a missing root whose parent is a directory, and whose `.` document the graph holds with this root's owner, is a
    deleted file: it is swept, counts as settled, and is indexed again if it returns;
  - any other unavailable root is not swept. The source keeps `ingesting` and `last_error`, as today, and each tick
    tries the root again; once indexed it is watched and swept, and the error clears.

  A failed graph read leaves the root unavailable until a later tick. Nothing infers a file from its name.

  For documents and their passages, a directory at the file path counts as missing. This applies to both single-file
  roots (`.`) and child paths. The pass reuses its stat result (`processor/supersession/lifecycle.go:476-489`). Code
  folders, other sources and absent-set requests keep today's rule.

  Document directory watches start on existing roots only: the existing recursive setup without the `MkdirAll` step
  for docs, through an internal watcher option that leaves other callers as they are. There a root found gone
  when its own watch is added is an error, not a log line. Regular files skip watcher setup (#739). Checking first that
  the root exists would not do: it can vanish before the call. Each root has its own `Watch` call; any failure other
  than a vanished root is logged, as today, and its sweeps go on.

  A root is indexed, then watched, then swept after settling. If the directory disappears before watch setup, it is
  left absent, its sweep is deferred, and readiness is retried on the tick like any unavailable root. The same holds
  for a directory a tick finds missing later: its watcher is stopped, and it is indexed and watched again on return.
- **B: a missing root blocks the source**, as today. Rejected by the ruling.

A `watch: false` source keeps today's all-roots seed, since its links-only wait covers the whole seed.

### D4 Request scope (#457, ruled in)

One builder takes the root as configured, like cfgfile's `lifecycleRequest`
(`processor/cfgfile-source/component.go:558-570`): the system by the handler's rule (project, else configured root),
`RootPath` absolute, owner from `ownerFor`. `rootsForPath` makes the event path absolute before comparing.

**Adopter seam.** Nothing to configure. Someone who does nothing sees documents deleted long ago become marked on the
first boot of the release, so they drop in rankings, and sees available roots indexed when one is missing.

## Risks / Trade-offs

- Docs roots seeded together sweep together: about 18 minutes of passes on the mini after a boot and every 2 hours, in
  which other passes wait their turn.
- Settled means published, not applied, so a sweep can read an old passage count; the next sweep repairs it.
- A pass stats files when it runs, so a directory that vanishes after its sweep was accepted is still marked, as for
  every source today; the sweep on its return clears it.
- The first edit of each document after a start is reported as a create, since the watcher has no stored hash yet, so
  it costs a pass. The budget above excludes passes that creates request.
- Deleting a whole watched directory still marks its documents through the watch deletes, as today; sweeps then skip
  it. Documents with no owner fact (published before #286) are never judged until reseeded.

## Migration Plan

No storage change or reseed. Rolling back leaves the markers as they are.

## Open Questions

None.
