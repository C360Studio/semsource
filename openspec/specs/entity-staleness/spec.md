# entity-staleness Specification

## Purpose
Keep the retention-first graph honest about time: entities whose source
artifact no longer exists stay retained and queryable but carry a governed,
negatively-weighted staleness marker — a hit is never silently a phantom, and
deletion remains the rare graph-aware exception gated upstream.
## Requirements
### Requirement: Stale facts are distinguishable from live facts

SemSource SHALL retain ordinary file-deletion, path-missing and passage-shrink staleness behavior using
its governed graph projection. Retained stale entities SHALL remain distinguishable from live entities.
Automatic whole-source removal marking and positive source reactivation SHALL be unavailable at the
frozen pin after retirement of private recovery authority. A desired removal receipt SHALL NOT imply
new `source_removed` markers or grant freshness to previously marked retained facts.

#### Scenario: Deleted file's entities are marked

- **WHEN** a watched/reindexed source file is deleted and the next index pass completes
- **THEN** its entities remain queryable with the existing staleness marker and ordinary query demotion

#### Scenario: Removed source projection is deferred

- **WHEN** a source is disabled through source management
- **THEN** desired configuration persists and graph history is retained
- **AND** the reply explicitly reports projection unavailable rather than claiming removal provenance was written

#### Scenario: Existing source-removal markers remain sticky

- **GIVEN** retained entities already have `source_removed` markers
- **WHEN** a path reappears, an empty absent-set sweep runs, or the source is re-added
- **THEN** those observations do not clear the markers or claim positive source reactivation
- **AND** ordinary file/passage staleness outside that deferred case remains supported

### Requirement: Document edits supersede instead of orphaning

Editing a document SHALL NOT mint an unrelated new entity while silently retaining the old one;
the document's identity SHALL be stable across edits (path-anchored), with content changes
expressed as supersession/staleness — the collision-prone content-hash-prefix instance is retired.

#### Scenario: Doc edit produces one live entity

- **WHEN** an indexed markdown file is edited and re-ingested
- **THEN** queries surface exactly one live entity for that document, with prior content
  demoted/superseded, not a second co-equal entity

### Requirement: The staleness pass accepts liveness evidence from sources whose artifacts are not files

The staleness lifecycle pass SHALL accept an explicit set of absent artifact paths from the source
that enumerated them, as an alternative to checking a filesystem root. A source whose artifacts are
not files has no path to stat, and its completed enumeration is authoritative evidence for ordinary
file/path and passage staleness only. It SHALL NOT authorize clearing or replacing `source_removed`.

A request carrying an absent set MUST NOT also carry a filesystem root: two liveness oracles that
disagree SHALL be rejected rather than resolved by precedence.

Every path the request does NOT name MUST be treated as present for ordinary file/path and passage
staleness. Those markers clear on that pass when the existing artifact/passage liveness rules establish
the entity is current, rather than waiting for a re-seed. Existing `source_removed` markers MUST remain
unchanged, including when the absent set is empty.

An empty absent set is a valid assertion that enumeration completed and nothing is gone. It MUST be
distinguishable, over the wire and in memory, from a request making no liveness claim. The former marks
no path absent and preserves passage-liveness checks; a supported scope-wide pass remains subject to
its declared reason and authority. A legacy
request for `source_removed` SHALL be refused rather than treated as ordinary liveness evidence.

#### Scenario: A source states which artifacts are gone

- **WHEN** a source supplies the paths its completed enumeration found absent
- **THEN** in-scope entities carrying those paths receive the ordinary staleness reason
- **AND** entities carrying other paths follow the ordinary artifact/passage liveness rules
- **AND** existing `source_removed` markers remain unchanged

#### Scenario: A document's passages are marked with it

- **WHEN** the absent set names the path of a document that has passage entities
- **THEN** ordinary staleness applies to the document and its passages together
- **AND** existing `source_removed` markers are not replaced

#### Scenario: An artifact reappears

- **WHEN** an entity's path is absent from the set a later completed pass supplies
- **THEN** its ordinary staleness marker clears if artifact/passage liveness rules establish it is current
- **AND** a `source_removed` marker is retained without claiming positive source reactivation

#### Scenario: An empty absent set is not a source removal

