# Delta: doc-code-links

## ADDED Requirements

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

#### Scenario: A write held across the bound is reported

- **GIVEN** graph-ingest holds the passage's write for more than 30 minutes after settlement
- **WHEN** the bound passes
- **THEN** the doc source sends no links-only request, logs a WARN and reports degraded health, also after the write
  is later applied

#### Scenario: A watched source asks for nothing at seed end

- **WHEN** a watched AST or document source completes its seed
- **THEN** it sends no links-only request
