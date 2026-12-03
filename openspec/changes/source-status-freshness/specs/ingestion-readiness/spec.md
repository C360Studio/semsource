## ADDED Requirements

### Requirement: A git source reports the commit and fetch its graph rests on

Every status surface SHALL report, for each git source, `head_commit`: the full SHA of the commit the source last built and handed to publication. A git source with a URL and no local path SHALL also report `last_fetch_at`, the time of its last successful fetch. A failed poll MUST leave both unchanged and SHALL set `last_error` with code `WATCH_FAILED` until a poll succeeds. A failing poll MUST NOT by itself change the source's phase or the aggregate phase.

#### Scenario: A fresh remote source names its commit and fetch

- **GIVEN** a watched git source whose only configured location is the URL of another repository
- **WHEN** a commit is added to that repository and the next poll publishes it
- **THEN** the source's `head_commit` is that commit's full SHA
- **AND** its `last_fetch_at` is not earlier than the time the commit was added

#### Scenario: A remote that cannot be fetched is visible on the status surface

- **GIVEN** a watched git source whose remote repository has been removed after its seed
- **WHEN** a poll fails to fetch
- **THEN** `head_commit` and `last_fetch_at` keep their values from before the removal
- **AND** `last_error` has code `WATCH_FAILED` and a message naming the failed fetch
- **AND** the aggregate phase is the same as before the failure

#### Scenario: Recovery clears the poll error

- **GIVEN** a git source whose `last_error` describes a failed poll
- **WHEN** a later poll fetches successfully
- **THEN** `last_error` is absent and `last_fetch_at` has advanced

#### Scenario: The more recent of a seed and a poll failure is reported

- **GIVEN** a git source whose seed recorded a failure and whose later poll then failed
- **THEN** `last_error` describes the poll failure

#### Scenario: A path source does not report a fetch

- **WHEN** a git source configured with a local path has seeded
- **THEN** it reports `head_commit` for its checkout's HEAD and no `last_fetch_at`
