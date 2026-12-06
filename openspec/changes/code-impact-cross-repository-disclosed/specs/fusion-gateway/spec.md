# Delta: fusion-gateway

## ADDED Requirements

### Requirement: Code impact dependents say the index does not link calls across repositories

Every paged code impact seed SHALL carry, on healthy and incomplete reads, a `dependents.note` that ends with: "This
index does not link calls across repositories." A seed-specific note SHALL be kept before it, separated by one space;
a seed without one SHALL carry the sentence alone. `note` SHALL NOT change `complete`. A lens whose impact walks no
predicates (the docs lens) SHALL NOT carry this sentence.

#### Scenario: A free function with one boot repository carries the sentence alone

- **GIVEN** a code lens over one boot source system and a healthy graph
- **WHEN** `code_impact` resolves the free Go function `NewClient`, which has no seed-specific note
- **THEN** its dependents carry `"complete": true` and `note` equal to that sentence

#### Scenario: A failed read keeps the sentence

- **WHEN** a code seed's neighbors read fails
- **THEN** its dependents carry `"complete": false` and a `note` ending with that sentence

#### Scenario: A method keeps its seed-specific text before the sentence

- **WHEN** `code_impact` resolves the Go method `(*Client).SubscribeForRequests`, on a healthy or a failed read
- **THEN** its `note` ends with that sentence, and any seed-specific note for the method precedes it, followed by one
  space

#### Scenario: The docs lens carries no cross-repository sentence

- **WHEN** a docs impact request pages a seed's dependents
- **THEN** no seed's `note` contains that sentence

## MODIFIED Requirements

### Requirement: Go interface dependents disclose what the index omits

Each paged Go interface seed SHALL carry a `dependents.note` on healthy and incomplete reads that begins with: "This
index can omit implementers declared in test files, implementers outside the interface's own package and its
importing packages, other interfaces with the same or a larger method set, and references inside function bodies."
On the code lens the cross-repository sentence follows it. `note` SHALL NOT change `complete`.
Only Go interface seeds SHALL carry the Go interface sentence.

#### Scenario: A healthy read of a Go interface carries the note

- **GIVEN** `graph.Graphable` (a Go interface) with three indexed implementers and a healthy graph
- **WHEN** `code_impact` is called with `{"query": "Graphable"}`
- **THEN** its dependents carry `"complete": true`, `total` 3 and `note` equal to "This index can omit implementers
  declared in test files, implementers outside the interface's own package and its importing packages, other
  interfaces with the same or a larger method set, and references inside function bodies. This index does not link
  calls across repositories."

#### Scenario: A failed read of a Go interface keeps the note

- **WHEN** `code_impact` resolves a Go interface seed and its neighbors read fails
- **THEN** its dependents carry `"complete": false` and the same `note`

#### Scenario: Other seeds carry no Go interface sentence

- **WHEN** `code_impact` resolves a Go function, a Go method, a Go struct or a Python class
- **THEN** its `note` does not contain the Go interface sentence
