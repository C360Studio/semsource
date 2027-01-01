## MODIFIED Requirements

### Requirement: Truthful evidence presentation

The workbench SHALL render confidence, provenance, source, authority, freshness, and timestamps exactly as supplied by
SemSource. Missing values SHALL remain unknown or omitted and SHALL NOT be synthesized. Changed values SHALL refresh the
graph and detail surfaces even when identities are unchanged. An answer SemSource marks as incomplete SHALL show a plain
caveat beside its results, miss or deferral for as long as that answer is shown.

#### Scenario: Evidence metadata is absent

- **GIVEN** a graph response omits confidence, provenance, source, authority, or timestamp values
- **WHEN** the workbench renders the entity or relationship
- **THEN** it shows the values as unknown or omits them instead of inventing defaults

#### Scenario: Stable identity receives new evidence

- **GIVEN** an entity retains the same deterministic ID while its evidence, confidence, freshness, or
  authority attributes change
- **WHEN** the workbench receives the updated state
- **THEN** both its graph projection and detail view display the new attributes

#### Scenario: A miss did not search everything

- **GIVEN** a search or graph reply holds a miss with `bodies_not_indexed` above 0, `excluded` terms or
  `damaged_entities` above 0
- **WHEN** the panel shows the miss
- **THEN** a caveat beside it says, for each of them, what was not searched or was left out

#### Scenario: Some matches failed to load

- **GIVEN** a reply holds results and `unhydrated` entries
- **WHEN** the panel shows the results
- **THEN** a caveat beside them says how many matches could not be read, and why

#### Scenario: One of the two searches did not take part

- **GIVEN** a reply's `merge` is not honoured, or is honoured with detail `index_not_ready`
- **WHEN** the panel shows the answer
- **THEN** a caveat says that only words, or only meaning, were searched
- **AND** it shows a failed merge's code but not its reason text

#### Scenario: Every match failed to load

- **GIVEN** a reply is deferred with reason `all_seeds_unhydrated`
- **WHEN** the panel shows the deferral
- **THEN** it says that matches were found and none could be read, and does not blame an index that is not ready

#### Scenario: The graph stays while the next query misses

- **GIVEN** the graph panel shows a graph with a caveat
- **WHEN** the next query is a miss with a different caveat
- **THEN** each caveat is shown with the answer it belongs to

#### Scenario: A source body failed to load

- **GIVEN** a result has no body and a `body_reason`
- **WHEN** the user selects it
- **THEN** the detail says whether the body was not found or could not be read

#### Scenario: A complete answer

- **WHEN** a reply reports nothing incomplete
- **THEN** no caveat is shown