- **WHEN** a source supplies an absent set containing no paths
- **THEN** no path is treated as absent, and ordinary artifact/passage liveness checks still apply
- **AND** the pass does not remove the source or clear existing `source_removed` markers

#### Scenario: Two liveness oracles in one request

- **WHEN** a request carries both a filesystem root and an absent set
- **THEN** the request is rejected rather than resolved by precedence

### Requirement: A staleness sweep judges only the entities its own root produced

Every source that sweeps for staleness SHALL write an owner fact on each entity it publishes, naming the root or bucket that produced it, and a sweep carrying a liveness oracle SHALL judge only entities whose owner fact names that same root or bucket. A shared system slug SHALL NOT grant one root's sweep authority over another root's entities. A sweep request carrying a filesystem root or an absent set without an owner SHALL be refused. An entity with no owner fact SHALL NOT be marked or cleared by an oracle sweep.

#### Scenario: An AST sweep leaves a docs root's live document alone

- **GIVEN** an AST source at a root and a docs source at that root's `docs` directory, both configured with one project
- **WHEN** the AST source's periodic sweep runs while `docs/a.md` exists
- **THEN** the document and its passages carry no staleness marker

#### Scenario: A sweep still marks its own missing artifact

- **GIVEN** an entity whose owner fact names a root
- **WHEN** that root's sweep runs after the entity's file was deleted
- **THEN** the entity is marked stale with the request's reason

#### Scenario: An oracle sweep without an owner is refused

- **WHEN** a lifecycle request carries a root path or an absent set and no owner
- **THEN** the pass refuses it and marks nothing

### Requirement: Config-file entities go stale with their manifest
The config-file source SHALL give every entity it publishes a lifecycle owner fact and its manifest's file path, and SHALL trigger the staleness pass for its root after the initial seed when watching, on a watch delete, and after a watch create or modify once that event's publishes and reconciles have settled. When a manifest is deleted, every entity it declared SHALL carry `entity.lifecycle.stale` once the pass completes; re-creating it SHALL clear the marker of each entity it declares again.

#### Scenario: A deleted manifest's entities are marked stale
- **GIVEN** a watched config source has ingested `svc/go.mod` with one dependency
- **WHEN** `svc/go.mod` is deleted and the staleness pass completes
- **THEN** the module entity and the dependency entity both carry `entity.lifecycle.stale`

#### Scenario: Re-creating the manifest clears the marker
- **GIVEN** the entities of a deleted `svc/go.mod` carry `entity.lifecycle.stale`
- **WHEN** `svc/go.mod` is re-created declaring the same module and dependency, and the staleness pass completes
- **THEN** none of the entities it declares carries `entity.lifecycle.stale`

#### Scenario: A dependency removed from a live manifest is retained
- **GIVEN** a watched `svc/go.mod` requires `github.com/a/b` and `github.com/c/d`
- **WHEN** the `github.com/a/b` requirement is removed and the file saved
- **THEN** with no other pass requested, the `github.com/a/b` dependency entity remains in the graph carrying `entity.lifecycle.stale` with reason `declaration_removed`, the module no longer has a `requires` edge to it, and `github.com/c/d` carries no marker

### Requirement: A lifecycle request is accepted and queued, not run inside the request

The staleness service SHALL validate a lifecycle request synchronously, reply with an error to one it refuses, and queue a valid one, replying accepted without waiting for its pass, which runs on its own run context. A request with neither an absent set nor deleted paths SHALL merge into an identical waiting one. A request naming deleted paths SHALL merge only into the newest waiting request, if it also names deleted paths and differs only in them. Every other request runs in arrival order.

#### Scenario: A long pass does not hold the request

- **WHEN** a source sends a valid lifecycle request and the pass takes longer than the request timeout
- **THEN** the source receives an accepted reply before the pass finishes
- **AND** the pass runs to completion and converges the markers

#### Scenario: An invalid request is still refused

- **WHEN** a lifecycle request has no reason, names another org, or carries reason `source_removed`
- **THEN** the reply is an error and no pass is queued

#### Scenario: Identical waiting requests merge

- **WHEN** a request with neither an absent set nor deleted paths arrives that is identical to one still waiting in
  the queue
- **THEN** it is answered as accepted and no second pass runs for it

#### Scenario: Requests with an absent set keep their order

