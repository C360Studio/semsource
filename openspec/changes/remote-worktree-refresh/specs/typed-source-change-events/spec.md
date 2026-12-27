## MODIFIED Requirements

### Requirement: A remote git source follows its remote on every poll

A watched git source with a URL and either no local path or a remote multi-branch branch's linked worktree SHALL, on every poll, fetch from its remote and fast-forward its checkout before reading HEAD, so a pushed commit produces a change event within one poll interval. A failed fetch or fast-forward MUST add one to the source's error count and skip that poll, logging `Warn` when failures start and `Info` when they recover, not on every poll. Any other source with a local path MUST NOT fetch.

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

#### Scenario: A local git source with a URL does not fetch

- **GIVEN** a watched git source configured with both a local path and a URL, outside any multi-branch source
- **WHEN** a commit is added to the URL's repository
- **THEN** the source fetches nothing and emits no change event for it
