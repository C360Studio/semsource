## MODIFIED Requirements

### Requirement: SemSource workbench capability contract

SemSource SHALL serve a version-1 capability document at `GET /source-manifest/capabilities` with maps of query and action entries by stable ID. An entry SHALL be `ready` when its route and named dependencies are ready, `not_ready` when a dependency is not, and `unsupported` when not implemented. Source readiness, there and in `/source-manifest/health`, SHALL follow the aggregate `phase` alone; both SHALL also flag a source that has a `last_error`.

#### Scenario: Headless client reads capabilities

- **WHEN** a headless client requests the workbench capability response without any UI profile running
- **THEN** it receives product/project identity, response version, readiness, query surfaces, optional
  action availability, and materialized-view availability

#### Scenario: Backend is partially ready

- **GIVEN** source discovery is complete but a required query index is not ready
- **WHEN** a client requests workbench capabilities
- **THEN** the response reports the authoritative partial-readiness state and does not advertise the
  affected query action as ready

#### Scenario: Optional readiness responder is unavailable

- **GIVEN** source status is available but an index readiness responder is missing, times out, or
  returns an undecodable payload
- **WHEN** a client requests workbench capabilities
- **THEN** the response remains HTTP 200 with the affected query `not_ready`
- **AND** the affected signal has state `unknown` and reason `status_unavailable`
- **AND** raw transport or payload detail is not exposed
- **AND** repeated discovery requests do not count expected responder absence against the shared NATS
  circuit breaker

#### Scenario: An all-reported source is errored

- **GIVEN** a reported source is errored or lost entities it offered during its seed, so the aggregate phase is
  `degraded`
- **WHEN** a client requests workbench capabilities and health
- **THEN** source and overall readiness are not ready and health is not healthy
- **AND** the capabilities response carries a sanitized retryable reason without the source error detail

#### Scenario: A file that cannot be parsed

- **GIVEN** every source has seeded and one has a nonzero error count but no last error
- **WHEN** a client requests status, workbench capabilities and health
- **THEN** the phase is `ready`, source readiness is `ready` without a reason, and health is healthy
- **AND** status still reports the source's error count

#### Scenario: A seeded source's polls fail

- **GIVEN** the aggregate phase is `ready` and a git or s3 source has the last error `WATCH_FAILED`
- **WHEN** a client requests workbench capabilities and health
- **THEN** source readiness is `ready` with reason `source_errors_present`, without the error detail
- **AND** health is healthy with its `Sources` row unhealthy
- **AND** both flags are gone once a poll has succeeded and the source has reported

#### Scenario: A source's seed keeps failing

- **GIVEN** a source has not seeded and carries its seed's last error
- **WHEN** a client requests workbench capabilities and health
- **THEN** source readiness has the state of the aggregate phase, `seeding` and then `degraded` after the seed timeout,
  with reason `source_errors_present`
- **AND** health's `Sources` row is unhealthy

#### Scenario: The source list does not wait for sources

- **GIVEN** the aggregate phase is `seeding` or `degraded`
- **WHEN** a client requests workbench capabilities
- **THEN** `source_inventory` is `ready` and its route returns the configured sources

#### Scenario: The project key is not an entity ID

- **WHEN** a client requests workbench capabilities
- **THEN** the project key is the configured deployment namespace with `identity_kind: deployment_namespace`

#### Scenario: Optional action is not implemented

- **GIVEN** OKF or materialized-view behavior is not present in this SemSource version
- **WHEN** a client requests workbench capabilities
- **THEN** the response marks the known action `unsupported` with a machine-readable reason
- **AND** the client does not need to call a nonexistent feature route

#### Scenario: Version-1 server adds a capability

- **GIVEN** a version-1 client ignores unknown fields and capability keys
- **WHEN** a newer version-1 server adds a query, action, contract, or optional metadata field
- **THEN** the client continues to use known fields without a contract-version change
