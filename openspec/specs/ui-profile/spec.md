# ui-profile Specification

## Purpose

Define SemSource's optional browser-profile packaging, same-origin proxy contract, and integration
evidence while preserving the UI-independent backend as the default deployment.
## Requirements
### Requirement: Same-origin SemSource routes for the UI profile

The UI profile SHALL expose a Caddy entry point on the configured C360 port that serves the SemSource
workbench and routes SemSource backend APIs on the same origin. The route map SHALL include `/health`,
`/graphql`, `/source-manifest/*`, `/code-context/*`, `/doc-context/*`, `/mcp-gateway/*`, `/metrics`, and
the raw `/ws` WebSocket. It SHALL NOT imply or proxy SemTeams-only routes. The retired raw-stream
path `/graph` SHALL return the terminal JSON 404 (the contract moved to `/ws` when semstreams
beta.160 pinned the websocket output's serving path — semsource#147, upstream ask semstreams#945).

The `/health` route SHALL proxy a SemSource-owned health envelope and return HTTP 200 JSON, including
at least `component: semsource`, `healthy`, `status`, `message`, `namespace`, `phase`, and
`total_entities`. It SHALL NOT be a static proxy-only response, fall through to the UI server, or
return non-JSON text.

#### Scenario: Health is machine-readable for the workbench

- **WHEN** a browser or Playwright test requests `GET /health` through the Caddy entry point
- **THEN** it receives HTTP 200 JSON from SemSource with `component: semsource`, `healthy: true`,
  source-manifest status fields, and a human-readable message

#### Scenario: Source status is proxied through Caddy

- **WHEN** a browser requests `GET /source-manifest/status` through the Caddy entry point
- **THEN** it receives the SemSource status payload with `namespace` and aggregate `phase`

#### Scenario: GraphQL is routed to the SemSource graph gateway

- **WHEN** a browser posts a GraphQL request to `/graphql` through the Caddy entry point
- **THEN** the request reaches the SemSource graph gateway and returns a GraphQL-shaped JSON response
  rather than UI HTML or a proxy 404

### Requirement: Light Playwright UI-profile smoke

SemSource SHALL provide a lightweight Playwright e2e smoke for the `ui` profile that uses the
SemSource-owned Playwright dependency, actively polls the Caddy entry point, and asserts the shell and
SemSource backend routes are reachable. The smoke SHALL have bounded deadlines and actionable failure
messages that include the last observed HTTP response for failed endpoint polls.

SemSource SHALL also provide a one-command smoke target that starts the `ui` profile, runs the
Playwright assertions, and tears the profile down by default. The released smoke path SHALL NOT require
a sibling checkout or local Node toolchain. An explicitly selected development source override MAY
preflight only the prerequisites for that override.

#### Scenario: UI profile smoke proves the operator path

- **GIVEN** the `ui` profile stack is running with its SemSource-owned artifact
- **WHEN** the Playwright smoke is executed against the configured Caddy URL
- **THEN** it verifies `/health`, `/source-manifest/status`, `/graphql`, and `/` through the same origin
  an operator uses

#### Scenario: Smoke failures include concrete state

- **WHEN** an endpoint never reaches the expected state before the deadline
- **THEN** the failing assertion reports the endpoint, final HTTP status, and final response body
  snippet

#### Scenario: One-command smoke owns profile lifecycle

- **WHEN** an operator runs the UI-profile smoke target
- **THEN** it starts `docker compose --profile ui`, runs the Playwright smoke against the Caddy origin,
  and tears the profile down when the smoke exits

#### Scenario: Released smoke needs no local UI source

- **GIVEN** no sibling UI checkout or local Node toolchain exists
- **WHEN** an operator runs the released UI-profile smoke target
- **THEN** it starts and validates the pinned artifact without local UI preflight failure

#### Scenario: Mutable convenience tag is rejected

- **GIVEN** the operator supplies `latest` with or without a digest
- **WHEN** released-image verification or profile preflight runs
- **THEN** it rejects the reference as release evidence

#### Scenario: Smoke owns its Playwright dependency

- **WHEN** the SemSource UI smoke resolves Playwright
- **THEN** it uses the dependency declared and locked under `ui/`
- **AND** it does not resolve a SemTeams or donor checkout

### Requirement: Optional SemSource UI profile

SemSource SHALL provide an opt-in Compose `ui` profile using a SemSource-owned workbench artifact built
from `ui/`. The default core and embedded modes SHALL remain fully functional without resolving,
pulling, building, validating, or starting any UI dependency.

The released profile SHALL use an immutable SemSource UI image and SHALL NOT require a sibling source
checkout or local JavaScript toolchain. An explicit development path MAY build `./ui`, but it SHALL NOT
be a production prerequisite.

#### Scenario: Default Compose path remains headless

- **WHEN** an operator renders or starts the default Compose configuration without optional profiles
- **THEN** no UI service, proxy, image, sibling checkout, or Node prerequisite is required

#### Scenario: Operator explicitly starts the SemSource workbench

- **WHEN** an operator enables the `ui` profile
- **THEN** the SemSource-owned workbench artifact and same-origin proxy start alongside the
  core stack

#### Scenario: Released workbench requires no sibling checkout

- **GIVEN** no C360 UI source repository or Node toolchain exists on the host
- **WHEN** the operator starts the released `ui` profile
- **THEN** it uses the immutable released SemSource artifact without attempting a local UI build

#### Scenario: Embedded consumer remains UI-independent

- **WHEN** another sem* product starts or connects to SemSource as a service
- **THEN** SemSource ingestion, readiness, HTTP, MCP, NATS, GraphQL, and graph behavior work without the
  UI artifact

#### Scenario: Former SemTeams behavior is absent

- **WHEN** an operator enables the repurposed `ui` profile
- **THEN** it serves the SemSource workbench and does not build, mount, or expose the former SemTeams UI

#### Scenario: Development build is explicit

- **GIVEN** a developer explicitly selects the documented local UI build path
- **WHEN** the `ui` profile is rendered
- **THEN** it builds `./ui` without changing the immutable released default

#### Scenario: Donor paths are absent

- **WHEN** the released and development UI profiles are rendered
- **THEN** neither configuration references `../semteams`, `../semstreams-ui`, or another donor UI

### Requirement: Workbench and headless release evidence

SemSource SHALL verify headless and UI releases independently. Every PR SHALL run release-verifier
contracts without publishing. Locked UI quality, browser and clean production-image checks SHALL run
on PRs touching `ui/`, `test/ui/` or the CI workflow, or if scope is uncertain. Main and release-tag
pushes SHALL run all checks before publication. Publication and release smoke SHALL satisfy all
provenance, platform and immutable-pin rules below.

#### Scenario: Pinned workbench compatibility is tested

- **GIVEN** the released `ui` profile is started with its immutable SemSource artifact and a real
  SemSource backend
- **WHEN** the SemSource workbench smoke runs
- **THEN** it actively verifies the workbench shell, SemSource health and authoritative readiness, source
  status, search or query reachability, accessible search result/detail selection and navigation, and the
  advertised graph state

#### Scenario: Pull request validates without publishing

- **WHEN** a pull request that changes `ui/` (its Dockerfile included), `test/ui/` or the CI workflow runs CI
- **THEN** locked UI quality, browser, clean production-image, and release-verifier contract gates run
- **AND** no UI image is published and the job has no package-write permission

#### Scenario: Pull request without a UI change skips the UI gates

- **GIVEN** a pull request that changes nothing under `ui/` or `test/ui/`, nor the CI workflow
- **WHEN** it runs CI
- **THEN** the UI quality, browser and clean-image steps are skipped and `Required` can still pass
- **AND** release-verifier contract gates run, no UI image is published and no job has package-write
  permission
- **AND** an error while deciding runs the UI gates instead of skipping them
- **AND** a UI gate that runs and fails still fails `Required`

#### Scenario: Trusted main publication is derived deterministically

- **GIVEN** a trusted push to `main` at a full Git revision
- **WHEN** the UI image is published
- **THEN** it receives `latest` and `sha-<full-revision>` tags
- **AND** the SHA tag, not `latest`, is the verification tag passed to release verification
- **AND** every platform image carries `org.opencontainers.image.version` `sha-<full-revision>` and
  `org.opencontainers.image.revision` equal to the full revision

#### Scenario: Trusted release publication is derived deterministically

- **GIVEN** a trusted push of a valid `v`-prefixed SemVer tag
- **WHEN** the UI image is published
- **THEN** it receives both the exact `v<semver>` and plain `<semver>` tags
- **AND** the exact `v` tag is the verification tag passed to release verification
- **AND** every platform image carries `org.opencontainers.image.version` equal to the plain SemVer and
  `org.opencontainers.image.revision` equal to the full revision

#### Scenario: Published manifest becomes release evidence

- **GIVEN** the UI image has been published
- **WHEN** the separate release-smoke job verifies the publication
- **THEN** the publish job has exposed to it the image repository, manifest digest, verification tag,
  version, and full revision
- **AND** the tag currently resolves to that exact digest, which is a multi-platform OCI index containing
  both `linux/amd64` and `linux/arm64`
- **AND** each platform image carries the expected OCI labels, and the locally pulled exact reference
  reports the same repository digest
- **AND** the released profile runs with that exact tag-plus-digest, and Compose rendering, the running
  container, and `task ui:smoke` use the same immutable pin
- **AND** success evidence records the authoritative GitHub Actions run URL and attempt

#### Scenario: Published-image verification fails

- **WHEN** registry provenance, manifest platforms, OCI labels, local repository digest, Compose pin,
  running-container pin, or released-profile smoke does not match, or the reference offered as evidence is
  `latest`, even digest-qualified
- **THEN** release evidence is not published as successful
- **AND** the CI run retains actionable profile failure diagnostics

#### Scenario: Headless release path is tested independently

- **WHEN** the SemSource core smoke runs without optional UI profiles
- **THEN** it proves the same backend starts, is ready, and serves its non-UI HTTP/MCP/query contracts
  without pulling or starting a UI artifact

#### Scenario: Platform images build natively and merge both-or-nothing

- **GIVEN** a trusted push to `main` or a valid `v`-prefixed SemVer tag, the only events that receive
  package-write permission or publish
- **WHEN** the UI image is published to `ghcr.io/c360studio/semsource-ui`
- **THEN** `linux/amd64` and `linux/arm64` each build on a native runner without emulation and push by digest
  without a tag
- **AND** a separate merge step creates the tagged index only from exactly one valid digest per platform, and
  reports the index digest read back from the registry
- **AND** a missing, malformed, or extra digest, or a tag outside the repository, publishes nothing
- **AND** re-running a failed platform build replaces only that platform's digest

