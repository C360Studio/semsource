## MODIFIED Requirements

### Requirement: Version changeset query

The system SHALL answer "what changed between two versions of a source", for any two versions of a
project, as a deterministic symbol-level changeset over the retained code, with no model and no graph
mutation. It SHALL classify every symbol as `added`, `removed`, `changed`, `unchanged` or
`indeterminate`. It SHALL serve the query over NATS (`graph.query.versionDiff`), HTTP and the
`code_changes` MCP tool, with a count for each status and a list of all but the `unchanged` symbols.

#### Scenario: A changed symbol is reported with before and after bodies

- **GIVEN** a symbol exists at both `from` and `to` of one project with differing
  verbatim bodies
- **WHEN** a version diff is requested for that `project`, `from`, `to`
- **THEN** the symbol is classified `changed` and (unless bodies are opted out)
  carries both its `from` verbatim body and its `to` verbatim body

#### Scenario: Added and removed symbols are classified by presence

- **WHEN** a symbol is present only in `to`
- **THEN** it is classified `added`; and a symbol present only in `from` is
  classified `removed`

#### Scenario: Identical bodies are unchanged, differing bodies are changed

- **WHEN** a corresponding symbol has equal body hashes across the two versions
- **THEN** it is classified `unchanged`; when the hashes differ it is classified
  `changed`

#### Scenario: An unclassifiable pair is surfaced, never guessed

- **WHEN** a corresponding symbol lacks a body hash on one side, or the two hashes
  come from different (incomparable) predicates
- **THEN** it is classified `indeterminate` and is not reported as `changed` or
  `unchanged`

#### Scenario: A missing version yields an honest empty, not a false diff

- **WHEN** either `from` or `to` resolves to no entities for the project, even after
  the exact reads
- **THEN** the response is empty with a note identifying the missing version, and is
  distinguishable from a genuine "nothing changed" result

#### Scenario: Large diffs are bounded and truncation is surfaced

- **WHEN** the changeset (with bodies) would exceed the configured symbol/byte budget
- **THEN** the response is truncated to the budget, flags itself as truncated, and
  reports how many symbols were dropped — it does not silently omit changes

### Requirement: Renames are not corresponded

Version change detection SHALL correspond symbols by exact version-independent
identity only; it SHALL NOT infer that a `removed` symbol and an `added` symbol are a
rename or move of the same logical symbol.

#### Scenario: A renamed symbol appears as a removal plus an addition

- **WHEN** a symbol is renamed or moved between `from` and `to`
- **THEN** it is reported as one `removed` (the old identity) and one `added` (the new
  identity), not as a single `changed` symbol

#### Scenario: Changed parameter types in Java and C++ are a removal plus an addition

- **GIVEN** a Java or C++ method, whose entity ID includes its parameter types
- **WHEN** its parameter types change between `from` and `to`
- **THEN** it is reported as one `removed` and one `added`; in other languages the method stays
  one symbol and is compared by body

## ADDED Requirements

### Requirement: A version diff compares a symbol only with itself

A version diff SHALL compare two entities only when they have the same project, path, name, type and
package, and the same entity ID apart from its system segment. An ID too long for the longer of the
two system segments SHALL be compared as it would be shortened there. Two symbols of one
version SHALL NOT be merged or be compared with one symbol of the other. The order of the list SHALL
NOT depend on the order of the enumeration.

#### Scenario: Same-named methods of two types in one file are compared separately

- **GIVEN** `A.Get` and `B.Get` in one file at `from` and `to`, and only `A.Get`'s body differs
- **WHEN** a version diff is requested for that `project`, `from`, `to`
- **THEN** `A.Get` is `changed` and the `unchanged` count includes `B.Get`; and when `A.Get` is
  absent at `to` instead, `A.Get` is `removed`

#### Scenario: Same-named methods whose names are altered in the ID are compared separately

- **GIVEN** `__init__` in two Python classes of one file, or `_get` on two Go types of one file,
  whose IDs end in the same hash of the name, and only the first one's body differs
