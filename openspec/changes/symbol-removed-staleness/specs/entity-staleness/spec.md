# Delta: entity-staleness

## ADDED Requirements

### Requirement: A symbol removed from a file that still exists goes stale

For a symbol in a present file (a code entity, not a file, folder or repo, with `code.structure.belongs`), the
staleness pass SHALL follow its declared parents in the pass to the file. A complete chain of
parents listing their child in `code.structure.contains` makes it live, clearing any marker but `source_removed`.
A present parent omitting its declared child SHALL mark that child and its descendants `symbol_removed`. A parent
not in the pass, or a cycle, alone SHALL change nothing.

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

#### Scenario: A symbol in a deleted file keeps the path reason

- **WHEN** a file whose symbols are indexed is deleted and the pass completes
- **THEN** its symbols carry the path rule's reason, not `symbol_removed`
