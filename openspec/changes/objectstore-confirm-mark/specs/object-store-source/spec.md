## ADDED Requirements

### Requirement: A retraction is sent again until the graph shows it

After the staleness service accepts an object-store source's request, the source SHALL check its own documents in
the graph, and SHALL send the current gone set again while any gone key's document lacks a staleness marker. It
SHALL stop checking once every gone key's document is marked or absent, and SHALL wait at least one poll interval
between checks.

#### Scenario: A pass that missed the document is followed by another request

- **GIVEN** an accepted request naming deleted object `a`, whose staleness pass did not mark `a`'s document
- **WHEN** no other object changes and one poll interval passes
- **THEN** the source sends a request naming `a` again, without a new deletion or a restart

#### Scenario: Checking stops once the graph agrees

- **WHEN** every gone key's document carries a staleness marker, or has no document in the graph
- **THEN** the source sends no further request and lists its documents no more until the gone set changes

#### Scenario: Checks back off

- **WHEN** the document stays unmarked across checks
- **THEN** the wait between checks doubles from one poll interval up to sixteen, and at most one request is in flight
