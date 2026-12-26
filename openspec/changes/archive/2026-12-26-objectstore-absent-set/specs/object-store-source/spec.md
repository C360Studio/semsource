## ADDED Requirements

### Requirement: Every retraction names every object the source knows is gone

An object-store source SHALL name, in each staleness request, every owned document the bucket no longer holds,
including those removed before the service last started. It SHALL NOT send a request before it has read its own
documents from the graph at start-up. A refused or unanswered request SHALL be sent again with the current set, and
at most one request SHALL be in flight.

#### Scenario: A second deletion keeps the first one marked

- **GIVEN** an object-store source watching a bucket whose objects `a` and `b` are ingested
- **WHEN** `a` is deleted, a poll observes it, and a later poll observes `b` deleted
- **THEN** the request the second poll causes names both `a` and `b`
- **AND** both documents end marked stale

#### Scenario: A burst of deletions loses no retraction

- **GIVEN** a source whose request is waiting behind a long staleness pass
- **WHEN** more than 256 objects are deleted and one poll observes them
- **THEN** that poll causes one request naming every deleted object, and the source has at most one request in flight

#### Scenario: A refused request is sent again

- **WHEN** the staleness service refuses or fails to answer a request
- **THEN** the source sends the current set again after one poll interval, with no new deletion needed, whether or not
  watching is enabled

#### Scenario: Markers survive a restart

- **GIVEN** a document marked stale because its object was deleted, and another object deleted while the service was
  stopped
- **WHEN** the service starts, completes its first listing and reads its own documents from the graph
- **THEN** its first request names both objects, and every later request keeps naming them while they stay gone

#### Scenario: No request before the start-up read

- **WHEN** the graph does not answer the start-up listing of the source's documents, or answers it truncated
- **THEN** the source sends no staleness request, and tries the read again one poll interval later

#### Scenario: A reappeared object leaves the set

- **WHEN** an object in the gone set is listed again and ingested
- **THEN** the source sends a request that does not name it, with no further poll or restart, so its ordinary
  staleness marker clears
- **AND** when it was the only gone object, that request carries an empty, non-nil absent set
