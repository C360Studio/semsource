## MODIFIED Requirements

### Requirement: Version changeset query

The system SHALL answer "what changed between two versions of a source" as a
symbol-level changeset, computed deterministically over the retained versioned-code
subgraphs with no model and no mutation of the graph.

Given a `project` and two version identifiers `from` and `to`, the system SHALL
correspond symbols across the two versions using version-independent identity
(`org, project, path, name, type, package`), compare each corresponding pair's
verbatim-body content hash, and classify every symbol as one of: `added` (present
only in `to`), `removed` (present only in `from`), `changed` (present in both with
differing body hashes), `unchanged` (present in both with equal body hashes), or
`indeterminate` (present in both but a body hash is absent or the two hashes come
from incomparable encodings). Correspondence SHALL be computed directly between the
two named versions, so any pair is supported, including non-adjacent versions.

The query SHALL be exposed over NATS request/reply (`graph.query.versionDiff`) and
HTTP, and as an MCP tool (`code_changes`). The result SHALL carry per-status counts;
by default it SHALL list the added/removed/changed/indeterminate symbols and omit the
(bulk) unchanged symbols, which remain reflected in the counts.

The entity listing the query enumerates can leave out an entity that is overwritten
while the listing runs (C360Studio/semengine#821). Before reporting a symbol as
`added` or `removed`, including when one version listed no entities, the system SHALL
read by exact ID the ID its other side would carry, in ascending order of the present
entity's ID, and an entity found there SHALL be corresponded and classified as if the
listing had named it. An ID outside the configured enumeration prefix SHALL NOT be
read; the entry is absent by configuration. A miss SHALL confirm the
entry only when its correspondence key determines that ID; otherwise, or when the read
fails or the read budget is spent, the entry SHALL stay `added` or `removed` and the
note SHALL say how many entries are unconfirmed and that the diff may be incomplete.
While the listing can omit an overwritten entity, every diff computed from it SHALL
carry a note saying the answer may be incomplete because the enumeration can omit an
entity overwritten while it runs.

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

#### Scenario: An entity the listing left out is not reported as added or removed

- **GIVEN** a symbol exists at both `from` and `to`, and the listing names only its
  `from` entity
- **WHEN** a version diff is requested for that `project`, `from`, `to`
- **THEN** the symbol is classified by comparing both bodies, as if the listing had
  named both, and it is not counted as `removed`

#### Scenario: A miss confirms only where the key determines the ID

- **GIVEN** a Go method `Get` on receiver `A` at `from` that moved to receiver `B` in
  the same file at `to`, and the listing leaves out the `to` method
- **WHEN** a version diff is requested for that `project`, `from`, `to`
- **THEN** `Get` is reported `removed` and counted unconfirmed in the note, because
  the receiver is in the ID but not in the correspondence key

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

- **WHEN** a symbol present on one side only cannot be confirmed (its key does not
  determine the other-side ID, the read fails, or the budget is spent)
- **THEN** it stays `added` or `removed`, and the note gives the number of
  unconfirmed entries and says the diff may be incomplete
