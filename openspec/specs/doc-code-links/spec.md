# doc-code-links Specification

## Purpose
Link doc passages to the code they name, so "which docs govern this symbol" and "what code does this passage
describe" are graph answers, not searches: passages record the names and paths they write as code, the lifecycle
pass alone links each to exactly one live code entity, and doc_context and code_context show those links both ways,
hidden while either end is stale.
## Requirements
### Requirement: A passage records the code it names

Markdown and AsciiDoc passages SHALL record the first 64 distinct identifier or path spans and document-relative,
in-root link targets as strings in order. Prose, fenced or listing blocks, and plain-text documents yield none. Both
callers SHALL read `id//` plus an identifier as a symbol mention. Neither cleaned targets nor retained path spans can
produce it. Explicit paths SHALL match only the exact file or folder. Retained mentions of unknown origin SHALL stay
unlinked until republish.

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

### Requirement: A source indexed once links once its seed is visible in the graph

An AST or document source with neither watching nor `index_interval` SHALL, after its seed settles, list its own
system every 30 seconds until every link-relevant statement it offered is listed, then send one links-only
lifecycle request. If 30 minutes pass first, it SHALL send none, log a WARN and degrade its health.

#### Scenario: One-shot code and docs are linked

- **GIVEN** semsource's code and its `AGENTS.md` are added with `watch: false` and no `index_interval`, and the
  passage "Component pattern" mentions `buildPayloadRegistry`
- **WHEN** both seeds have settled and the graph lists their facts
- **THEN** `code_context {"query":"buildPayloadRegistry"}` shows `mentioned_in` that passage, and `doc_context` on it
  shows the `mentions` relation and no `unlinked_mentions` entry for it

#### Scenario: A write applied late is linked

- **GIVEN** graph-ingest holds the passage's write past both seeds' settlement
- **WHEN** the write is applied within 30 minutes
- **THEN** the doc source sends its links-only request only after the passage is listed, and the passage links

#### Scenario: An accepted request survives a later failed pass

- **GIVEN** a frozen source's links-only request was accepted, and a later links-only pass fails on a lookup error
- **WHEN** the lookup works again within 30 minutes of the request
- **THEN** without the source sending again, the next pass (entity-staleness's shared retry) links the passage to its
  exact target: `doc_context` on the passage shows the `mentions` relation, and `code_context` on the target shows
  `mentioned_in` that passage

#### Scenario: A write held across the bound is reported

- **GIVEN** graph-ingest holds the passage's write for more than 30 minutes after settlement
- **WHEN** the bound passes
- **THEN** the doc source sends no links-only request, logs a WARN and reports degraded health, also after the write
  is later applied

#### Scenario: A watched source asks for nothing at seed end

- **WHEN** a watched AST or document source completes its seed
- **THEN** it sends no links-only request

