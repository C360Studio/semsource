# Delta: doc-code-links

## ADDED Requirements

### Requirement: A source indexed once asks for a links-only pass after its seed

An AST or document source with neither watching nor `index_interval` SHALL, once every entity its seed offered is
published or has failed, request one links-only lifecycle pass.

#### Scenario: One-shot code and docs are linked

- **GIVEN** semsource's code and its `AGENTS.md` are added with `watch: false` and no `index_interval`, and the
  passage "Component pattern" mentions `buildPayloadRegistry`
- **WHEN** both seeds have settled and the links-only pass succeeds
- **THEN** `code_context {"query":"buildPayloadRegistry"}` shows `mentioned_in` that passage, and `doc_context` on it
  shows the `mentions` relation and no `unlinked_mentions` entry for it

#### Scenario: A watched source asks for nothing at seed end

- **WHEN** a watched AST or document source completes its seed
- **THEN** it sends no links-only request
