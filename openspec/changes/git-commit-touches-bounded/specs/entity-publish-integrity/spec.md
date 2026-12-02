## ADDED Requirements

### Requirement: A git commit entity states only the files it changed, within a bounded path count and size

A git commit entity SHALL still be published when its changed paths are omitted. When the commit is a shallow boundary of the repository it MUST carry no `source.git.commit-touches` triple and exactly one `source.git.commit-touches-omitted` triple with the object `shallow-boundary`, whatever its size. For every other commit, a genuine root included, whose changed paths number at most 1,000 and total at most 262,144 bytes, it MUST carry every changed path as `source.git.commit-touches` and no `source.git.commit-touches-omitted` triple; when either limit is exceeded it MUST carry no `touches` triple and exactly one `source.git.commit-touches-omitted` triple with the object `over-limit`. Each `touches` object SHALL be the path as git stores it when that path is valid UTF-8 with no `"`, `\` or control byte, and otherwise git's C-quoted form of it; the limits count the bytes git stores.

#### Scenario: A shallow clone's boundary commit does not claim its whole tree

- **GIVEN** a repository of three commits, each adding one file, cloned with `--depth 1`
- **WHEN** the git source ingests the clone
- **THEN** the boundary commit's entity has no `source.git.commit-touches` triple and one `source.git.commit-touches-omitted` triple with the object `shallow-boundary`
- **AND** the entity still carries its SHA, subject and authored-by triples

#### Scenario: A shallow boundary takes precedence over size

- **GIVEN** a repository whose latest commit modifies one file in a tree of 1,001 files, cloned with `--depth 1`
- **WHEN** the git source ingests the clone
- **THEN** the boundary commit's entity has no `source.git.commit-touches` triple and exactly one `source.git.commit-touches-omitted` triple, with the object `shallow-boundary`

#### Scenario: A commit with more paths than the bound is published without them

- **GIVEN** a full repository whose second commit adds 1,001 files
- **WHEN** the git source ingests it
- **THEN** that commit's entity has no `source.git.commit-touches` triple and one `source.git.commit-touches-omitted` triple with the object `over-limit`
- **AND** its marshalled entity message is smaller than 1,048,576 bytes

#### Scenario: A commit at the bound keeps its complete set

- **GIVEN** a full repository whose second commit adds exactly 1,000 files with short names
- **WHEN** the git source ingests it
- **THEN** that commit's entity has 1,000 `source.git.commit-touches` triples naming exactly those files and no `source.git.commit-touches-omitted` triple

#### Scenario: Paths totalling exactly the byte bound keep their complete set

- **GIVEN** a commit whose changed paths number fewer than 1,000 and total exactly 262,144 bytes
- **WHEN** the git source ingests it
- **THEN** its entity carries every one of those paths as `source.git.commit-touches` and no `source.git.commit-touches-omitted` triple

#### Scenario: Long paths reach the byte bound before the count bound

- **GIVEN** a commit whose changed paths number fewer than 1,000 but total 262,145 bytes
- **WHEN** the git source ingests it
- **THEN** its entity has no `source.git.commit-touches` triple and is marked `over-limit`

#### Scenario: An ordinary commit is unchanged

- **GIVEN** a full repository whose genuine root commit adds two files and whose second commit modifies one
- **WHEN** the git source ingests it
- **THEN** the root commit touches both files, the second touches the one file, and neither carries `source.git.commit-touches-omitted`

#### Scenario: Paths are counted and published as git stores them

- **GIVEN** a root commit adding 400 files, each named three digits and 60 copies of `日` (73,200 bytes in all), in a repository with `core.quotePath` on
- **WHEN** the git source ingests it
- **THEN** that commit's entity carries those 400 names, unquoted, as `source.git.commit-touches` and no `source.git.commit-touches-omitted` triple
- **AND** a commit adding 1,000 files and one named a single space is marked `over-limit`

#### Scenario: Git display configuration does not change a commit's paths

- **GIVEN** a full repository with `log.showRoot` off and rename detection on, whose genuine root adds `a.go` and `b.go` and whose later commit renames `b.go` to `c.go`
- **WHEN** the git source ingests it
- **THEN** the root touches `a.go` and `b.go`, and the rename touches `b.go` and `c.go`
- **AND** with `diff.ignoreSubmodules` set to `all`, a commit adding a gitlink `module` touches exactly `module`

#### Scenario: A boundary that moves during the walk is not mixed with it

- **GIVEN** a clone whose shallow boundary a fetch moves while the git source walks its history, including a fetch that makes a full clone shallow just before the walk and another that unshallows it just after
- **WHEN** the git source ingests it
- **THEN** each commit's paths are classified against the boundary the walk itself saw: a boundary commit carries only the `shallow-boundary` marker, or, once deepened, exactly the paths it changed

#### Scenario: The bounds govern raw path bytes, not the message

- **GIVEN** a commit within both bounds whose paths JSON escapes heavily, or whose subject is longer than about 500 KiB
- **WHEN** the git source publishes its entity
- **THEN** the entity carries its complete path set, and its message can still exceed NATS `max_payload`; this residual loss is recorded, not prevented

#### Scenario: Names that are not valid UTF-8 stay distinct and recoverable

- **GIVEN** a commit whose tree adds three files named by the single byte `FE`, the single byte `FF`, and the literal six characters `"\376"`
- **WHEN** the git source publishes its entity and the message is decoded from JSON
- **THEN** its `source.git.commit-touches` objects are exactly `"\376"`, `"\377"` and `"\"\\376\""`, three distinct strings, each of which unquotes to the bytes git stores
- **AND** a commit adding `日本.txt` and `a b` touches exactly those two strings, unquoted
