## ADDED Requirements

### Requirement: The runtime image can type-check Go sources

The published semsource image SHALL carry the Go toolchain its builder pins, with `GOTOOLCHAIN=local`, and SHALL pass
`GOPROXY`, `GOPRIVATE`, `GONOSUMDB` and `GOMODCACHE` through from the environment. A deployment with no network and
no module cache SHALL still boot and serve the hand-resolved edges.

#### Scenario: The toolchain is present

- **WHEN** `go version` runs in the compose-built container
- **THEN** it reports the builder's pinned Go version

#### Scenario: Offline boot

- **GIVEN** the container has no network route and an empty module cache
- **WHEN** a Go source is seeded
- **THEN** the source reaches ready with today's edges and the log names the failed load once per pass
