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