- **WHEN** a request with an absent set arrives that is identical to one still waiting, and a different request was
  queued between them
- **THEN** both are queued and every request runs in the order it arrived

#### Scenario: Adjacent deletes coalesce

- **WHEN** watch deletes naming `a.go` and then `b.go` arrive for one root with no other request between them
- **THEN** one pass runs, naming both

#### Scenario: A repeated delete stays behind a snapshot

- **WHEN** a delete naming `q.go`, then an absent-set request of the same scope taken while `q.go` existed, then
  the same delete naming `q.go` arrive
- **THEN** three passes run in that order, and `q.go`'s entities end with `file_deleted`

#### Scenario: Waiting requests share a listing

- **WHEN** requests for several repositories are waiting when a pass starts its listing, and the passes succeed
- **THEN** that one listing serves them all, in arrival order
- **AND** each repository gets the marks, clears and document links its own listing would have given

#### Scenario: A request accepted after the listing began

- **WHEN** a request is accepted, or merges into a waiting one, after a pass started its listing
- **THEN** that listing does not serve it
- **AND** it is served by a listing begun later, which other requests waiting by then may share

#### Scenario: A later pass sees an earlier pass's writes

- **WHEN** two waiting requests share a listing, the first pass links a passage to a function, and the second marks that
  function stale
- **THEN** the link is removed
- **AND** a marker the first pass wrote or cleared, with its reason, is what the second pass judges

#### Scenario: A failure is never shared

- **WHEN** a listing fails, or a pass fails after using one
- **THEN** the pass's re-run, and the next request's pass, make a new listing

#### Scenario: A links-only pass keeps its own listing

- **WHEN** a links-only request runs between requests that share a listing
- **THEN** it makes its own listing, and the requests after it are not served by one begun before it

### Requirement: Stop ends a running staleness pass

Stopping the staleness service SHALL cancel the pass that is running and discard the queued requests, and SHALL return within its stop context.

#### Scenario: Stop during a long pass

- **WHEN** the service is stopped while a pass is running
- **THEN** the pass ends on cancellation and Stop returns before its context ends

### Requirement: Media entities go stale with their file
Image, video and audio sources SHALL attach a lifecycle owner fact to every entity they publish, and keyframe entities SHALL carry their video's file path. When watching, a media source MUST trigger the staleness pass for a root after its seed settles and on a watch delete or create under that root. The pass SHALL judge media entities by their media file path, present only while the media walk would still ingest it. An entity whose path is missing MUST carry a filesystem reason, whatever reason the pass was triggered with.

#### Scenario: Deleting a watched media file marks it stale
- **GIVEN** a watched image root with an ingested `img/a.png`
- **WHEN** `img/a.png` is deleted
- **THEN** its image entity carries the stale marker

#### Scenario: A deleted video takes its keyframes with it
- **GIVEN** a watched video with ingested keyframes
- **WHEN** the video file is deleted
- **THEN** the video and every keyframe entity carry the stale marker

#### Scenario: Re-creating the file clears the mark
- **GIVEN** a media entity marked stale because its file was deleted
- **WHEN** the file is re-created at the same path
- **THEN** the stale marker is cleared

#### Scenario: A file the media walk no longer ingests goes stale
- **GIVEN** an ingested `img/a.png` and `img/b.png`, and image-source stopped
- **WHEN** `img/a.png` is replaced by a directory and `img/b.png` by a link out of the root, and image-source restarts
- **THEN** both image entities carry the stale marker

#### Scenario: A deleted video keeps the filesystem reason under another video's keyframe pass
- **GIVEN** `A.mp4` edited to drop a keyframe while `B.mp4` is deleted
- **WHEN** A's keyframe pass runs before B's delete pass
- **THEN** A's dropped keyframe carries `keyframe_removed`, and B and its keyframes carry `path_missing`

### Requirement: Keyframes an edit drops go stale; a failed extraction is no evidence
A video entity SHALL record whether its latest keyframe extraction succeeded and only then reference each current keyframe; a bad frame fails it. The staleness pass MUST mark a keyframe it sees that a successful extraction does not reference, and MUST NOT mark or clear keyframes after a failed or skipped one. A video source SHALL trigger the pass when a successful extraction's listing differs from the graph's, once a read shows that publish's stamp and listing (however late) while it runs.

