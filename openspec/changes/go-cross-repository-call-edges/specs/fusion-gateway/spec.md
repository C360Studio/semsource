# Delta: fusion-gateway

## ADDED Requirements

### Requirement: A caller in another repository says how it is linked

A paged dependent whose role is `caller` and whose `repository` differs from its seed's SHALL carry `"linked_by":
"import_path_and_symbol"`: it was linked by import path and symbol name against the other repository's index, not
by the version the caller pins. No other dependent SHALL carry `linked_by`, and `linked_by` SHALL NOT change
`complete`. A dependent's `line` stays its declaration start.

#### Scenario: semsource's call to semengine's method

- **GIVEN** semengine and semsource are indexed on one instance and healthy
- **WHEN** `code_impact` is called with `{"query": "SubscribeForRequests"}`
- **THEN** semengine's `(*Client).SubscribeForRequests` dependents include the `caller` `(*Component).subscribeVerb`
  at `processor/code-context/component.go:281`, the declaration containing the call at line 283, with
  `"repository": "github-com-c360studio-semsource"` and `"linked_by": "import_path_and_symbol"`, and its semengine
  callers carry no `linked_by`

#### Scenario: Other cross-repository roles carry no label

- **WHEN** a seed's `implemented_by` or `referenced_by` dependent lies in another repository
- **THEN** that dependent carries no `linked_by`
