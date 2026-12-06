# Delta: fusion-gateway

## ADDED Requirements

### Requirement: Go method dependents disclose calls through local-variable receivers

Each paged Go method seed SHALL carry a `dependents.note` on healthy and incomplete reads that includes: "The Go
index omits calls through local-variable receivers, including test locals initialized by helpers." `note` SHALL NOT
change `complete`, and no seed other than a Go method SHALL carry this sentence.

#### Scenario: A healthy read of a Go method carries the sentence

- **GIVEN** `(*natsclient.Client).SubscribeForRequests` (a Go method) with indexed callers and a healthy graph
- **WHEN** `code_impact` is called with `{"query": "SubscribeForRequests"}`
- **THEN** its dependents carry `"complete": true`, the indexed callers in `entries`, and a `note` including that
  sentence

#### Scenario: A failed read of a Go method keeps the sentence

- **WHEN** `code_impact` resolves a Go method seed and its neighbors read fails
- **THEN** its dependents carry `"complete": false` and a `note` including the same sentence

#### Scenario: Other seeds carry no local-receiver sentence

- **WHEN** `code_impact` resolves a Go function, a Go interface, a Go struct or a Python method
- **THEN** no `note` in its dependents includes that sentence, and a Go interface keeps its own sentence