- **WHEN** a version diff is requested
- **THEN** the first is `changed` and the second is `unchanged`

#### Scenario: A deleted method is not matched to another type's method of the same altered name

- **GIVEN** a TypeScript method `$` on `Browser` and on `BrowserContext` in one file, whose IDs end in the same
  hash of the name, and version systems of different lengths
- **WHEN** `BrowserContext`'s `$` exists in one version only and a version diff is requested in either
  direction
- **THEN** it is `removed` or `added`, and `Browser`'s `$` is `unchanged`, in any enumeration order

#### Scenario: An accessor with an altered name is compared when one version shortens its ID

- **GIVEN** an unchanged private Python setter or TypeScript getter, whose whole ID ends in a hash of its
  altered name, and which is shortened in one of the two versions only
- **WHEN** a version diff is requested in either direction
- **THEN** it is `unchanged`, not `removed` and `added`

#### Scenario: A method is compared wherever its type is declared

- **GIVEN** an unchanged method whose type is declared in another file, moves to another file
  between the versions, or has several declarations so that the method has no link to it
- **WHEN** a version diff is requested
- **THEN** the method is `unchanged`

#### Scenario: One symbol whose ID is shortened differently still corresponds

- **GIVEN** a symbol whose ID exceeds the length limit in one version or in both, and versions of
  different lengths
- **WHEN** a version diff is requested
- **THEN** its two entities are compared with each other, not reported as `removed` and `added`

### Requirement: Added and removed entries are confirmed by exact read

Before reporting a symbol `added` or `removed`, the system SHALL read by exact ID the entity its other
side would have, in ascending order of the present entity's ID, and compare one it finds as if it had
been listed. A miss SHALL confirm the entry only when shortening leaves no doubt that the ID read is
the one the symbol would have. The note SHALL count the unconfirmed entries. It SHALL say on every diff that the
listing can omit an entity overwritten while it runs (C360Studio/semengine#821).

#### Scenario: An entity the listing left out is not reported as added or removed

- **GIVEN** a symbol exists at both `from` and `to`, and the listing names only its
  `from` entity
- **WHEN** a version diff is requested for that `project`, `from`, `to`
- **THEN** the symbol is classified by comparing both bodies, as if the listing had
  named both, and it is not counted as `removed`

#### Scenario: A miss confirms unless shortening leaves the other ID uncertain

- **GIVEN** a Go method `Get` on receiver `A` at `from` that moved to receiver `B` in
  the same file at `to`, and the listing leaves out the `to` method
- **WHEN** a version diff is requested for that `project`, `from`, `to`
- **THEN** `A`'s `Get` is reported `removed` and is not counted unconfirmed, and `B`'s
  `Get` is covered only by the listing caveat
- **AND** a symbol is counted unconfirmed when its other ID would exceed the length limit, or when its
  own ID may have been shortened and the other version's system segment is shorter

#### Scenario: A version whose only entity was left out is recovered

- **GIVEN** a version with one symbol whose entity the listing leaves out
- **WHEN** a version diff names that version
- **THEN** the exact read finds the entity and the diff is computed, instead of a
  note saying the version has no entities

#### Scenario: Exact reads stay inside the configured prefix

- **GIVEN** the enumeration prefix names the `from` version's system only
- **WHEN** a version diff is requested
- **THEN** no entity outside that prefix is read or reported

#### Scenario: An omitted true addition is covered by the listing caveat

- **GIVEN** a symbol present only at `to`, whose only entity the listing leaves out
- **WHEN** a version diff is requested for that `project`, `from`, `to`
- **THEN** no exact read is made for it and it adds nothing to the unconfirmed count,
  and the note says the answer may be incomplete because the listing can omit
  entities

#### Scenario: An unconfirmed added or removed entry is named in the note

- **WHEN** a symbol present on one side only cannot be confirmed (shortening
  leaves its other ID uncertain, the read fails, or the budget is spent)
- **THEN** it stays `added` or `removed`, and the note gives the number of
  unconfirmed entries and says the diff may be incomplete
