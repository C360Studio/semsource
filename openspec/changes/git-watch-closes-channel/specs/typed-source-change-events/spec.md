## ADDED Requirements

### Requirement: A git watch closes its channel when its context ends

When the context passed to the git handler's `Watch` or `WatchSeeded` is cancelled, the poll loop SHALL exit and
close its change channel. Events buffered before closure MAY still be read.

#### Scenario: A cancelled watch closes its channel

- **GIVEN** a running watch on a git source, started through `Watch` or `WatchSeeded`
- **WHEN** its context is cancelled
- **THEN** its change channel closes
