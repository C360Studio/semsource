## ADDED Requirements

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
A video entity SHALL record whether its latest keyframe extraction succeeded and, only then, reference each current keyframe; a bad frame fails it. The staleness pass MUST mark a keyframe a successful extraction does not reference, and MUST NOT mark or clear keyframes after a failed or skipped one. A video source SHALL trigger the pass when a successful extraction's listing differs from the graph's, once the graph shows that publish's stamp and listing and has applied every earlier write.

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
- **WHEN**, while graph application is held, it is edited to yield keyframes A and B and then back to its original bytes yielding only A, the original stored parent is read and its revision advanced by an unrelated update, and application then resumes
- **THEN** the parent carries the final publish's stamp and lists only A, A stays live, and B carries `keyframe_removed` with no further edit, seed or pass

#### Scenario: A first publish still queued is no clean baseline
- **GIVEN** a watched root with no stored parent for a new video
- **WHEN** its first publish, yielding keyframes A and B, is held, the video is edited to yield only A while its parent still reads as missing, and application then resumes
- **THEN** the parent carries the second publish's stamp and lists only A, A stays live, and B carries `keyframe_removed` with no further edit, seed or pass

#### Scenario: A dropped keyframe whose first write applies after the final parent is still judged
- **GIVEN** a watched video ingested with one keyframe at 0s
- **WHEN**, while graph application is held, it is extended to keyframes at 0s, 1s and 2s and then restored to its original bytes, and application resumes with the 2s keyframe's write applied only after the final parent
- **THEN** the 1s and 2s keyframes both carry `keyframe_removed` and the 0s keyframe stays live, with no further edit, seed or pass

#### Scenario: Writes a stopped source left queued are judged after its restart
- **GIVEN** a watched video seeded with keyframes at 0s and 1s while graph application is held, and the source stopped
- **WHEN** the video is shortened to its 0s keyframe, the source restarts while application is still held, and application then resumes
- **THEN** the 0s keyframe stays live and the 1s keyframe carries `keyframe_removed`; with watching disabled, the restart triggers no pass

#### Scenario: A cancelled publish triggers nothing
- **GIVEN** a watched video ingested with keyframes at 0s and 1s
- **WHEN** an edit to yield only the 0s keyframe is cancelled before it publishes, and the same edit is then published
- **THEN** the cancelled edit triggers no pass and the published one triggers one

#### Scenario: A restart after an extraction that yields no keyframe retires the old ones
- **GIVEN** a watched video ingested in scene mode with a keyframe at 6s, and the source stopped
- **WHEN** the video is replaced by a constant scene and the source restarts
- **THEN** the 6s keyframe carries the stale marker and the video references no keyframe