#### Scenario: A shorter video drops its trailing keyframes
- **GIVEN** a watched video ingested with keyframes at 0s, 10s and 20s
- **WHEN** it is edited to yield keyframes at 0s and 10s
- **THEN** the 20s keyframe carries the stale marker and the others do not

#### Scenario: An equal-count timestamp shift is caught
- **GIVEN** a watched video ingested in scene mode through ffmpeg with selected frames at 0s and 10s
- **WHEN** it is replaced by a clip whose selected frames are at 0s and 12s
- **THEN** the 10s keyframe carries the stale marker, and the 12s keyframe has its own entity and blob key

#### Scenario: A failed extraction marks nothing
- **GIVEN** a watched video ingested with keyframes at 0s and 10s
- **WHEN** it is edited and keyframe extraction fails
- **THEN** neither keyframe carries the stale marker

#### Scenario: A keyframe that returns is cleared
- **GIVEN** a keyframe marked stale because an edit dropped it
- **WHEN** a later successful extraction of the same video yields that keyframe again
- **THEN** its stale marker is cleared

#### Scenario: An unreadable frame leaves earlier keyframes as they were
- **GIVEN** a watched video with a live keyframe at 10s and another keyframe already marked stale
- **WHEN** it is edited and one extracted frame cannot be read
- **THEN** the 10s keyframe stays live, the marked keyframe stays marked, and the video records a failed extraction

#### Scenario: The pass judges the applied edit, however late
- **GIVEN** a watched video ingested with keyframes at 0s and 1s
- **WHEN** it is edited to yield only the 0s keyframe while graph application is held past the source's first wait budget, and application then resumes with no further publish, seed or other pass
- **THEN** the 1s keyframe carries `keyframe_removed` and the 0s keyframe stays live

