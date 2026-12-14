# compose-deployment Specification

## Purpose
Make the shipped Docker Compose stack a trustworthy install: durable across
container recreation, honestly health-checked, reproducible (pinned images,
identifiable builds), and bootable through every configuration path the
documentation advertises.
## Requirements
### Requirement: Every documented config path boots

Every configuration file shipped in `configs/` (including `configs/tiers/`) SHALL be bootable
under the shipped compose stack exactly as its documentation states (mount + `SEMSOURCE_CONFIG`
resolution), and the tier documentation SHALL match the actual mounts.

#### Scenario: tier0 boots as documented

- **WHEN** the stack is started with `SEMSOURCE_CONFIG=tier0-statistical.json` per the README
- **THEN** semsource boots healthy in BM25 mode (no crash loop)

### Requirement: Healthchecks prove liveness

The semsource compose healthcheck SHALL exercise a real serving surface (HTTP status endpoint),
so `healthy` implies the service answers requests — dependent services (Caddy) gate on truth.

#### Scenario: Wedged service goes unhealthy

- **WHEN** the semsource process stops serving HTTP while the binary still exists
- **THEN** the container transitions to unhealthy

### Requirement: Graph state survives container recreation

The NATS service SHALL persist JetStream state in a named volume and carry a restart policy, so
recreating containers does not silently wipe the graph.

#### Scenario: Recreate keeps entities

- **WHEN** the nats container is recreated after an ingest
- **THEN** previously ingested entities remain queryable

### Requirement: The default install indexes the whole workspace honestly

The default compose configuration SHALL index all languages the AST source supports for the
mounted workspace (or state its restriction prominently at startup), so polyglot repos do not get
a silently partial graph from the one-command install.

#### Scenario: Polyglot repo coverage

- **WHEN** `docker compose up` runs against a repo containing Go and TypeScript/Svelte code
- **THEN** symbols from all of those languages are queryable (or the startup log and docs state
  the configured restriction explicitly)

### Requirement: Shipped images are pinned and identifiable

Compose service images SHALL be pinned immutably (digest or exact version, no bare `latest` and no
floating major or minor tag), and the built semsource image SHALL report its version and commit via
`semsource version`. The NATS server image SHALL additionally name the same server line SemStreams
tests its own substrate against, so SemSource never runs its governed graph on a server version the
framework has not exercised.

#### Scenario: Version identifies the build

- **WHEN** `semsource version` runs in the compose-built container
- **THEN** it reports the release version/commit, not `dev`

#### Scenario: NATS server line matches the framework

- **WHEN** the Compose NATS service image is reviewed against the pinned SemStreams target
- **THEN** it names the same server line SemStreams uses in its own e2e, tiered, and integration
  harnesses
- **AND** the tag is an exact version, so a server upgrade is an explicit, reviewable edit rather
  than an implicit pull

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

### Requirement: The runtime image can type-check Go sources

The published semsource image SHALL carry the Go toolchain its builder pins, with `GOTOOLCHAIN=local`, and SHALL pass
`GOPROXY`, `GOPRIVATE`, `GONOSUMDB` and `GOMODCACHE` through from the environment. A deployment with no network and
no module cache SHALL still boot and serve hand-resolved edges wherever a package cannot load.

#### Scenario: The toolchain is present

- **WHEN** `go version` runs in the compose-built container
- **THEN** it reports the builder's pinned Go version

#### Scenario: Offline boot

- **GIVEN** the container has no network route and an empty module cache
- **WHEN** a Go module requiring an uncached external dependency is seeded
- **THEN** the source reaches ready, its unloadable packages answer with hand edges and `complete: false`, and the
  log names the failed load once per pass

