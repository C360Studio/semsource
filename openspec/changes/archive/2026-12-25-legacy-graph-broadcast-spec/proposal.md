# The ingest stream requirement names its subject and the legacy broadcasts an upgrade leaves

Approved-by:

Track: quick (rewords one existing `entity-publish-integrity` Requirement and one of its scenarios; no new
Requirement, no code, one capability).

## Why

The Requirement *The ingest transport stream captures only what graph-ingest consumes* (PR #780, #468) says an
unconsumed message on the stream is always an entity graph-ingest has not applied. After an upgrade from a release
before #780, the `graph.ingest.batch`, `.manifest`, `.status` and `.predicates` broadcasts the stream already held stay
in it: narrowing the subjects does not remove them and graph-ingest never reads them, so they remain until the
stream's one-hour age bound (`cmd/semsource/run.go:1018`) expires them. An operator following the spec would count
them as lost entities. `cmd/semsource/graph_stream_integration_test.go:153-162` already asserts this migration: zero
entity messages, the broadcasts still held.

## What Changes

- The Requirement limits the claim to `graph.ingest.entity` messages and says legacy broadcasts captured before the
  narrowing may remain until the age bound expires them.
- The narrowing scenario gains the AND line the integration test already checks.

## Non-goals

Purging legacy broadcasts at start; any code or test change.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Correct the spec, do not purge.** Legacy broadcasts stay in the stream for up to an hour after the upgrade, and
  the spec says so, instead of SemSource deleting them at start. Nothing changes for a running deployment; an operator
  who counts all stream messages in that hour sees the broadcasts as well as the entities.
