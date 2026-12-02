## ADDED Requirements

### Requirement: A git commit entity states only the files it changed, within a bounded path count and size

A git commit entity SHALL still be published when its changed paths are omitted. When the commit is a shallow boundary of the repository it MUST carry no `source.git.commit-touches` triple and exactly one `source.git.commit-touches-omitted` triple with the object `shallow-boundary`, whatever its size. For every other commit, a genuine root included, whose changed paths number at most 1,000 and total at most 262,144 bytes, it MUST carry every changed path as `source.git.commit-touches` and no `source.git.commit-touches-omitted` triple; when either limit is exceeded it MUST carry no `touches` triple and exactly one `source.git.commit-touches-omitted` triple with the object `over-limit`.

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
