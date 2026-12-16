# version-change-detection Specification

## Purpose
Version change detection answers "what changed between two versions of a source"
as a deterministic, symbol-level changeset over the retained versioned-source
subgraphs (ADR-0008 row 69, tier-0, no model). The query
(`graph.query.versionDiff` over NATS/HTTP, and the `code_changes` MCP tool) is
served by the `supersession` component, which reuses its versioned-entity
correspondence to classify each symbol added / removed / changed / unchanged /
indeterminate with verbatim before/after bodies. It is a read over already-retained
data — no deletion, no model. It does not correspond renames/moves and does not
model commit-level changesets (both deferred).
## Requirements
### Requirement: Version changeset query

The system SHALL answer "what changed between two versions of a source" as a symbol-level changeset,
computed deterministically over the retained versioned-code subgraphs with no model and no graph
mutation. It SHALL correspond the two named versions directly, so any pair is supported, including
non-adjacent versions. It SHALL compare each corresponding pair's verbatim-body content hash and
classify every symbol as `added`, `removed`, `changed`, `unchanged` or `indeterminate` (scenarios).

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

#### Scenario: Two versions that are not adjacent are compared directly

- **GIVEN** a project retained at `v1`, `v2` and `v3`
- **WHEN** a version diff is requested from `v1` to `v3`
- **THEN** each symbol's `v1` and `v3` bodies are compared, and `v2` plays no part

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

#### Scenario: A changed parameter discriminator in Java and C++ is a removal plus an addition

- **GIVEN** a Java or C++ method, whose entity ID ends in a discriminator computed from its parameters
- **WHEN** that stored discriminator differs between `from` and `to`, as when Java `get(int)` becomes
  `get(long)` or a C++ parameter is renamed
- **THEN** it is reported as one `removed` and one `added`

#### Scenario: An unchanged parameter discriminator keeps the pair

- **GIVEN** a Java method `m(List<String> v)` at `from` that is `m(List<Integer> v)` at `to`, whose
  discriminator leaves generic arguments out and is therefore equal
- **WHEN** a version diff is requested and the rest of its identity is the same
- **THEN** it stays one symbol, compared by body

### Requirement: Version diff distinguishes storage failure from absence

`code_changes`/versionDiff body hydration SHALL report storage/resolve failures distinctly from
"no body exists for this entity", so a consumer can tell an incomplete answer from a complete one.

#### Scenario: Objectstore failure is visible

- **WHEN** body hydration fails for a changed symbol due to a storage error
- **THEN** the response marks that symbol's body as unavailable-due-to-error, not as empty

### Requirement: Version diff is provably reachable

An automated end-to-end proof SHALL ingest two versions of a fixture project through a real
registration surface and assert a correct `code_changes` answer through MCP, so the feature's
reachability cannot silently regress again.

#### Scenario: Two-version fixture answers correctly

- **WHEN** the fixture's two versions are ingested and `code_changes` is called for the pair
- **THEN** added/removed/changed/unchanged counts match the fixture's known diff

### Requirement: Version diff reads only the requested versions and names the versions to try

A version diff SHALL list each distinct pattern of the version-scoped systems of
`project` at `from` and `to`, within the configured prefix, once, under one
`max_entities` budget. On a miss the note SHALL name the missing input and the
configured versions to try (scenarios); these come from the source's `version`
setting, never veto a diff, and git tags and commit IDs have no automatic meaning.

#### Scenario: A diff lists only the two versions it compares

- **GIVEN** a graph holding versions `v1` and `v2` of project `p` and entities of other sources
- **WHEN** a version diff is requested for `p`, `v1`, `v2`
- **THEN** the entity listings name only the systems of `p` at `v1` and at `v2`, and the
  counts are those of the two versions alone

#### Scenario: Versions with the same system are listed once

- **GIVEN** project `p` at version `v1.0`, whose system equals that of `v1-0`
- **WHEN** a version diff is requested for `p`, `v1.0`, `v1-0`
- **THEN** that system is listed once and no entity ID enters the diff twice

#### Scenario: The listings share one budget and say when it ran out

- **GIVEN** `max_entities` smaller than the entities of `from` and `to` together
- **WHEN** a version diff is requested
- **THEN** the listings together return no more than `max_entities` entities and the note
  says the enumeration hit `max_entities`

#### Scenario: An unknown project costs at most two scoped listings

- **GIVEN** a project with no indexed entities at `from` or `to`, whose two systems differ
- **WHEN** a version diff is requested
- **THEN** at most two scoped listings run and no exact read is made

#### Scenario: A miss on a known project names its configured versions

