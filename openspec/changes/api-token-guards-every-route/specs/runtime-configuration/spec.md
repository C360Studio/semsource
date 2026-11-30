## ADDED Requirements

### Requirement: The API token guards every route on the shared HTTP server

When `SEMSOURCE_API_TOKEN` is set, SemSource SHALL refuse every request to the ServiceManager's shared HTTP server that does not carry `Authorization: Bearer <token>`, answering `401` with `WWW-Authenticate: Bearer`, except a request whose path is exactly `/health`, `/healthz` or `/readyz`. The check MUST run before routing, so a route registered by any component, now or later, is covered without its own check. When the token is unset or empty, no request is refused for lacking it.

#### Scenario: A read route needs the token

- **GIVEN** `SEMSOURCE_API_TOKEN` is set
- **WHEN** a client requests `GET /source-manifest/sources`, `GET /source-manifest/status`, `POST /code-context/search`, or `POST /graph-gateway/graphql` without the header
- **THEN** SemSource answers `401` with `WWW-Authenticate: Bearer` and the route's handler does not run

#### Scenario: A readiness poller sends the token

- **GIVEN** `SEMSOURCE_API_TOKEN` is set
- **WHEN** a client requests `GET /source-manifest/status` with `Authorization: Bearer <token>`
- **THEN** the request reaches the status handler and its body carries the readiness `phase`

#### Scenario: A route that is not registered is refused the same way

- **GIVEN** `SEMSOURCE_API_TOKEN` is set
- **WHEN** a client requests a path no component registered, without the header
- **THEN** SemSource answers `401`, not `404`

#### Scenario: The probes stay open by exact path

- **GIVEN** `SEMSOURCE_API_TOKEN` is set
- **WHEN** a client requests `/health`, `/healthz` or `/readyz` without the header
- **THEN** the request reaches its handler
- **AND** a request to `/healthz/x` or `/source-manifest/health` without the header is answered `401`

#### Scenario: No token, no check

- **GIVEN** `SEMSOURCE_API_TOKEN` is unset
- **WHEN** a client requests any route without the header
- **THEN** no request is refused for lacking it

### Requirement: The entity WebSocket export does not run unguarded

When `SEMSOURCE_API_TOKEN` is set, SemSource SHALL NOT start the `ENTITY_STATES` WebSocket export, because that export cannot check the token, and MUST log at Warn level at startup that it is off and why. When the token is unset or empty, the export starts as configured.

#### Scenario: Token set

- **GIVEN** `SEMSOURCE_API_TOKEN` is set
- **WHEN** SemSource composes its components
- **THEN** no WebSocket output component is among them
- **AND** a Warn-level startup log line says the export is off because it cannot check the token

#### Scenario: Token unset

- **GIVEN** `SEMSOURCE_API_TOKEN` is unset
- **WHEN** SemSource composes its components
- **THEN** the WebSocket output component is among them
