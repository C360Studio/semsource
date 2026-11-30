## ADDED Requirements

### Requirement: The compose stack passes the API token to SemSource

The shipped compose stack SHALL pass `SEMSOURCE_API_TOKEN` from the operator's environment into the semsource container, and its semsource healthcheck MUST keep probing `/source-manifest/status` and send that token as a bearer header, expanded by the container's shell at probe time, so a token-guarded container still reports healthy.

#### Scenario: Token set in the operator's environment

- **GIVEN** the operator runs the core compose stack with `SEMSOURCE_API_TOKEN` set
- **WHEN** the semsource container starts
- **THEN** a request to `/source-manifest/sources` on the published port without the header is answered `401`
- **AND** the container reaches `healthy`

#### Scenario: Token unset

- **GIVEN** the operator runs the core compose stack without `SEMSOURCE_API_TOKEN`
- **WHEN** the semsource container starts
- **THEN** it reaches `healthy` and its routes answer without a header
