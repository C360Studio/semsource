# Delta: entity-staleness

## ADDED Requirements

### Requirement: A symbol removed from a file that still exists goes stale

For a symbol (a code entity, not a file, folder or repo, with `code.structure.belongs`) in a present file, the
staleness pass SHALL follow its declared parents in the pass to the file. A parent omitting its declared child
SHALL set the child's and its descendants' reason to `symbol_removed`, replacing a filesystem reason. A complete
reciprocal `code.structure.contains` chain clears any marker but `source_removed`. A missing parent or a cycle
alone SHALL change nothing.

#### Scenario: A method deleted from a file that still exists is marked

- **GIVEN** a watched Go file `q.go` with functions `A` and `B`, both indexed
- **WHEN** `B` is deleted from `q.go`, the file is reindexed and the staleness pass completes
- **THEN** `B` carries `entity.lifecycle.stale` with reason `symbol_removed` and `A` carries no marker

#### Scenario: The members of a removed class go with it

- **GIVEN** an indexed Java file whose class `A` has a method `m`
- **WHEN** class `A` is deleted from the file, the file is reindexed and the pass completes
- **THEN** `A` and `m` both carry `symbol_removed`

#### Scenario: A symbol that comes back is cleared

- **GIVEN** a function marked `symbol_removed`
- **WHEN** it is restored to its file, the file is reindexed and the pass completes
- **THEN** it carries no marker

#### Scenario: A removed class's method is marked after the class's own marker write

- **GIVEN** class `A` with method `m` deleted from a Java file that still exists, the file reindexed, and a first
  pass that saw the file and `A` but not `m` and marked `A`
- **WHEN** a later pass sees the file, `A` and `m`
- **THEN** `m` carries `symbol_removed` and `A` keeps it, on that pass and every later one

#### Scenario: A partly applied edit converges on the next pass

- **GIVEN** a new function whose entity was applied before its file's new `contains` set, and a pass between the
  two writes that marked it `symbol_removed`
- **WHEN** the next pass runs after both writes
- **THEN** the function carries no marker

#### Scenario: A file keeps the path rule

- **GIVEN** an indexed file entity whose `belongs` names a folder that does not list it
- **WHEN** the pass completes and the file exists
- **THEN** the file carries no marker

#### Scenario: A symbol whose file is not in the pass is left as it is

- **GIVEN** a marked and an unmarked symbol whose file entity the pass's listing left out
- **WHEN** the pass completes
- **THEN** neither symbol's marker changes

#### Scenario: The reason follows the file through delete, recreate and delete

- **GIVEN** a watched `q.go` with `Run` and `Other`
- **WHEN** `q.go` is deleted and the pass completes, then recreated with only `Other` and reindexed and the pass
  completes, then deleted again and the pass completes
- **THEN** `Run` carries `file_deleted` (the watch-delete trigger), then `symbol_removed`, then `file_deleted`,
  and an exact lookup of `Run` hits, misses, then hits

#### Scenario: A deletion the sweep finds gives the sweep's reason

- **GIVEN** `q.go` with `Run` and `Other`, deleted while no watch event is seen
- **WHEN** the sweep's pass finds it missing, `q.go` is recreated with only `Other`, and the sweep later finds it
  missing again
- **THEN** `Run` carries `path_missing`, then `symbol_removed`, then `path_missing`

#### Scenario: A watched edit converges without periodic indexing

- **GIVEN** a watched root with `index_interval` empty and `q.go` holding `A` and `B`
- **WHEN** `B` is deleted from `q.go` through the watcher, and later restored
- **THEN** `B` carries `symbol_removed` and then no marker, with no other pass requested

#### Scenario: A symbol in a deleted file keeps the path reason

- **WHEN** a file whose symbols are indexed is deleted and the pass completes
- **THEN** its symbols carry the path rule's reason, not `symbol_removed`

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
