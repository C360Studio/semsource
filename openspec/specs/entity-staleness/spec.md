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
The config-file source SHALL give every entity it publishes a lifecycle owner fact and its declaring manifest's file path, and SHALL trigger the staleness pass for its root after the initial seed when watching, and on a watch delete or create. When a manifest is deleted, every entity it declared SHALL carry `entity.lifecycle.stale` once the pass completes, and re-creating the manifest SHALL clear the marker. A dependency removed from a manifest that still exists is retained live, without the marker.

#### Scenario: A deleted manifest's entities are marked stale
- **GIVEN** a watched config source has ingested `svc/go.mod` with one dependency
- **WHEN** `svc/go.mod` is deleted and the staleness pass completes
- **THEN** the module entity and the dependency entity both carry `entity.lifecycle.stale`

#### Scenario: Re-creating the manifest clears the marker
- **GIVEN** the entities of a deleted `svc/go.mod` carry `entity.lifecycle.stale`
- **WHEN** `svc/go.mod` is re-created and the staleness pass completes
- **THEN** none of them carries `entity.lifecycle.stale`

#### Scenario: A dependency removed from a live manifest is retained
- **GIVEN** `svc/go.mod` requires `github.com/a/b`
- **WHEN** that requirement is removed and the manifest re-ingested
- **THEN** the dependency entity remains without `entity.lifecycle.stale`, and the manifest no longer has a `requires` edge to it

### Requirement: A lifecycle request is accepted and queued, not run inside the request

The staleness service SHALL validate a lifecycle request synchronously and SHALL reply with an error to a request it refuses. It SHALL queue a valid request, reply that it was accepted without waiting for the pass, run queued passes on its own run context with no limit other than that context, and merge a new request identical to one still waiting when the request carries no absent set. A request with an absent set SHALL NOT merge, because its absent set is the source's state when it was sent.

#### Scenario: A long pass does not hold the request

- **WHEN** a source sends a valid lifecycle request and the pass takes longer than the request timeout
- **THEN** the source receives an accepted reply before the pass finishes
- **AND** the pass runs to completion and converges the markers

#### Scenario: An invalid request is still refused

- **WHEN** a lifecycle request has no reason, names another org, or carries reason `source_removed`
- **THEN** the reply is an error and no pass is queued

#### Scenario: Identical waiting requests merge

- **WHEN** a request without an absent set arrives that is identical to one still waiting in the queue
- **THEN** it is answered as accepted and no second pass runs for it

#### Scenario: Requests with an absent set keep their order

- **WHEN** a request with an absent set arrives that is identical to one still waiting, and a different request was queued between them
- **THEN** both are queued and every request runs in the order it arrived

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

