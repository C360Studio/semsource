## ADDED Requirements

### Requirement: A lifecycle request is accepted and queued, not run inside the request

The staleness service SHALL validate a lifecycle request synchronously and SHALL reply with an error to a request it refuses. It SHALL queue a valid request, reply that it was accepted without waiting for the pass, run queued passes on its own run context with no limit other than that context, and merge a new request identical to one still waiting when the request carries no absent set. A request with an absent set SHALL NOT merge, because its absent set is the source's state when it was sent.

#### Scenario: A long pass does not hold the request

- **WHEN** a source sends a valid lifecycle request and the pass takes longer than the request timeout
- **THEN** the source receives an accepted reply before the pass finishes
- **AND** the pass runs to completion and converges the markers

#### Scenario: An invalid request is still refused

- **WHEN** a lifecycle request has no reason, names another org, or carries reason `source_removed`
- **THEN** the reply is an error and no pass is queued

#### Scenario: Identical waiting requests merge

- **WHEN** a request without an absent set arrives that is identical to one still waiting in the queue
- **THEN** it is answered as accepted and no second pass runs for it

#### Scenario: Requests with an absent set keep their order

- **WHEN** a request with an absent set arrives that is identical to one still waiting, and a different request was queued between them
- **THEN** both are queued and every request runs in the order it arrived

### Requirement: Stop ends a running staleness pass

Stopping the staleness service SHALL cancel the pass that is running and discard the queued requests, and SHALL return within its stop context.

#### Scenario: Stop during a long pass

- **WHEN** the service is stopped while a pass is running
- **THEN** the pass ends on cancellation and Stop returns before its context ends
