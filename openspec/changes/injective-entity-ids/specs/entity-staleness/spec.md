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
A video entity SHALL record whether its latest keyframe extraction succeeded and, only when it did, reference each current keyframe. An extraction with any missing or unreadable frame, or an untimed frame, is failed. The staleness pass MUST mark a keyframe its video's successful extraction does not reference, and MUST NOT mark or clear keyframes after a failed or skipped one. A video source SHALL trigger the pass when a successful extraction's keyframe set changes.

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
