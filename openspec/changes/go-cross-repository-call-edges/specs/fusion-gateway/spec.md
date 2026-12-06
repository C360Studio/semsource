# Delta: fusion-gateway

## ADDED Requirements

### Requirement: A dependent in another repository says how it is linked

A paged dependent whose `repository` differs from its seed's SHALL carry `"linked_by": "import_path_and_symbol"`:
it was linked by import path and symbol name against the indexed checkout, not by the version the caller pins. A
dependent in the seed's own repository SHALL NOT carry `linked_by`. `linked_by` SHALL NOT change `complete`.

#### Scenario: semsource's call to semengine's method

- **GIVEN** semengine and semsource are indexed on one instance and healthy
- **WHEN** `code_impact` is called with `{"query": "SubscribeForRequests"}`
- **THEN** semengine's `(*Client).SubscribeForRequests` dependents include the caller at
  `processor/code-context/component.go:283` with `"repository": "github-com-c360studio-semsource"` and
  `"linked_by": "import_path_and_symbol"`, and its semengine callers carry no `linked_by`
