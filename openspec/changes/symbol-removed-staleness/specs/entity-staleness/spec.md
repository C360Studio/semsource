# Delta: entity-staleness

## ADDED Requirements

### Requirement: A symbol removed from a file that still exists goes stale

The staleness pass SHALL judge a code entity with a `code.structure.belongs` parent and a present path by
containment. It is live when its parent is in the pass, lists it in `code.structure.contains`, and is a file or
itself live; then any marker but `source_removed` clears. It is removed, marked `symbol_removed`, when its parent is
in the pass and is itself removed, or was written after it and does not list it. Otherwise the pass leaves it as
it is.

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

#### Scenario: A symbol written after its file's last write is not marked

- **GIVEN** a new function whose entity was applied before its file's new `contains` set
- **WHEN** the pass runs between the two writes
- **THEN** the function is neither marked nor cleared

#### Scenario: A symbol whose file is not in the pass is left as it is

- **GIVEN** a marked and an unmarked symbol whose file entity the pass's listing left out
- **WHEN** the pass completes
- **THEN** neither symbol's marker changes

#### Scenario: A symbol in a deleted file keeps the path reason

- **WHEN** a file whose symbols are indexed is deleted and the pass completes
- **THEN** its symbols carry the path rule's reason, not `symbol_removed`
