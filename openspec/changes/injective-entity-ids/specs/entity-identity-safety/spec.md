## ADDED Requirements

### Requirement: Git commit entity IDs carry the full object name
A git commit's entity ID SHALL use the commit's full object name as its instance segment, never a prefix of it. The shortened SHA MAY remain a fact on the entity.

#### Scenario: Two commits sharing a seven-character prefix stay distinct
- **GIVEN** two commits whose SHAs share their first seven characters
- **WHEN** the git source ingests both
- **THEN** two distinct `git.commit` entity IDs exist, each ending in its full SHA

### Requirement: Name-derived instance segments use a reversible encoding
An instance segment derived from a document path, object key, passage, git author, git branch, media file or keyframe SHALL use a reversible encoding: bytes in `[A-Za-z0-9-]` pass through and every other byte, `_` included, MUST be escaped; a first byte that is `0` or not alphanumeric MUST be escaped behind a `0` prefix. Distinct inputs within one system SHALL never share an instance, by construction rather than by hash; `SanitizeSegment`'s hash-suffix passthrough MUST NOT be used.

#### Scenario: Paths that differ only in punctuation are distinct documents
- **GIVEN** one doc root holding `docs/a-b.md`, `docs/a/b.md`, `docs/a.b.md` and `docs/a b.md`
- **WHEN** the doc source ingests the root
- **THEN** four distinct document entity IDs exist, and no passage ID is shared between them

#### Scenario: Object keys that differ only in punctuation are distinct documents
- **GIVEN** an object-store source listing `2024.01/r.md` and `2024-01/r.md`
- **WHEN** it ingests both
- **THEN** two distinct document entity IDs exist

#### Scenario: A literal name equal to another name's sanitized form stays distinct
- **GIVEN** a repository with branches `feature/x` and `feature-x-217d2bf5`, and commits by `a.b@x.com` and `a-b@x.com`
- **WHEN** the git source ingests them
- **THEN** two distinct `git.branch` IDs and two distinct `git.author` IDs exist

#### Scenario: A plain branch name keeps its ID
- **WHEN** the git source ingests branch `main`
- **THEN** the branch instance segment is `main`

#### Scenario: A leading zero is escaped behind a 0 prefix
- **WHEN** a document named `0-intro.md` is encoded
- **THEN** its instance segment is `0_30-intro_2emd`, not `0-intro_2emd`

### Requirement: Name-derived IDs over the size limit are hashed or refused, never truncated
When an encoded name-derived ID would exceed the entity-ID byte limit, its instance SHALL become a reserved-prefix form carrying the full SHA-256 of the raw name. That prefix MUST be one no encoded instance can start with. If that form still exceeds the limit, the producer MUST refuse the item: it publishes no entity and writes no blob for it, counts the refusal, and logs the name. Truncation that folds two names onto one ID MUST NOT occur.

#### Scenario: Two long paths sharing a prefix stay distinct
- **GIVEN** two document paths that share their first 300 bytes and whose encoded IDs exceed the limit
- **WHEN** the doc source ingests both
- **THEN** two distinct document IDs exist, each within the limit

#### Scenario: An ID at exactly the limit is kept as encoded
- **WHEN** a path's encoded ID is exactly the byte limit
- **THEN** the ID uses the encoded instance, not the hashed form

#### Scenario: An authority with no room for the hashed form is refused at config load
- **GIVEN** a configuration whose `namespace` plus `platform_id` total 77 bytes
- **WHEN** the configuration is loaded or validated
- **THEN** it is refused and no source is ingested

#### Scenario: A long document name under the widest admitted authority is hashed, not refused
- **GIVEN** a `namespace` plus `platform_id` of 76 bytes and a document whose encoded ID exceeds the limit
- **WHEN** the doc source ingests it
- **THEN** its ID uses the hashed form within the limit, and nothing is refused

#### Scenario: Under a long repository system, only the git items that cannot fit are refused
- **GIVEN** a git repository whose system makes the author and branch prefixes 248 bytes, so branch `main` (252 bytes) and author `a_40x` (253) fit but the 40-hex commit ID (288) does not
- **WHEN** the git source ingests the repository
- **THEN** the branch and author are published, the commit is not, and the one refusal is counted and logged

#### Scenario: A repository system with no room for any git instance refuses each git item
- **GIVEN** a git repository whose system alone puts the author and branch prefixes over 256 bytes
- **WHEN** the git source ingests the repository
- **THEN** no author, branch or commit entity is published, and each of the three refusals is counted and logged

### Requirement: Media entity identity is the file's path within its root
An image, video or audio entity's instance SHALL be the encoded path relative to its configured root, and a keyframe's SHALL be the encoded video path and its canonical frame time. The content hash SHALL remain a fact. Blob, thumbnail and keyframe storage keys MUST be derived from the entity's system and instance, never from a frame index, and the ID MUST be built before any blob is written. A media source whose roots of one kind share a system MUST be refused before ingest.

#### Scenario: Distinct files never share an entity or a blob key
- **GIVEN** two different image files in one root
- **WHEN** the image source ingests them with a store configured
- **THEN** they have distinct entity IDs and distinct `storage_ref` keys

#### Scenario: Two roots with one directory name are refused
- **GIVEN** an image source with paths `/a/photos` and `/b/photos`, each holding a `cover.png` with different bytes
- **WHEN** `semsource validate` runs, the source is added at runtime, or the image handler is started with both roots
- **THEN** it is refused naming both roots, and no entity or blob is written

#### Scenario: An edited file stays one entity
- **GIVEN** an ingested image at `img/a.png`
- **WHEN** its bytes change and it is re-ingested
- **THEN** exactly one image entity exists for `img/a.png`, with the same ID and the new file hash

#### Scenario: Identical files at two paths are two entities
- **WHEN** byte-identical files exist at `img/a.png` and `img/b.png` in one root
- **THEN** two image entities exist, each with its own file path and blob key

### Requirement: Keyframe identity is the frame's source presentation time
In every extraction mode, interval included, a keyframe's canonical time SHALL be the source presentation timestamp of the selected input frame, converted exactly to integer microseconds; never an output or grid time, an index times an interval, or a whole-second rounding. One source frame MUST NOT yield two keyframes. That one value MUST form the keyframe's ID, its blob key and its video's reference to it. Two selected frames of one extraction that share a canonical time MUST make that extraction failed.

#### Scenario: A scene cut that moves keeps no stale identity
- **GIVEN** a generated clip whose one scene cut is at 10s, ingested in scene mode through ffmpeg
- **WHEN** the clip is replaced by one whose cut is at 12s, with the same number of selected frames
- **THEN** the new keyframe's ID and blob key differ from the old keyframe's

#### Scenario: A move within one second is a new keyframe
- **GIVEN** a generated clip whose scene cut is at 10.2s, ingested in scene mode through ffmpeg
- **WHEN** the clip is replaced by one whose cut is at 10.6s, with the same number of selected frames
- **THEN** the new keyframe's ID and blob key differ from the old keyframe's

#### Scenario: Interval-mode frames that move within their slots are new keyframes
- **GIVEN** a generated 5 fps clip whose first frame in each 1-second slot is at 0s, 1s and 2s, ingested in interval mode through ffmpeg
- **WHEN** it is replaced by a clip with the same slot count whose first frames are at 0.2s, 1.2s and 2.2s
- **THEN** each new keyframe's ID, blob key and parent reference use 200000, 1200000 and 2200000 microseconds, and the old keyframes are marked stale
