## ADDED Requirements

### Requirement: A git watch closes its channel when its context ends

Once the context passed to the git handler's `Watch` or `WatchSeeded` is cancelled, its poll loop SHALL start no
further poll and SHALL close its change channel once any poll in progress has stopped. An event handed to the
channel before it closed MAY still be read.

#### Scenario: A cancelled watch closes its channel

- **GIVEN** a running watch on a git source, started through `Watch` or `WatchSeeded`
- **WHEN** its context is cancelled
- **THEN** its change channel closes
