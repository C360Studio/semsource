## ADDED Requirements

### Requirement: A passage records the code it names

A Markdown or AsciiDoc passage SHALL record, as plain strings it owns, the first 64 distinct mentions in document
order: inline code spans outside fenced or listing blocks whose text is an identifier form or a path, and relative
link targets resolved from the document's directory within the indexed root. A fresh identifier SHALL be
stored with a spelling that neither a normalized link target nor a retained path span can produce (`id//` followed
by the identifier); both callers SHALL recognize that spelling as an identifier. Explicit paths SHALL resolve only to
the exact file or folder. A retained spelling with unknown origin SHALL stay unlinked until republish. Prose, code-block contents,
targets leaving the root and plain-text documents SHALL give none.

#### Scenario: Backticked names are recorded and prose is not

- **GIVEN** a passage reading "Call `natsclient.Client` to start" followed by a fenced block containing `ctx := x`
- **WHEN** the doc source ingests it
- **THEN** the passage records `id//natsclient.Client` only

#### Scenario: A relative link resolves within the root

- **GIVEN** `docs/adr/0001.md` linking to `../../pkg/x.go`
- **WHEN** the doc source ingests it
- **THEN** the passage records `pkg/x.go`

### Requirement: The lifecycle pass alone links a mention to exactly one live code entity

Only the lifecycle pass SHALL write doc-to-code links, as a group no source publish changes. A mention SHALL link
to the one unmarked code entity whose name and every written qualifier match, or whose path equals it: the only
match in the passage's own system, else, with none there, the only one in the authority. A link SHALL be written
only after a complete, ready index lookup confirms that match; an incomplete lookup SHALL fail the pass.

#### Scenario: An ambiguous name does not link

- **GIVEN** two live functions named `Start` in the passage's own system and one elsewhere, and a passage mentioning `Start`
- **WHEN** the lifecycle pass runs
- **THEN** the passage has no link for `Start`

#### Scenario: Ingestion order does not matter

- **GIVEN** a passage mentioning `NewController` ingested before the repository defining it
- **WHEN** the code is indexed and the next lifecycle pass succeeds
- **THEN** the passage links to that `NewController`

#### Scenario: A second candidate the listing missed blocks the link

- **GIVEN** two live matching functions named `NewController` in the passage's own system, only one of which appears in the listing
- **WHEN** the lifecycle pass confirms the match
- **THEN** no link is written

### Requirement: A link goes away with its passage or its target

A successful pass SHALL clear every link of a passage it marked stale, remove links to any target it marked stale,
and reconsider passages and targets whose markers it cleared. Readers SHALL hide a link in both directions while
either end carries a stale marker.

#### Scenario: A removed function loses its doc links

- **GIVEN** a passage linked to `subscribeQueries`, which is then deleted from a file that still exists
- **WHEN** the lifecycle pass marks it `symbol_removed`
- **THEN** `doc_context` on the passage does not list it under `mentions`, and `code_context` on `subscribeQueries` by handle lists no `mentioned_in`

### Requirement: Doc and code answers show links both ways

`doc_context` SHALL show a passage's linked code as `mentions` and list as `unlinked_mentions` each mention whose
complete lookup resolves to no target with a visible edge, marking the list incomplete when a lookup was not.
`code_context` SHALL show mentioning passages as `mentioned_in` with their path and section. `code_impact` SHALL NOT
count passages.

#### Scenario: The governing ADR shows on the symbol

- **GIVEN** an ADR passage linked to `SubscribeForRequests`
- **WHEN** `code_context` is asked for `SubscribeForRequests`
- **THEN** the reply lists that passage as `mentioned_in` with its path and section, and `code_impact` reports the same dependents as before

#### Scenario: Qualified mentions are judged one by one

- **GIVEN** a passage mentioning `a.Start`, `b.Start` and `Start`, where only `a.Start` resolves uniquely
- **WHEN** `doc_context` is asked for the passage
- **THEN** `a.Start`'s target is under `mentions`, and `b.Start` and `Start` are under `unlinked_mentions`