#### Scenario: Overlapping edits are judged against the publish the graph applied last
- **GIVEN** a watched video ingested with one keyframe A
- **WHEN**, while graph application is held, it is edited to yield keyframes A and B and then back to its original bytes yielding only A, the original stored parent is read and its revision advanced by an unrelated update, and application then resumes with B visible when the pass enumerates keyframes (a B that lands later is #522)
- **THEN** the parent carries the final publish's stamp and lists only A, A stays live, and B carries `keyframe_removed` with no further edit, seed or pass

#### Scenario: A first publish still queued is no clean baseline
- **GIVEN** a watched root with no stored parent for a new video, and one source process throughout (a restart with the first publish still queued is a known limitation, #522)
- **WHEN** its first publish, yielding keyframes A and B, is held, the video is edited to yield only A while its parent still reads as missing, and application then resumes with B visible when the pass enumerates keyframes (a B that lands later is #522)
- **THEN** the parent carries the second publish's stamp and lists only A, A stays live, and B carries `keyframe_removed` with no further edit, seed or pass

#### Scenario: A cancelled publish triggers nothing
- **GIVEN** a watched video ingested with keyframes at 0s and 1s
- **WHEN** an edit to yield only the 0s keyframe is cancelled before it publishes, and the same edit is then published
- **THEN** the cancelled edit triggers no pass and the published one triggers one

#### Scenario: A restart after an extraction that yields no keyframe retires the old ones
- **GIVEN** a watched video ingested in scene mode with a keyframe at 6s, and the source stopped
- **WHEN** the video is replaced by a constant scene and the source restarts
- **THEN** the 6s keyframe carries the stale marker and the video references no keyframe

### Requirement: A symbol removed from a file that still exists goes stale

For a symbol (a code entity, not a file, folder or repo, with `code.structure.belongs`) in a present file, the
staleness pass SHALL follow its declared parents in the pass to the file. A parent omitting its declared child
SHALL set the child's and its descendants' reason to `symbol_removed`, replacing a filesystem reason. A complete
reciprocal `code.structure.contains` chain clears any marker but `source_removed`. A missing parent or a cycle
alone SHALL change nothing.

#### Scenario: A method deleted from a file that still exists is marked

- **GIVEN** a watched Go file `q.go` with functions `A` and `B`, both indexed
- **WHEN** `B` is deleted from `q.go`, the file is reindexed and the staleness pass completes
- **THEN** `B` carries `entity.lifecycle.stale` with reason `symbol_removed` and `A` carries no marker

#### Scenario: The members of a removed class go with it

- **GIVEN** an indexed Java file whose class `A` has a method `m`
- **WHEN** class `A` is deleted from the file, the file is reindexed and the pass completes
- **THEN** `A` and `m` both carry `symbol_removed`

#### Scenario: A symbol that comes back is cleared

- **GIVEN** a function marked `symbol_removed`
- **WHEN** it is restored to its file, the file is reindexed and the pass completes
- **THEN** it carries no marker

#### Scenario: A removed class's method is marked after the class's own marker write

- **GIVEN** class `A` with method `m` deleted from a Java file that still exists, the file reindexed, and a first
  pass that saw the file and `A` but not `m` and marked `A`
- **WHEN** a later pass sees the file, `A` and `m`
- **THEN** `m` carries `symbol_removed` and `A` keeps it, on that pass and every later one

#### Scenario: A partly applied edit converges on the next pass

- **GIVEN** a new function whose entity was applied before its file's new `contains` set, and a pass between the
  two writes that marked it `symbol_removed`
- **WHEN** the next pass runs after both writes
- **THEN** the function carries no marker

#### Scenario: A file keeps the path rule

- **GIVEN** an indexed file entity whose `belongs` names a folder that does not list it
- **WHEN** the pass completes and the file exists
- **THEN** the file carries no marker

#### Scenario: A symbol whose file is not in the pass is left as it is

- **GIVEN** a marked and an unmarked symbol whose file entity the pass's listing left out
- **WHEN** the pass completes
- **THEN** neither symbol's marker changes

#### Scenario: The reason follows the file through delete, recreate and delete

- **GIVEN** a watched `q.go` with `Run` and `Other`
- **WHEN** `q.go` is deleted and the pass completes, then recreated with only `Other` and reindexed and the pass
  completes, then deleted again and the pass completes
- **THEN** `Run` carries `file_deleted` (the watch-delete trigger), then `symbol_removed`, then `file_deleted`,
  and an exact lookup of `Run` hits, misses, then hits

#### Scenario: A deletion the sweep finds gives the sweep's reason

- **GIVEN** `q.go` with `Run` and `Other`, deleted while no watch event is seen
- **WHEN** the sweep's pass finds it missing, `q.go` is recreated with only `Other`, and the sweep later finds it
  missing again
- **THEN** `Run` carries `path_missing`, then `symbol_removed`, then `path_missing`

#### Scenario: A watched edit converges without periodic indexing

- **GIVEN** a watched root with `index_interval` empty and `q.go` holding `A` and `B`
- **WHEN** `B` is deleted from `q.go` through the watcher, and later restored
- **THEN** `B` carries `symbol_removed` and then no marker, with no other pass requested

#### Scenario: A symbol in a deleted file keeps the path reason

- **WHEN** a file whose symbols are indexed is deleted and the pass completes
- **THEN** its symbols carry the path rule's reason, not `symbol_removed`

### Requirement: A links-only lifecycle request links without judging

A `links_only` request SHALL carry only an org; a reason or any scope refuses it. Its pass SHALL make no marker
decision and SHALL run the doc linker. Accepted links-only requests SHALL share one retry: a failed pass SHALL run
again 30 seconds later without holding the run gate, a success SHALL cover every request accepted before its
dequeue, and retrying SHALL stop 30 minutes after the newest uncovered request.

#### Scenario: A links-only pass leaves markers alone

- **GIVEN** an owner whose file is missing on disk, an entity marked `path_missing`, and a passage mentioning a live
  function
- **WHEN** a links-only request runs
- **THEN** no marker is added or cleared, and the passage links to that function

#### Scenario: A links-only request with scope or a reason is refused

- **WHEN** a links-only request carries a reason, systems, a root path, an absent set, an owner or deleted paths
- **THEN** the reply is an error and no pass is queued

#### Scenario: A links-only pass waits for the index

- **GIVEN** the graph index is behind the revision the linker asks for, and catches up before 30 minutes have passed
  since the oldest request no success has covered was accepted
- **WHEN** a links-only pass fails for that reason alone, within that index-lag grace period
- **THEN** no WARN is logged, it runs again 30 seconds later without holding the run gate, and the passage links once
  the index has caught up

#### Scenario: A transient failure warns at once and still links

- **GIVEN** a links-only request is accepted
- **WHEN** its pass fails once on a lookup error, and the lookup works again within 30 minutes of the request
- **THEN** the service logs a WARN and its health is degraded at that failure, the pass runs again 30 seconds later,
  the passage links to its target, and health is running again

#### Scenario: A success covers requests accepted before its dequeue

- **GIVEN** request A is accepted and its pass has been taken from the queue
- **WHEN** request B is accepted while that pass runs, and the pass succeeds
- **THEN** A runs no further pass, also when unrelated entities are written afterwards, and B stays owed from its own
  arrival: a further pass runs for it and links its passage

#### Scenario: Index lag at the oldest request's 30 minutes is visible

- **WHEN** links-only passes still fail on an index behind 30 minutes after the oldest request no success has
  covered was accepted, while its work is queued, waits for the run gate or runs
- **THEN** At the oldest deadline the service enters the shared failing condition, logging a WARN on transition. A
  later successful lifecycle pass, ordinary or links-only, clears that condition. Only a successful links-only pass
  applies the dequeue cutoff to outstanding requests.

#### Scenario: A younger request keeps its own 30 minutes

- **GIVEN** request A fails on index lag and request B is accepted one second before A's 30 minutes pass
- **WHEN** A's 30 minutes pass and the index catches up 20 minutes later
- **THEN** the WARN and degraded health come at A's 30 minutes, a later request does not postpone them, and the next
  pass links B's passage and health is running again

#### Scenario: Retrying stops 30 minutes after the newest request

- **WHEN** links-only passes still fail 30 minutes after the newest uncovered request was accepted
- **THEN** no further links-only pass runs until another request is accepted, health stays degraded, and no further
  WARN is logged while it does

#### Scenario: A retry meeting a full queue tries again

- **WHEN** a links-only retry finds the lifecycle queue full
- **THEN** it is tried again 30 seconds later, nothing is reported for that alone, and the time retrying stops is
  unchanged

#### Scenario: Stop joins a waiting retry

- **WHEN** the service is stopped while a links-only request waits to run again
- **THEN** Stop returns only after the retry clock and the worker have ended, and no further pass runs and nothing
  is reported afterwards

#### Scenario: Ordinary lifecycle requests are unchanged

- **WHEN** a lifecycle request without `links_only` fails
- **THEN** it keeps its three attempts, then logs a WARN and degrades health until a pass succeeds, and the links-only
  retry never runs it again

### Requirement: Documents go stale with their file even when the change was not observed

A watching doc source SHALL request a staleness pass for each available root once that root's seed is published and at least every 2 hours after, whether or not its watcher runs or anything changed, and SHALL request one when it observes a document deleted, created or shrunk. It SHALL send a refused request again within a minute. Each request SHALL name the system and owner the root's documents carry. A source that is not watching SHALL request no marking pass.

#### Scenario: A document deleted while the service was down

- **GIVEN** a watched docs root whose `a.md` was ingested
- **WHEN** the service stops, `a.md` is deleted, and the service starts and its staleness pass completes
- **THEN** the document and its passages carry `entity.lifecycle.stale`

#### Scenario: A recreated document loses its marker

- **GIVEN** the entities of a deleted `a.md` carry `entity.lifecycle.stale`
- **WHEN** `a.md` is recreated with the same content and the pass its creation requests completes
- **THEN** none of them carries the marker

#### Scenario: A file absent only while a pass ran

- **GIVEN** the root's watcher is not running
- **WHEN** a pass marks `x.md` while it is briefly absent, and `x.md` is restored with nothing else changing
- **THEN** the root's next recurring pass clears the marker

#### Scenario: Two passes fail

- **GIVEN** a document was deleted and the two passes requested since then both failed
- **WHEN** the root's next recurring pass succeeds
- **THEN** the document carries `entity.lifecycle.stale`

#### Scenario: A refused request is sent again

- **WHEN** the staleness service refuses a root's request
- **THEN** the source requests a pass for that root again within a minute

#### Scenario: A multi-segment relative root

- **GIVEN** a watched docs root configured as `docs/guides` with no project
- **WHEN** `docs/guides/a.md` is deleted
- **THEN** the request names the system `docs-guides`, and the pass marks the document

#### Scenario: A source indexed once

- **GIVEN** a docs source with watching disabled
- **WHEN** one of its files is deleted
- **THEN** no marking pass is requested and the document stays unmarked

### Requirement: An unavailable docs root does not hold back its siblings

A watching doc source SHALL index and sweep each available root, and watch each available directory root, without waiting for an unavailable one, which it SHALL retry until available. It SHALL NOT create a missing root or request a sweep of a missing directory, and SHALL report an incomplete seed. After the startup readiness wait it SHALL sweep a missing root as a deleted file only when the root's parent directory exists and the graph holds that root's own single-file document.

#### Scenario: A single-file root and a sibling's document deleted while down

- **GIVEN** the watched roots `README.md` and `docs` were ingested
- **WHEN** the service stops, `README.md` and `docs/a.md` are deleted, and the service starts and its passes complete
- **THEN** the documents of both carry `entity.lifecycle.stale`

#### Scenario: A missing directory that comes back

- **GIVEN** the watched roots `docs` and `guides` were ingested, and `guides` is missing at startup
- **WHEN** the service starts
- **THEN** `docs` is indexed and swept, no document of `guides` is marked, and `guides` is not created
- **AND** once `guides` is back, it is indexed and swept without a restart

#### Scenario: A directory that disappears before it is watched

- **GIVEN** the watched roots `docs` and `guides`, both indexed at startup
- **WHEN** `guides` is removed after it is indexed and before its watcher starts
- **THEN** `guides` is not recreated and no sweep is requested for it, while `docs` is watched and swept
- **AND** once `guides` is back, it is indexed, watched and swept without a restart

#### Scenario: A missing root of unknown kind

- **WHEN** a root is missing and the graph holds no single-file document for it, or cannot be read
- **THEN** the root is treated as unavailable and no pass is requested for it

### Requirement: A seed sweep is not lost to the boot

After it starts, the staleness service SHALL accept lifecycle requests but SHALL NOT run a pass until the graph has answered a listing, and SHALL report itself degraded when none is answered within a minute. A watching config, image, video or audio source whose seed sweep request is refused SHALL send it again every 30 seconds until it is accepted or the source stops.

#### Scenario: A small source settles before the graph answers

- **GIVEN** a manifest and an image were ingested by watched sources and deleted while semsource was down
- **WHEN** semsource starts and both sweeps are accepted before the graph answers listings
- **THEN** both passes run once the graph answers, and the entities of both files carry `entity.lifecycle.stale`

#### Scenario: A file recreated while semsource was down

- **GIVEN** the entities of a deleted manifest and a deleted image carry `entity.lifecycle.stale`
- **WHEN** both files are recreated while semsource is down and semsource starts
- **THEN** none of them carries the marker once the passes complete

#### Scenario: A refused seed sweep is sent again

- **WHEN** the staleness service refuses a root's seed sweep
- **THEN** the source sends it again within 30 seconds, and sends no more for that seed once one is accepted

#### Scenario: The graph never answers

- **WHEN** the graph has answered no listing a minute after the staleness service started
- **THEN** the service logs one WARN and reports itself degraded until a pass succeeds
- **AND** stopping the service returns within its stop context

### Requirement: A seed sweep survives a transient failure

When the pass of a config, image, video or audio source's seed sweep fails transiently while listing or applying markers, the staleness service SHALL run it again from fresh state, up to three attempts in all, keeping its place in the queue. It SHALL NOT retry a permanent failure, and SHALL stop on success or cancellation.

#### Scenario: A seed sweep fails once after the graph answered

- **GIVEN** a missing file whose entities are unmarked and a restored file whose entities are marked, under one root
- **WHEN** the graph answers the service's first listing, the seed sweep's own listing then fails transiently once, and
  no further source event happens
- **THEN** the sweep runs again, the missing file's entities carry the marker and the restored file's do not

#### Scenario: A seed sweep keeps failing or fails permanently

- **WHEN** a seed sweep fails transiently three times, or once for exceeding `max_entities`
- **THEN** it is not run again, and the service logs a WARN and reports itself degraded until a pass succeeds

### Requirement: An entity a live manifest stops declaring goes stale
Each successful parse of a manifest SHALL publish one `config.manifest` entity, its ID derived only from the source and the manifest's relative path, listing with `source.config.declares` every other entity that parse produced, even none. For a present manifest the pass SHALL judge each config entity of that owner and path against that listing: unlisted → `declaration_removed`; listed → a marker other than `source_removed` clears; no manifest entity in the pass → no change.

#### Scenario: A dependency added back is cleared
- **GIVEN** a dependency entity marked `declaration_removed`
- **WHEN** the requirement is restored to its still-existing manifest and the file saved
- **THEN** the entity carries no marker once the triggered pass completes

#### Scenario: The last dependency removed is marked
- **GIVEN** a watched `svc/go.mod` whose only requirement is `github.com/a/b`
- **WHEN** that requirement is removed and the file saved
- **THEN** the manifest entity lists only the module, and `github.com/a/b` carries `declaration_removed`

#### Scenario: A package rename and a dependency removal in one save
- **GIVEN** a watched `web/package.json` named `old-app` depending on `left-pad` and `chalk`
- **WHEN** one save renames it `new-app` and drops `left-pad`
- **THEN** the `old-app` package entity and `left-pad` carry `declaration_removed`, and `new-app` and `chalk` carry no marker

#### Scenario: A manifest the pass does not see changes nothing
- **GIVEN** a marked and an unmarked dependency whose manifest entity the pass's listing left out
- **WHEN** the pass completes with the manifest file present
- **THEN** neither dependency's marker changes

#### Scenario: The reason follows the manifest through delete and recreate
- **GIVEN** a watched `package.json` depending on `left-pad` and `chalk`
- **WHEN** it is deleted, then re-created depending only on `chalk`
- **THEN** `left-pad` carries a filesystem reason after the delete and `declaration_removed` after the re-create, and `chalk` carries no marker after the re-create

#### Scenario: A base image dropped from a Dockerfile is marked
- **GIVEN** a watched `Dockerfile` with `FROM node:20 AS build` and `FROM nginx:1.27`
- **WHEN** the first stage is changed to `FROM golang:1.23 AS build`
- **THEN** the `node` image entity carries `declaration_removed`, and the `golang` and `nginx` image entities carry no marker

#### Scenario: The last dependency removed while the source was down is marked at start
- **GIVEN** a watched `svc/go.mod` whose only requirement `github.com/a/b` was ingested, and the source stopped
- **WHEN** that requirement is removed and the source starts
- **THEN** after the settled seed sweep `github.com/a/b` carries `declaration_removed`

#### Scenario: A manifest that fails to parse is no evidence
- **GIVEN** a watched `svc/go.mod` with a live dependency
- **WHEN** it is saved with a syntax error
- **THEN** the dependency's marker does not change

### Requirement: A change-only staleness request leaves the paths it does not name alone

A change-only request's absent set names paths newly gone, its present set paths that came back. The pass SHALL
judge absent paths gone and present paths present; an unnamed path SHALL follow its document: gone when the document
carries `file_deleted` or `path_missing`, present when it carries neither, untouched without a document. This
overrides the absent-set rule for unnamed paths. A malformed change-only request SHALL be refused; a request without
the declaration keeps its meaning.

#### Scenario: A change-only request keeps the markers it does not name

- **GIVEN** a document and its passages marked `file_deleted` at path `a`, and an unmarked document at path `b`
- **WHEN** a change-only request names `c` absent and nothing present
- **THEN** `c`'s entities are marked `file_deleted`, `a`'s keep their markers, and `b` stays unmarked
- **AND** a passage of `b` beyond `b`'s current passage count is marked `passage_removed`

#### Scenario: A passage follows its document's marker

- **GIVEN** at unnamed path `a` a document marked `file_deleted` beside an unmarked passage, and at unnamed path `b` an
  unmarked document beside a passage marked `file_deleted` within its passage count
- **WHEN** a change-only request runs
- **THEN** `a`'s passage is marked `file_deleted` and `b`'s passage marker clears

#### Scenario: A change-only request clears a returned path

- **WHEN** a change-only request names `a` present, and `a`'s document carries `file_deleted`
- **THEN** that marker clears, and a `source_removed` marker would remain

#### Scenario: A malformed change-only request is refused

- **WHEN** a request carries a present set without the change-only declaration, names one path in both sets, or
  declares change-only without an absent set, an owner and the `file_deleted` reason, or with a filesystem root,
  observed deletes or links-only
- **THEN** the request is refused

