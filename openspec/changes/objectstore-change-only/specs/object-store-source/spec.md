## RENAMED Requirements

- FROM: `### Requirement: Every retraction names every object the source knows is gone`
- TO: `### Requirement: A retraction names each change the graph has not yet shown`

## MODIFIED Requirements

### Requirement: A retraction names each change the graph has not yet shown

An object-store source SHALL send change-only staleness requests naming the owned documents gone, or come back,
whose markers the graph has not yet been seen to agree with, changes made while stopped included, at most 2,000 keys
each. It SHALL read its own documents from the graph before its first request, which it sends even when empty; later
it SHALL send none with nothing to name, resend a refused or unanswered request, and keep one in flight.

#### Scenario: A second deletion keeps the first one marked

- **GIVEN** an object-store source watching a bucket whose objects `a` and `b` are ingested, and `a`'s deletion
  already marked stale in the graph
- **WHEN** a later poll observes `b` deleted
- **THEN** the request that poll causes names `b` and not `a`
- **AND** both documents end marked stale

#### Scenario: A burst of deletions loses no retraction

- **GIVEN** a source with no earlier unconfirmed change, whose request is waiting behind a long staleness pass
- **WHEN** between 257 and 2,000 objects are deleted and one poll observes them
- **THEN** that poll causes one request naming every deleted object, and the source has at most one request in flight

#### Scenario: A bulk deletion is sent in parts

- **WHEN** one poll observes 5,000 objects deleted
- **THEN** the first request names 2,000 of them, and once the graph shows those marked the next names the next 2,000,
  until all 5,000 documents are marked

#### Scenario: A refused request is sent again

- **WHEN** the staleness service refuses or fails to answer a request
- **THEN** the source sends the current sets again after one poll interval, with no new deletion needed, whether or
  not watching is enabled

#### Scenario: Markers survive a restart

- **GIVEN** a document marked stale because its object was deleted, and another object deleted while the service was
  stopped
- **WHEN** the service starts, completes its first listing and reads its own documents from the graph
- **THEN** its first request names only the object deleted while it was stopped, and the earlier marker stays

#### Scenario: No request before the start-up read

- **WHEN** the graph does not answer the start-up listing of the source's documents, or answers it truncated
- **THEN** the source sends no staleness request, and tries the read again one poll interval later

#### Scenario: A reappeared object leaves the set

- **WHEN** a gone object is listed again and ingested, or the start-up listing shows an object whose document carries
  a staleness marker
- **THEN** the source sends a request naming it present, with no further poll or restart, so its ordinary staleness
  marker clears

#### Scenario: A busy bucket keeps marking

- **GIVEN** a bucket whose more than 10,000 deleted objects' documents are all marked stale
- **WHEN** one more object is deleted
- **THEN** the request names only that object, and its document is marked stale

### Requirement: A retraction is sent again until the graph shows it

After the staleness service accepts an object-store source's request, the source SHALL check its own documents in
the graph. It SHALL stop naming a gone key once that key's document is marked or absent, and a returned key once its
document is unmarked or absent, and SHALL send the keys still unconfirmed again. It SHALL stop checking once no key is
left to name, and SHALL wait at least one poll interval between checks; a change SHALL NOT postpone a pending check.

#### Scenario: A pass that missed the document is followed by another request

- **GIVEN** an accepted request naming deleted object `a`, whose staleness pass did not mark `a`'s document
- **WHEN** no other object changes and one poll interval passes
- **THEN** the source sends a request naming `a` again, without a new deletion or a restart

#### Scenario: A confirmed key is not named again

- **GIVEN** an accepted request naming deleted objects `a` and `b`, whose pass marked only `a`'s document
- **WHEN** the next check runs
- **THEN** the source sends a request naming `b` and not `a`

#### Scenario: Checking stops once the graph agrees

- **WHEN** every named gone key's document carries a staleness marker or has no document in the graph, and every
  named returned key's document carries none
- **THEN** the source sends no further request and lists its documents no more until a key changes

#### Scenario: A busy bucket's changes do not postpone the check

- **GIVEN** 5,000 deleted objects whose first 2,000 are named in an accepted request
- **WHEN** another object is deleted before each check is due, and each pass marks the documents it names
- **THEN** each check still runs when due and the next request names keys not yet named, until all 5,000 are marked

#### Scenario: Checks back off

- **WHEN** the document stays unmarked across checks
- **THEN** the wait between checks doubles from one poll interval up to sixteen, and at most one request is in flight
