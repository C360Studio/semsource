## ADDED Requirements

### Requirement: Git commit entity IDs carry the full object name
A git commit's entity ID SHALL use the commit's full object name as its instance segment, never a prefix of it. The shortened SHA MAY remain a fact on the entity.

#### Scenario: Two commits sharing a seven-character prefix stay distinct
- **GIVEN** two commits whose SHAs share their first seven characters
- **WHEN** the git source ingests both
- **THEN** two distinct `git.commit` entity IDs exist, each ending in its full SHA

### Requirement: Name-derived instance segments are injective
An instance segment derived from a path, object key, email address or branch name SHALL differ for distinct inputs within one system. When sanitizing changes the input, the segment MUST carry a hash of the raw input; an input that is already a valid segment SHALL pass through unchanged.

#### Scenario: Paths that differ only in punctuation are distinct documents
- **GIVEN** one doc root holding `docs/a-b.md`, `docs/a/b.md`, `docs/a.b.md` and `docs/a b.md`
- **WHEN** the doc source ingests the root
- **THEN** four distinct document entity IDs exist, and no passage ID is shared between them

#### Scenario: Object keys that differ only in punctuation are distinct documents
- **GIVEN** an object-store source listing `2024.01/r.md` and `2024-01/r.md`
- **WHEN** it ingests both
- **THEN** two distinct document entity IDs exist

#### Scenario: Authors and branches that differ only in punctuation stay distinct
- **GIVEN** commits by `a.b@x.com` and `a-b@x.com`, and branches `feature/x` and `feature-x`
- **WHEN** the git source ingests them
- **THEN** two distinct `git.author` IDs and two distinct `git.branch` IDs exist

#### Scenario: A valid branch name keeps its ID
- **WHEN** the git source ingests branch `main`
- **THEN** the branch instance segment is `main`

### Requirement: Media entity identity is the file's path within its root
An image, video or audio entity's instance segment SHALL be derived from the file's path relative to its configured root, never from its content. The blob, thumbnail and keyframe storage keys MUST use that instance. The content hash SHALL remain a fact.

#### Scenario: Distinct files never share an entity or a blob key
- **GIVEN** two different image files in one root
- **WHEN** the image source ingests them with a store configured
- **THEN** they have distinct entity IDs and distinct `storage_ref` keys

#### Scenario: An edited file stays one entity
- **GIVEN** an ingested image at `img/a.png`
- **WHEN** its bytes change and it is re-ingested
- **THEN** exactly one image entity exists for `img/a.png`, with the same ID and the new file hash

#### Scenario: Identical files at two paths are two entities
- **WHEN** byte-identical files exist at `img/a.png` and `img/b.png` in one root
- **THEN** two image entities exist, each with its own file path
