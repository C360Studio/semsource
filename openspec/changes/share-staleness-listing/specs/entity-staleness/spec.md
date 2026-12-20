## MODIFIED Requirements

### Requirement: A lifecycle request is accepted and queued, not run inside the request

The staleness service SHALL validate a lifecycle request synchronously, reply with an error to one it refuses, and queue a valid one, replying accepted without waiting for its pass, which runs on its own run context. A request with neither an absent set nor deleted paths SHALL merge into an identical waiting one. A request naming deleted paths SHALL merge only into the newest waiting request, if it also names deleted paths and differs only in them. Every other request runs in arrival order.

#### Scenario: A long pass does not hold the request

- **WHEN** a source sends a valid lifecycle request and the pass takes longer than the request timeout
- **THEN** the source receives an accepted reply before the pass finishes
- **AND** the pass runs to completion and converges the markers

#### Scenario: An invalid request is still refused

- **WHEN** a lifecycle request has no reason, names another org, or carries reason `source_removed`
- **THEN** the reply is an error and no pass is queued

#### Scenario: Identical waiting requests merge

- **WHEN** a request with neither an absent set nor deleted paths arrives that is identical to one still waiting in
  the queue
- **THEN** it is answered as accepted and no second pass runs for it

#### Scenario: Requests with an absent set keep their order

- **WHEN** a request with an absent set arrives that is identical to one still waiting, and a different request was
  queued between them
- **THEN** both are queued and every request runs in the order it arrived

#### Scenario: Adjacent deletes coalesce

- **WHEN** watch deletes naming `a.go` and then `b.go` arrive for one root with no other request between them
- **THEN** one pass runs, naming both

#### Scenario: A repeated delete stays behind a snapshot

- **WHEN** a delete naming `q.go`, then an absent-set request of the same scope taken while `q.go` existed, then
  the same delete naming `q.go` arrive
- **THEN** three passes run in that order, and `q.go`'s entities end with `file_deleted`

#### Scenario: Waiting requests share a listing

- **WHEN** requests for several repositories are waiting when a pass starts its listing, and the passes succeed
- **THEN** that one listing serves them all, in arrival order
- **AND** each repository gets the marks, clears and document links its own listing would have given

#### Scenario: A request accepted after the listing began

- **WHEN** a request is accepted, or merges into a waiting one, after a pass started its listing
- **THEN** that listing does not serve it
- **AND** it is served by a listing begun later, which other requests waiting by then may share

#### Scenario: A later pass sees an earlier pass's writes

- **WHEN** two waiting requests share a listing, the first pass links a passage to a function, and the second marks that
  function stale
- **THEN** the link is removed
- **AND** a marker the first pass wrote or cleared, with its reason, is what the second pass judges

#### Scenario: A failure is never shared

- **WHEN** a listing fails, or a pass fails after using one
- **THEN** the pass's re-run, and the next request's pass, make a new listing

#### Scenario: A links-only pass keeps its own listing

- **WHEN** a links-only request runs between requests that share a listing
- **THEN** it makes its own listing, and the requests after it are not served by one begun before it
