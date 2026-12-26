# object-store-source Specification

## Purpose
Ingesting document artifacts that live in an S3-compatible object store rather than on a local
filesystem — connection and addressing compatibility across Garage/MinIO/AWS, prefix-scoped
enumeration, ETag-based change detection without a filesystem watcher, and the loud-skip contract
for objects the document pipeline cannot parse.
## Requirements
### Requirement: An object-store source connects to S3-compatible endpoints, not only AWS

An object-store source SHALL accept an explicit endpoint URL and addressing style so that
self-hosted S3-compatible stores are first-class targets rather than a deviation. Path-style
addressing MUST be selectable, and a region value MUST be accepted and forwarded even when the
target store does not implement regions. Connecting to AWS S3 MUST NOT require a different source
type or a separate code path.

#### Scenario: A self-hosted Garage endpoint

- **WHEN** a source is configured with a Garage endpoint URL, path-style addressing, and a region
  value the store ignores
- **THEN** objects under the configured bucket and prefix are enumerated and ingested
- **AND** no AWS-specific endpoint construction is applied to the request

#### Scenario: AWS S3 with the same source type

- **WHEN** the same source type is configured against AWS S3 without an explicit endpoint
- **THEN** the default AWS endpoint and virtual-hosted addressing are used
- **AND** ingestion behavior is otherwise identical to the self-hosted case

#### Scenario: The store is unreachable at startup

- **WHEN** the configured endpoint cannot be reached while the service starts
- **THEN** the failure is reported through the source's status surface with the endpoint and cause
- **AND** the service's other surfaces still become reachable

### Requirement: Enumeration is prefix-scoped and complete

An object-store source SHALL enumerate objects under a configured bucket and optional key prefix,
and MUST consume the store's full paginated listing before treating an enumeration pass as complete.
A partial listing MUST NOT be presented as a complete one.

#### Scenario: A prefix with more objects than one listing page

- **WHEN** the configured prefix contains more objects than the store returns in a single response
- **THEN** every object under the prefix is enumerated across continuation pages
- **AND** the pass is reported complete only after the final page

#### Scenario: Objects outside the prefix

- **WHEN** the bucket contains objects that do not match the configured prefix
- **THEN** they are not enumerated and not ingested

#### Scenario: Enumeration fails partway

- **WHEN** a listing request fails after some pages have been consumed
- **THEN** the pass is reported as failed, not complete
- **AND** the partial result is not used to draw conclusions about which objects exist

### Requirement: Change detection uses object metadata, and unchanged objects are not re-ingested

An object-store source SHALL detect changes by comparing object metadata (ETag, falling back to
size and last-modified where a store's ETag is not content-derived) between enumeration passes. An
object whose metadata is unchanged MUST NOT be re-fetched or re-published. A changed object MUST
re-ingest under the SAME entity identity, updating content in place rather than minting a sibling
entity.

#### Scenario: An unchanged object across two passes

- **WHEN** two consecutive enumeration passes observe the same object with identical metadata
- **THEN** the object body is not re-fetched
- **AND** no entity state is republished for it

#### Scenario: An object is replaced at the same key

- **WHEN** an object at a previously ingested key is replaced with different content
- **THEN** it re-ingests under the identical entity ID
- **AND** its content hash triple reflects the new content

#### Scenario: A new object appears under the prefix

- **WHEN** an object is added under the configured prefix between passes
- **THEN** it is ingested on the next pass without requiring a service restart

### Requirement: Objects the document pipeline cannot parse are skipped loudly

An object whose content type or extension is not supported by the document pipeline MUST NOT be
ingested as an empty or partial document. It SHALL be counted and reported on the source's status
surface as skipped, with the reason, so an operator can tell the difference between "no such
document" and "that document was never parsed".

#### Scenario: An unsupported artifact format

- **WHEN** the prefix contains an object in a format the document pipeline does not support
- **THEN** no document entity is produced for it
- **AND** the source's status reports it among its skipped objects with a reason

#### Scenario: A zero-byte object

- **WHEN** an enumerated object has no content
- **THEN** it is skipped and reported rather than published as a document with an empty body

### Requirement: An object-store source never writes to the bucket

An object-store source SHALL treat the configured bucket as read-only. No ingest, watch, retraction,
or status path may create, overwrite, or delete an object, regardless of what the underlying storage
interface makes available.

#### Scenario: A full ingest and retraction cycle

- **WHEN** a source ingests a prefix, observes changes, and retracts entities for removed objects
- **THEN** no write, copy, or delete request is issued against the bucket

### Requirement: Per-source status is reported on the shared contract

An object-store source SHALL report its status through the same per-source report every other source
uses, including its readiness, backpressure, and skipped-object counts, so operator and agent
surfaces need no source-specific handling.

#### Scenario: Status is legible beside other sources

- **WHEN** an operator reads the status surface with an object-store source configured
- **THEN** its entry carries the same fields as every other configured source
- **AND** its skipped-object count is visible without a source-specific query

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

