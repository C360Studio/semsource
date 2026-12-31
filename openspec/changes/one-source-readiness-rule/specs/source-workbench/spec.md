## MODIFIED Requirements

### Requirement: SemSource workbench capability contract

SemSource SHALL serve a version-1 capability document at `GET /source-manifest/capabilities` with the product and project, authoritative source and graph readiness, and maps of query and action entries by stable ID. An entry SHALL be `ready` when its route exists and named dependencies are ready, `not_ready` when one is not, and `unsupported` when not implemented; the last two SHALL carry a machine-readable reason. Unknown fields and map keys SHALL be additive-compatible within version 1.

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

- **GIVEN** every source has reported and one is errored, so the aggregate source phase is `degraded`
- **WHEN** a client requests workbench capabilities
- **THEN** source and overall readiness are not ready
- **AND** the response carries a sanitized retryable reason without the source error detail

#### Scenario: The source list does not wait for the sources

- **GIVEN** the aggregate source phase is `seeding` or `degraded`
- **WHEN** a client requests workbench capabilities
- **THEN** `source_inventory` is `ready` and names no readiness dependency, and its route returns the configured sources

#### Scenario: The project key is not an entity ID

- **WHEN** a client requests workbench capabilities
- **THEN** the project key SHALL be the configured deployment namespace with `identity_kind: deployment_namespace`
- **AND** the key SHALL NOT be represented as or interpreted as a six-part graph entity ID

#### Scenario: Optional action is not implemented

- **GIVEN** OKF or materialized-view behavior is not present in this SemSource version
- **WHEN** a client requests workbench capabilities
- **THEN** the response marks the known action `unsupported` with a machine-readable reason
- **AND** the client does not need to call a nonexistent feature route

#### Scenario: Version-1 server adds a capability

- **GIVEN** a version-1 client ignores unknown fields and capability keys
- **WHEN** a newer version-1 server adds a query, action, contract, or optional metadata field
- **THEN** the client continues to use known fields without a contract-version change
