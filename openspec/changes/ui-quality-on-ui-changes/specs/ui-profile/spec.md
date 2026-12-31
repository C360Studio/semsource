## MODIFIED Requirements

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
