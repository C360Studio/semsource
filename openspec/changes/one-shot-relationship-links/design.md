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
reuse the linker; the staleness service retries a failed pass under D5. A successful covering pass ends the work.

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

### D5 Links-only requests share one owed record and one retry clock (ruled: 1(a), 2(a), option B)

Every links-only request asks for the same authority-wide pass, so supersession keeps one record of what is owed
and one clock; no request or pass owns a retry. Under one lock, four values: `owedSince`, the arrival of the oldest
request no successful pass covers (zero when nothing is owed); `sincePass`, the arrival of the first request
accepted since the running pass was dequeued; `lastAdmit`, the newest uncovered arrival; and `retryAt`.

- Accepting a request, under the lock with its queue push, sets `owedSince` and `sincePass` when zero, and
  `lastAdmit`. The queue still merges identical waiting requests.
- Dequeue drops a links-only request unscanned when nothing is owed. Otherwise it zeroes `sincePass`, and the pass
  runs under the time left to `lastAdmit` + 30 minutes.
- A success sets `owedSince = sincePass` (a request accepted during the pass stays owed from its own arrival) and
  clears `lifecycleFailing` under the lock, so a stale alarm cannot follow it.
- Any failure, after the pass's own attempts, sets `retryAt` 30 seconds on, with the run gate free; a queued
  covering pass can run sooner. A failure other than index lag also enters `lifecycleFailing` at once.
- The clock, one goroutine beside the worker on the run context, queues the request at `retryAt` (it merges if one
  waits; a full queue sets `retryAt` again and reports nothing). At `owedSince` + 30 minutes it enters
  `lifecycleFailing` (a WARN, silent while already degraded), whether the work is queued, waiting for the run gate
  or running. At `lastAdmit` + 30 minutes it enters the condition again and zeroes the record: no further pass.
  Only a newly accepted request moves `lastAdmit`.
- Stop seals the queue, cancels the run context and joins the worker and the clock (`workers.Wait`); nothing is
  deferred past the join.
- Ordinary requests keep today's three attempts, WARN and recovery; the clock never retries them.

This replaces the round 3–5 tracker: per-admission numbers, deadline buckets, retry ownership and per-pass retry
goroutines are removed. Rejected: repairing per-request ownership (option A, the mechanism of six review rounds);
moving the retry to the sources (option C, a wire and D4 change).

## Risks / Trade-offs

- A peer added at runtime re-parses each frozen Go path that missed it once; seed records stay in memory.
- Visibility costs one listing of the source's own system per 30-second try, usually one; a write held past 30
  minutes leaves its links unwritten, reported as degraded.
- A links-only failure that never heals costs about 60 authority listings per 30-minute burst (D5, 1(a)).
- An ordinary pass's success still clears the shared failing condition while links are owed, as at base.

## Migration Plan

Additive: an optional request field, a note sentence, new frozen-source triggers. No reseed; rollback is a revert.

## Open Questions

- None open: D5's failure, alarm and ownership rules were ruled 1(a), 2(a) and option B after review round 6. The
  bounds, 30 seconds between tries and 30 minutes for the visibility wait, the alarm and the stop, are recommended
  and accepted by approving.

## Verification

Component and spawned `add_source` (`watch: false`) paths both exercised. A write held past settlement links when
released before the bound and reports degraded when held across it. Live: an isolated compose project on the mini
with the #657 one-shot `rel.json` (never `dogfood-*`); R01 lists `buildBodyResolver`, R07 shows `mentioned_in`.

## Round-limit read

Ordered by the judge on PR #661 (comment of 2026-12-09T23:45:24Z) after six `REQUEST CHANGES` records. Architect:
claude (claude-fable-5-2, high). Implementer: claude (claude-opus-5-5, high). Reviewer: codex (gpt-6.2-astra,
high). Read: the six records, the five developer responses, the seven judge rulings, `proposal.md`, D1–D5 above and
the diff `dbc1123..6f5e2fe`. Line numbers are at `6f5e2fe` unless a commit is named, and a bare file name is in
`processor/supersession`. This read concerns D5 there only; every finding outside it is closed. It rules on
nothing.

