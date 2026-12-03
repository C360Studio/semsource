## ADDED Requirements

### Requirement: A remote git source follows its remote on every poll

A watched git source configured with a URL and no local path SHALL, on every poll, fetch from its remote and fast-forward its checkout before reading HEAD, so a commit pushed to the remote produces a change event within one poll interval. A poll whose fetch or fast-forward fails MUST add one to the source's error count and skip that poll. A failing fetch SHALL log `Warn` when it starts failing and `Info` when it recovers, not on every poll. A source with a local path MUST NOT fetch.

#### Scenario: A commit pushed to the remote after startup is ingested

- **GIVEN** a watched git source whose only configured location is the URL of another repository
- **WHEN** a commit is added to that repository after the watch has started
- **THEN** a later change event carries that commit's entity state

#### Scenario: A remote that cannot be fetched is counted and logged once

- **GIVEN** a watched git source whose remote repository has been removed after the watch started
- **WHEN** three polls fail to fetch
- **THEN** the source's error count has risen by at least three
- **AND** exactly one `Warn` names the failing fetch, and no change event is emitted
- **AND** once the remote is restored, one `Info` reports the recovery

#### Scenario: A remote that rewinds or diverges is a failed poll

- **GIVEN** a watched git source, on its remote's default branch or an explicit one, whose last change event carried the branch's latest commit
- **WHEN** the remote branch is moved back to an ancestor of that commit, or to a commit that does not descend from it
- **THEN** each poll adds one to the error count and emits no change event, and the checkout keeps its HEAD
- **AND** exactly one `Warn` names the failing fetch, and once the remote tip is that commit again one `Info` reports the recovery

### Requirement: A repo source's poll interval governs its git child

When a `repo` source declares `poll_interval`, every `git` source it expands into SHALL carry that interval, for single-branch, per-branch and parent-clone expansion alike. A repo source that leaves `poll_interval` unset MUST leave it unset on the `git` child, so the spawn default applies.

#### Scenario: A declared interval survives expansion

- **WHEN** a `repo` source declares `poll_interval: 5m` and is expanded single-branch, per-branch, or as a parent clone
- **THEN** every `git` source it expands into has `poll_interval` `5m`

#### Scenario: An unset interval keeps the spawn default

- **WHEN** a `repo` source does not declare `poll_interval`
- **THEN** the `git` source it expands into has no `poll_interval` and is spawned with the default
