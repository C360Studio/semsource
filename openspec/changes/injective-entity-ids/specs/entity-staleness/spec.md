## ADDED Requirements

### Requirement: Media entities go stale with their file
Image, video and audio sources SHALL attach a lifecycle owner fact to every entity they publish, and keyframe entities SHALL carry their video's file path. When watching, a media source MUST trigger the staleness pass for a root after its seed settles and on a watch delete or create under that root. The pass SHALL judge media entities by their media file path.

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

### Requirement: Keyframes an edit drops go stale; a failed extraction is no evidence
After a successful keyframe extraction a video entity SHALL record success and reference each current keyframe; after a failed or skipped one it SHALL record that status and reference none. The staleness pass MUST mark a keyframe stale when its video's latest extraction succeeded without referencing it, and MUST NOT mark or clear keyframes of a video whose latest extraction failed or was skipped. A video source SHALL trigger the pass when a successful extraction's keyframe set changes.

#### Scenario: A shorter video drops its trailing keyframes
- **GIVEN** a watched video ingested with keyframes at 0s, 10s and 20s
- **WHEN** it is edited to yield keyframes at 0s and 10s
- **THEN** the 20s keyframe carries the stale marker and the others do not

#### Scenario: An equal-count timestamp shift is caught
- **GIVEN** a watched video ingested with keyframes at 0s and 10s
- **WHEN** it is edited to yield keyframes at 0s and 12s
- **THEN** the 10s keyframe carries the stale marker, and the 12s keyframe has its own entity and blob key

#### Scenario: A failed extraction marks nothing
- **GIVEN** a watched video ingested with keyframes at 0s and 10s
- **WHEN** it is edited and keyframe extraction fails
- **THEN** neither keyframe carries the stale marker

#### Scenario: A keyframe that returns is cleared
- **GIVEN** a keyframe marked stale because an edit dropped it
- **WHEN** a later successful extraction of the same video yields that keyframe again
- **THEN** its stale marker is cleared
