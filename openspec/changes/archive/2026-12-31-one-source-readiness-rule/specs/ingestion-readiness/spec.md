## ADDED Requirements

### Requirement: Every surface judges sources by the aggregate phase

`/source-manifest/capabilities` and `/source-manifest/health` SHALL derive source readiness and `healthy` from the aggregate `phase` that `/source-manifest/status` reports. While a source has a `last_error`, both SHALL flag it beside that value, without the error's detail: capabilities in the source `reason`, health in its `Sources` row. An error count alone SHALL NOT change readiness or raise the flag.

#### Scenario: A file is skipped because it does not parse

- **GIVEN** every source has seeded and one has a nonzero error count but no `last_error`
- **WHEN** a client requests status, capabilities and health
- **THEN** the phase is `ready`, source readiness is `ready` without a reason, and health is healthy in every row
- **AND** status still reports the error count

#### Scenario: A seeded source's polls fail and recover

- **GIVEN** the phase is `ready` and a git, s3, url or code source has the last error `WATCH_FAILED`
- **WHEN** a client requests capabilities and health
- **THEN** source readiness is `ready` with reason `source_errors_present`
- **AND** health is healthy with its `Sources` row unhealthy
- **AND** both flags are gone once the source has reported without a `last_error`

#### Scenario: A source's seed keeps failing

- **GIVEN** a source that was configured at boot has not seeded and carries its seed's `last_error`
- **WHEN** a client requests capabilities and health
- **THEN** the source state is `seeding`, and `degraded` after the seed timeout, with reason `source_errors_present`
- **AND** health's `Sources` row is unhealthy, and health is not healthy once the phase is `degraded`

#### Scenario: A seed lost entities

- **GIVEN** every source has seeded and one reports lost entities
- **THEN** the phase and the source state are `degraded`, and health is not healthy

### Requirement: A url source reports that none of its pages can be fetched

A url source SHALL set `last_error` with code `WATCH_FAILED` while the latest fetch of every configured page has failed, during its seed or a later poll, and SHALL clear it once a fetch succeeds. Its error count SHALL include the pages whose latest fetch failed. The message SHALL name the failing page's host and a fixed cause or HTTP status, and MUST NOT contain the configured URL or the client's error. A fetch ended by a stop is not a failure.

#### Scenario: The only page cannot be fetched

- **GIVEN** a url source with one page whose host refuses the connection
- **WHEN** its seed has finished
- **THEN** the source reports phase `watching`, a nonzero error count and `last_error` with code `WATCH_FAILED`
- **AND WHEN** a later poll fetches the page
- **THEN** `last_error` is absent and the page no longer counts as an error

#### Scenario: A page fails after it was fetched

- **GIVEN** a seeded url source with one page
- **WHEN** a poll fails
- **THEN** `last_error` has code `WATCH_FAILED` until a poll succeeds, including one answered `304`

#### Scenario: One of several pages is dead

- **GIVEN** a url source with two pages, one fetched and one answered `404`
- **THEN** the error count is 1 and `last_error` is absent
- **AND WHEN** the other page's poll fails too
- **THEN** the error count is 2 and `last_error` is set

#### Scenario: The URL carries a credential

- **GIVEN** a page URL with user info and a signed query whose fetch fails, directly or after a redirect
- **THEN** the serialized status report contains neither, and `last_error` names the host

### Requirement: A code source reports that a folder cannot be reindexed

A code source SHALL set `last_error` with code `WATCH_FAILED` when a periodic reindex fails for one of its configured folders, and SHALL clear it after a pass in which none fails. The message SHALL name the configured folder and a fixed cause, and MUST NOT contain the underlying error. A file that is skipped because it does not parse is not a failed reindex, and a pass ended by a stop changes nothing.

#### Scenario: The folder is deleted and comes back

- **GIVEN** a seeded code source that reindexes periodically
- **WHEN** its folder is deleted and a pass runs
- **THEN** `last_error` has code `WATCH_FAILED` and names the folder, and the source's phase is unchanged
- **AND WHEN** the folder is back and a pass succeeds
- **THEN** `last_error` is absent

#### Scenario: One of two folders is gone

- **GIVEN** a code source with two folders, one of them deleted
- **WHEN** a pass reindexes the other folder successfully
- **THEN** `last_error` names the deleted folder

#### Scenario: A file does not parse

- **WHEN** a pass finds a file that does not parse
- **THEN** the error count rises and `last_error` is absent