### 1. Do the open findings share a mechanism? Yes

Every links-only request is the same value (`graph/lifecycle.go:119-121`); validation refuses any other field
(`lifecycle.go:119-127`); identical waiting requests share one queue slot (`lifecycle_queue.go:67-72`); and every
pass lists the whole authority (`lifecycle.go:302`). The service still keeps a separate account per accepted
request: its own deadline, a number deciding which pass covers it and, since round 5, which sleeping retry holds
it (`links_deadlines.go:19-40`). Nothing in the queue, the worker or the pass can tell two requests apart, so that
account is rebuilt from timing. Five writers update it: the handler (`lifecycle.go:59-63`), the worker
(`links_deadlines.go:191-255`), the deadline watcher (`:267-292`), one goroutine per failed pass (`:303-331`) and
Stop (`component.go:414-415`). Each D5 finding is a hand-over between two of them at which one request's account
was moved, hidden or closed by another request's event.

| Reviewed at | D5 finding | The repair added |
| --- | --- | --- |
| `4eb5c85` | bound crossed after a sleep; a covered retry scans again | admission numbers, a covered counter |
| `1659a62` | expiry unreported while asleep or queued; a retry gets a new number | a watcher goroutine |
| `781fefd` | a merge moves the older deadline; expiry reported after cover (#662) | a list per queue entry, cap 256 |
| `516e16d` | timer disarmed when a covering pass fails; gate wait; request 257 unlinked | a tracker, 1 s buckets |
| `0be1283` | a terminal failure's deadline fires after ordinary recovery | `failed`, a retry-ownership map |
| `6f5e2fe` | a terminal failure retires another request's retry (two timings); Stop panics | (open) |

The records mark five of the six findings in the last three rows as introduced by the repair before them.
`links_deadlines.go` is now 402 lines where base had a 25-line worker loop (`dbc1123`,
`lifecycle_queue.go:188-212`), with 1,111 lines of tests. The round-6 defects, by line:

- **Queued timing.** A's retry releases its hold (`links_deadlines.go:310`) before it queues (`:320`). Until the
  worker takes it, `failed` finds no holder (`:129-133`) and deletes A's entry; the worker then sees nothing owed
  and skips the pass (`:203-205`).
- **Same-second timing.** A and B share one entry, which keeps B's number (`:71-74`). A's retry holds number 1, so
  B's failure, covering up to 2, deletes the shared entry (`:133`).
- **Stop.** `reset` sets the map to nil (`:176-179`) before `cancel()` (`component.go:415-417`); the cancelled
  retry's deferred release then writes to it (`:151`). The committed test cancels the context itself
  (`links_only_test.go:406-409`), and the tracker test spaces requests ten seconds apart and calls the methods
  directly (`links_deadlines_test.go:57-64`), so neither timing nor the public path is exercised.

### 2. Is that mechanism needed? Only part of it

K needs three things, each with evidence: a links pass once the last frozen seed is visible (D4, not in question);
retries beyond a pass's own three attempts two seconds apart (`lifecycle.go:165-198`), since the live run waited
about eleven minutes before `passages_relinked=1674` (PR #661 body, second run); and a visible limit
(`component.go:498-502`). The per-request account serves none of them:

- **Coverage needs one fact:** was a request accepted after the running pass was taken off the queue? That is the
  rule the tracker already states (`links_deadlines.go:21-23`, `:57-59`). One marker answers it.
- **Reporting is edge-triggered.** `Condition.Enter` logs only on the transition
  (`internal/degraded/condition.go:29-36`), so every per-request expiry after the first is silent while health is
  degraded, and the watcher reports with a rebuilt request, not the accepted one (`links_deadlines.go:273`). Of
  all the deadlines an operator can observe two times: when the alarm first fires and when retrying stops.
- **Retry ownership is self-made.** It exists because each failed pass starts its own goroutine
  (`links_deadlines.go:303`) and because a failure other than index lag closes requests (`:234-242`). On the live
  run six sources' requests were served by one stream of passes (PR #661 body, second run).

### 3. The simplest design that is never worse than base

At base a frozen source asks for nothing: no doc links, no retry, one worker (`dbc1123`,
`lifecycle_queue.go:188-212`). "Never worse" here means ordinary requests behave as at base, a links-only request
ends linked or reported, and Stop joins everything it started.

**Option A: keep per-request ownership and repair it** (the round-6 suggestions). Hold a retry's registration
until the worker takes the requeued request, split a bucket at each cutoff, guard the release after reset. Cost: a
seventh repair of the same account. The queue has nothing to attach a registration to (`lifecycle_queue.go:37-42`),
and a requeued retry merges into whatever identical request waits (`:67-72`), so this returns per-entry state to
the queue, which round 4 removed, or adds a second table.

**Option B: one record of owed work and one clock; no request owns a retry (recommended).** Four plain values
under one lock: `owedSince` (arrival of the oldest request no successful pass covers; zero when nothing is owed),
`sincePass` (arrival of the first request accepted since the running pass was dequeued), `lastAdmit` and
`retryAt`. The watcher goroutine that exists today (`links_deadlines.go:267`) becomes the only timer.

- Accepting a request, under the lock with its queue push as today (`links_deadlines.go:60-63`), sets `owedSince`
  and `sincePass` when zero, and `lastAdmit`.
- Dequeue drops the request unscanned when nothing is owed. Otherwise it zeroes `sincePass` and the pass runs
  under the time left to `lastAdmit` + 30 minutes, as today (`links_deadlines.go:207-213`).
- A success sets `owedSince = sincePass` and clears health under the lock. A failure sets `retryAt` 30 seconds on.
- The clock queues the one request at `retryAt` (it merges if one waits; a full queue sets `retryAt` again) and
  enters the failing condition at `owedSince` + 30 minutes. At `lastAdmit` + 30 minutes it enters the condition
  again, which is silent while health is still degraded, and zeroes the record.

Cost and blast radius: the tracker, the per-pass retry goroutines and their tests in `processor/supersession` are
replaced; the queue, the request, the sources and the wire are untouched. It forecloses a WARN per request
(question 2).

**Option C: the requesting source owns the retry.** The service keeps no retry and no deadline. Each frozen
source's existing waiter (`internal/linkvis/linkvis.go:174-229`) asks again every 30 seconds until a reply says a
pass begun after its first ask succeeded. The handler replies before the pass by design (`lifecycle.go:42-46`), so
the request and reply would carry a pass counter. Cost: the lifecycle wire contract, D4's "sends one request",
three components and both deltas that describe the request (`entity-staleness`, `doc-code-links`) return to
review. Viable, with the largest blast radius.

| Question | A | B | C |
| --- | --- | --- | --- |
| Which accepted seeds does a success cover? | those numbered before its dequeue (`links_deadlines.go:113-120`) | those accepted before its dequeue; later ones stay owed from the first's arrival | each source whose first ask preceded the pass |
| Who retries an uncovered seed after another pass fails? | the failed pass's own goroutine, if its hold survives every hand-over | the clock; no pass's failure closes anything | that seed's own source |
| When does an operator see failure and recovery? | each request's own deadline (only the first logs); a terminal failure at once; recovery on a covering success | a failure other than index lag at once, as at base (`dbc1123`, `lifecycle_queue.go:202-207`); index lag 30 minutes after the oldest uncovered request, whatever the queue, gate or pass is doing; recovery on a links-only success | a failing pass as at base; the source's own health at its 30 minutes |
| How does public `Component.Stop` cancel and join a sleeping retry? | one goroutine per failed pass; release guarded, or reset after the join | one goroutine selecting on the run context beside the worker (`component.go:223-224`): seal, cancel, `workers.Wait` (`:414-427`); nothing deferred, nothing to nil | supersession has none; the source's Stop cancels its waiter (`linkvis.go:195-197`, `:218-220`) |

The three histories the judge named:

| History | `6f5e2fe` | A | B | C |
| --- | --- | --- | --- | --- |
| Round 6, queued: A lags; B hits one lookup error while A's retry waits in the queue | A's entry deleted, pass skipped, no link | links if the hold lasts to dequeue | B's failure warns and closes nothing; the queued request runs next, links, clears health | A's source asks again within 30 s; links |
| Round 6, same second: B accepted 400 ms after A; A's timer asleep when B fails | shared bucket deleted, no link | links if buckets split at the cutoff | no buckets or numbers exist; the clock queues at `retryAt`; links | as above |
| Round 5, ordinary recovery: one request, one lookup error, an ordinary pass links and clears health, idle to +30 min | no second WARN (at `0be1283`: WARN, degraded, link present) | holds if the settle rule survives the repair | question 1(a): one more pass at +30 s succeeds, nothing owed at +30 min, no WARN; 1(b): the failure ends the work, no WARN | the source asks at +30 s, is told success, stops |

B's round-6 cells hold under question 1(a) and 1(b); under 1(c) both lose the link. Under B with question 2(a)
the earlier histories also hold by construction. The alarm reads `owedSince`, so a
later request cannot postpone it (round 3), and it fires whatever holds the worker or the gate (round 4, paths 1
and 2). There is no cap (path 3). A request accepted during a pass stays owed after that pass succeeds (round 5,
same-second cutoff).

### Questions that need a ruling

1. **What does a links-only failure other than index lag do?** (a) *Recommended:* it is retried like index lag
   until the stop time. No failure is terminal, which is what removes ownership. Cost: up to 60 authority listings
   per burst on a failure that never heals, such as truncation (`lifecycle.go:306-308`), and the sentence at
   `specs/entity-staleness/spec.md:8` changes. (b) It ends the owed work unless a retry is armed or a request
   waits: keeps the approved sentence, adds one check across two locks, and one error still forfeits the remaining
   budget. (c) It ends all owed work: loses both round-6 links, so not viable without amending D5.
2. **A younger request accepted just before an older one's limit** (the judge's question). (a) *Recommended:*
   alarm 30 minutes after the oldest uncovered request, retry until 30 minutes after the newest. Every accepted
   request keeps its full budget and the alarm cannot be postponed; a request neither oldest nor newest gets no
   WARN of its own, which is already silent today while health is degraded. (b) One limit, at the oldest, for
   both: the younger request gets seconds, the class the judge ruled blocking for request 257 after round 4.
   (c) No stop time: alarm only, retry while owed until Stop; simplest, but drops "bounded" and scans without end
   on a permanent failure.
3. **Which option.** B is recommended. A forecloses nothing and keeps the mechanism of section 1. C forecloses a
   links signal on the service's own health.
4. **Spec text.** Questions 1 and 2 restate the Requirement and its index-lag and end-of-bound scenarios
   (`specs/entity-staleness/spec.md:7-10`, `:24-38`); the developer's edit, at a new digest.
5. **#662.** Under B the alarm and the cover share one lock, and a full queue sets `retryAt` again instead of
   reporting, so neither probe's precondition remains. Whether that closes #662 is for a review to verify and the
   owner to decide.

**Adopter seam.** Under A and B a source changes nothing: it still sends one request and hears "accepted". Under
C both source components and the request shape change.

Skipped: no code was run and no probe re-executed; the histories are traced through the cited lines and the
reviewer's recorded results. Residual risk: in every option an ordinary pass's success still clears the shared
failing condition while links are owed (`links_deadlines.go:252`; base `lifecycle_queue.go:210`), and B's four
transitions are a sketch that a developer run must still prove with the three histories and a public-Stop test.
