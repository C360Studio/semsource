## ADDED Requirements

### Requirement: A passage records the code it names

A Markdown or AsciiDoc passage SHALL record, as plain strings it owns, each distinct inline code span outside fenced
or listing blocks whose text is an identifier form or a repository-relative path, and each relative link target
naming a file, at most 64 per passage. Prose words and code-block contents SHALL NOT be recorded.

#### Scenario: Backticked names are recorded and prose is not

- **GIVEN** a passage reading "Call `natsclient.Client` to start" followed by a fenced block containing `ctx := x`
- **WHEN** the doc source ingests it
- **THEN** the passage records `natsclient.Client` only

### Requirement: A mention links to exactly one live code entity

On every lifecycle pass, each recorded mention SHALL link to a code entity with no stale marker whose name equals
its last identifier and whose package or parent matches any qualifier, or whose path equals a path mention: the
candidate unique in the passage's own system, else the one unique in the authority, else none. Only the pass SHALL
write links, and a passage republish SHALL NOT remove them.

#### Scenario: An ambiguous name does not link

- **GIVEN** two live functions named `Start` in the passage's own repository and a passage mentioning `Start`
- **WHEN** the lifecycle pass runs
- **THEN** the passage has no link for `Start`

#### Scenario: Ingestion order does not matter

- **GIVEN** a passage mentioning `NewController` ingested before the repository defining it
- **WHEN** the code is indexed and the next lifecycle pass runs
- **THEN** the passage links to that `NewController`

### Requirement: A link goes away with its passage or its target

A passage marked stale SHALL have no links after the pass that marks it, and a code entity marked stale for any
reason SHALL stop being linked on the pass that marks it. Readers SHALL hide a link whose passage or target carries
a stale marker.

#### Scenario: A removed function loses its doc links

- **GIVEN** a passage linked to `subscribeQueries`, which is then deleted from a file that still exists
- **WHEN** the lifecycle pass marks it `symbol_removed`
- **THEN** the passage no longer links to it, and `code_context` on the passage's document does not show it

### Requirement: Doc and code answers show links both ways

`doc_context` SHALL show a passage's linked code entities and the recorded mentions that did not link, and
`code_context` SHALL show the passages that mention a code entity. `code_impact` SHALL NOT count passages as
dependents.

#### Scenario: The governing ADR shows on the symbol

- **GIVEN** an ADR passage linked to `SubscribeForRequests`
- **WHEN** `code_context` is asked for `SubscribeForRequests`
- **THEN** the reply lists that passage as `mentioned_in`, and `code_impact` for it reports the same dependents as before
