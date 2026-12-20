## MODIFIED Requirements

### Requirement: A lifecycle request is accepted and queued, not run inside the request

The staleness service SHALL validate a lifecycle request synchronously, refuse an invalid one, and queue a valid one, replying accepted without waiting for its pass. A request with neither an absent set nor deleted paths SHALL merge into an identical waiting one; one naming deleted paths only into the newest waiting one, if that also names some and differs only in them. Passes SHALL run in arrival order, and SHALL share a listing only if it began after every request it serves was accepted.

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

- **WHEN** requests for several repositories are waiting when a pass starts its listing
- **THEN** that one listing serves them all, in arrival order
- **AND** each repository gets the marks and clears its own listing would have given

#### Scenario: A request accepted after the listing began

- **WHEN** a request is accepted, or merges into a waiting one, after a pass started its listing
- **THEN** that request's pass makes a new listing

#### Scenario: A later pass sees an earlier pass's markers

- **WHEN** two waiting requests over one scope share a listing and the first marks an entity
- **THEN** the second judges that entity as marked

#### Scenario: A pass that fails shares nothing

- **WHEN** a pass fails after making or using a listing
- **THEN** its re-run, and the next request's pass, make a new listing
