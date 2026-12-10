# Delta: entity-staleness

## ADDED Requirements

### Requirement: A links-only lifecycle request links without judging

A `links_only` request SHALL carry only an org; a reason or any scope refuses it. Its pass SHALL make no marker
decision and SHALL run the doc linker. Accepted links-only requests SHALL share one retry: a failed pass SHALL run
again 30 seconds later without holding the run gate, a success SHALL cover every request accepted before its
dequeue, and retrying SHALL stop 30 minutes after the newest uncovered request.

#### Scenario: A links-only pass leaves markers alone

- **GIVEN** an owner whose file is missing on disk, an entity marked `path_missing`, and a passage mentioning a live
  function
- **WHEN** a links-only request runs
- **THEN** no marker is added or cleared, and the passage links to that function

#### Scenario: A links-only request with scope or a reason is refused

- **WHEN** a links-only request carries a reason, systems, a root path, an absent set, an owner or deleted paths
- **THEN** the reply is an error and no pass is queued

#### Scenario: A links-only pass waits for the index

- **GIVEN** the graph index is behind the revision the linker asks for, and catches up before 30 minutes have passed
  since the oldest request no success has covered was accepted
- **WHEN** a links-only pass fails for that reason alone, within that index-lag grace period
- **THEN** no WARN is logged, it runs again 30 seconds later without holding the run gate, and the passage links once
  the index has caught up

#### Scenario: A transient failure warns at once and still links

- **GIVEN** a links-only request is accepted
- **WHEN** its pass fails once on a lookup error, and the lookup works again within 30 minutes of the request
- **THEN** the service logs a WARN and its health is degraded at that failure, the pass runs again 30 seconds later,
  the passage links to its target, and health is running again

#### Scenario: A success covers requests accepted before its dequeue

- **GIVEN** request A is accepted and its pass has been taken from the queue
- **WHEN** request B is accepted while that pass runs, and the pass succeeds
- **THEN** A runs no further pass, also when unrelated entities are written afterwards, and B stays owed from its own
  arrival: a further pass runs for it and links its passage

#### Scenario: Index lag at the oldest request's 30 minutes is visible

- **WHEN** links-only passes still fail on an index behind 30 minutes after the oldest request no success has
  covered was accepted, while its work is queued, waits for the run gate or runs
- **THEN** At the oldest deadline the service enters the shared failing condition, logging a WARN on transition. A
  later successful lifecycle pass, ordinary or links-only, clears that condition. Only a successful links-only pass
  applies the dequeue cutoff to outstanding requests.

#### Scenario: A younger request keeps its own 30 minutes

- **GIVEN** request A fails on index lag and request B is accepted one second before A's 30 minutes pass
- **WHEN** A's 30 minutes pass and the index catches up 20 minutes later
- **THEN** the WARN and degraded health come at A's 30 minutes, a later request does not postpone them, and the next
  pass links B's passage and health is running again

#### Scenario: Retrying stops 30 minutes after the newest request

- **WHEN** links-only passes still fail 30 minutes after the newest uncovered request was accepted
- **THEN** no further links-only pass runs until another request is accepted, health stays degraded, and no further
  WARN is logged while it does

#### Scenario: A retry meeting a full queue tries again

- **WHEN** a links-only retry finds the lifecycle queue full
- **THEN** it is tried again 30 seconds later, nothing is reported for that alone, and the time retrying stops is
  unchanged

#### Scenario: Stop joins a waiting retry

- **WHEN** the service is stopped while a links-only request waits to run again
- **THEN** Stop returns only after the retry clock and the worker have ended, and no further pass runs and nothing
  is reported afterwards

#### Scenario: Ordinary lifecycle requests are unchanged

- **WHEN** a lifecycle request without `links_only` fails
- **THEN** it keeps its three attempts, then logs a WARN and degrades health until a pass succeeds, and the links-only
  retry never runs it again
