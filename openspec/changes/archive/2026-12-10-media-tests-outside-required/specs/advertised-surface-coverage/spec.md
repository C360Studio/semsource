# Delta: advertised-surface-coverage

## MODIFIED Requirements

### Requirement: The integration proof chain runs in CI

CI SHALL execute the integration-tagged test suites covering MCP answers, the fusion pipeline,
versionDiff, and readiness gating on every PR and main push (with a NATS service available),
within a documented runtime budget. Tests that drive real media tools (`ffmpeg`, `ffprobe`) SHALL
run in a separate job that is not part of the required check. The required jobs SHALL skip them
whether or not the runner provides the tools, and the media job SHALL fail, not skip, when a tool
is missing.

#### Scenario: Integration regression fails PR CI

- **WHEN** an integration-tagged critical-path test breaks
- **THEN** PR CI fails

#### Scenario: A real-media test does not gate a PR

- **GIVEN** a required job on a runner whose `PATH` holds `ffmpeg` and `ffprobe`
- **WHEN** the job reaches a test that drives those tools
- **THEN** the test is skipped, and the required check does not depend on the tools

#### Scenario: The media job cannot pass by skipping

- **GIVEN** the media job on a runner where `ffmpeg` or `ffprobe` is missing
- **WHEN** a test that drives those tools runs
- **THEN** the test fails
