# Delta: doc-code-links

## ADDED Requirements

### Requirement: A source indexed once asks for a links-only pass after its seed

An AST or document source with neither watching nor `index_interval` SHALL, once every entity its seed offered is
published or has failed, send one links-only lifecycle request.

#### Scenario: One-shot code and docs are linked

- **GIVEN** semsource's code and its `AGENTS.md` are added with `watch: false` and no `index_interval`, and the
  passage "Component pattern" mentions `buildPayloadRegistry`
- **WHEN** both seeds have settled and graph-ingest has applied their facts
- **THEN** `code_context {"query":"buildPayloadRegistry"}` shows `mentioned_in` that passage, and `doc_context` on it
  shows the `mentions` relation and no `unlinked_mentions` entry for it

#### Scenario: Facts applied after settlement are linked

- **GIVEN** graph-ingest holds the passage's write past both seeds' settlement, so the first links-only pass
  succeeds without it
- **WHEN** the write is released and applied
- **THEN** a later links-only pass links the passage to `buildPayloadRegistry`

#### Scenario: A watched source asks for nothing at seed end

- **WHEN** a watched AST or document source completes its seed
- **THEN** it sends no links-only request