- **GIVEN** ast-source watch paths declaring project `a` at versions `v2` and `v1`
- **WHEN** a version diff is requested for `a`, `v1`, `v9`
- **THEN** the answer has no changes and its note names `v9` as missing, lists `v1, v2`
  in that order, and says the values come from the source's `version` setting and that
  git tags and commit IDs have no automatic meaning here

#### Scenario: A miss on an unrecognised project names the configured projects

- **GIVEN** ast-source watch paths declaring project `a` at version `v1`
- **WHEN** a version diff is requested for `semengine`, `v0.1.0-alpha.8`, `v0.1.0-alpha.9`
- **THEN** the note names `semengine` as unrecognised and names `a` as the configured
  project with versions

#### Scenario: A miss with no configured versions says so

- **GIVEN** no ast-source watch path declares a version
- **WHEN** a version diff is requested
- **THEN** the note says no source declares a version

#### Scenario: The configured list never vetoes a diff

- **GIVEN** retained entities of project `r` at `v1` and `v2`, and no watch path declaring `r`
- **WHEN** a version diff is requested for `r`, `v1`, `v2`
- **THEN** the diff is computed over the retained entities

### Requirement: Version diff interfaces and result

The version diff SHALL be exposed over NATS request/reply (`graph.query.versionDiff`) and HTTP, and as
an MCP tool (`code_changes`). The result SHALL carry a count for each status. By default it SHALL list
the `added`, `removed`, `changed` and `indeterminate` symbols and omit the (bulk) `unchanged` ones,
which remain reflected in the counts.

#### Scenario: Unchanged symbols are counted, not listed

- **GIVEN** one changed and one unchanged symbol between `from` and `to`
- **WHEN** a version diff is requested over NATS, HTTP or MCP
- **THEN** the counts show one `changed` and one `unchanged`, and the list holds only the changed one

### Requirement: A version diff compares a symbol only with itself

A version diff SHALL compare two entities only when they have the same org, project, path, name, type
and package, and the same entity ID apart from its system segment. An ID too long for the longer of the
two system segments SHALL be compared as it would be shortened there. Two symbols of one version SHALL
NOT be merged or be compared with one symbol of the other. The order of the list SHALL NOT depend on
the order of the enumeration.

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

The listing can leave out an entity overwritten while it runs (C360Studio/semengine#821). Before
reporting a symbol `added` or `removed`, also when one version listed nothing, the system SHALL read by
exact ID the ID its other side would carry, in ascending order of the present entity's ID, and
correspond and classify an entity found there as if listed. An ID outside the configured enumeration
prefix SHALL NOT be read; the entry is absent by configuration and SHALL NOT count as unconfirmed.

#### Scenario: An entity the listing left out is not reported as added or removed

- **GIVEN** a symbol exists at both `from` and `to`, and the listing names only its
  `from` entity
- **WHEN** a version diff is requested for that `project`, `from`, `to`
- **THEN** the symbol is classified by comparing both bodies, as if the listing had
  named both, and it is not counted as `removed`

#### Scenario: A version whose only entity was left out is recovered

- **GIVEN** a version with one symbol whose entity the listing leaves out
- **WHEN** a version diff names that version
- **THEN** the exact read finds the entity and the diff is computed, instead of a
  note saying the version has no entities

#### Scenario: Exact reads stay inside the configured prefix

- **GIVEN** the enumeration prefix names the `from` version's system only
- **WHEN** a version diff is requested
- **THEN** no entity outside that prefix is read or reported

#### Scenario: A version outside the prefix is absent by configuration in both directions

- **GIVEN** `Run` exists at `v1` and `v2`, and the enumeration prefix names the `v1` system only
- **WHEN** a version diff is requested from `v1` to `v2`, or from `v2` to `v1`
- **THEN** no exact read is made, the note names `v2` as the missing version, and no entry is counted
  unconfirmed

### Requirement: Unconfirmed entries are counted in the note

A miss SHALL confirm an `added` or `removed` entry only when shortening leaves no doubt that the ID read
is the one the symbol would have. Otherwise, or when the read fails or the read budget is spent, the
entry SHALL stay `added` or `removed`, and the note SHALL say how many entries are unconfirmed and that
the diff may be incomplete. While the listing can omit an overwritten entity, every diff computed from
it SHALL carry a note saying so and that the answer may be incomplete.

#### Scenario: A miss confirms unless shortening leaves the other ID uncertain

- **GIVEN** a Go method `Get` on receiver `A` at `from` that moved to receiver `B` in
  the same file at `to`, and the listing leaves out the `to` method
- **WHEN** a version diff is requested for that `project`, `from`, `to`
- **THEN** `A`'s `Get` is reported `removed` and is not counted unconfirmed, and `B`'s
  `Get` is covered only by the listing caveat
- **AND** a symbol is counted unconfirmed when its other ID would exceed the length limit, or when its
  own ID may have been shortened and the other version's system segment is shorter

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
