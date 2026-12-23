## ADDED Requirements

### Requirement: Code search finds TypeScript, JavaScript and Svelte literal holders

`code_search` SHALL seed TypeScript, JavaScript and Svelte entities holding a literal byte-equal to the trimmed query
exactly as it seeds Go symbols, in the same lookup and reply, and its tool description SHALL name those languages
with Go.

#### Scenario: A route finds both halves of a contract

- **GIVEN** Go function `prepareFullMux` and TypeScript constant `TRIPLES_ENDPOINT` both hold `/graph/triples`
- **WHEN** an agent calls `code_search` with query `/graph/triples`
- **THEN** the reply's nodes include `prepareFullMux` and `TRIPLES_ENDPOINT`

#### Scenario: A literal only TypeScript holds is found

- **GIVEN** only a TypeScript symbol holds `/flowbuilder/flows`
- **WHEN** an agent calls `code_search` with that query
- **THEN** the reply's nodes include that symbol and the answer is not a miss
