## MODIFIED Requirements

### Requirement: A dependents read that leaves a dependent out says so

If a batch fails or omits a source, the reply SHALL retain entries from successful reads and set `complete: false`
for each seed missing a dependent. A seed's `complete` SHALL be `true` only when its reads left nothing out **and**
the coverage table has a row for the seed's language and kind saying the index records every use of that kind; a
row MAY say so only when a named test shows it. A seed with no row, or with a row that does not say so, SHALL carry
`complete: false`.

#### Scenario: A read that left something out says so

- **WHEN** the seed's neighbors read reports a damaged entity, or one dependent does not hydrate
- **THEN** that seed's dependents carry `"complete": false`, and the dependents that were read are still listed

#### Scenario: A healthy read of a kind the index does not fully record

- **WHEN** `code_impact` resolves a Go constant or a Python class on a healthy read
- **THEN** its dependents carry `"complete": false`

#### Scenario: A row that records every use

- **GIVEN** a coverage row saying the index records every use of its language and kind
- **WHEN** `code_impact` resolves a seed of that kind on a healthy read
- **THEN** its dependents carry `"complete": true`, and on a failed read `"complete": false`

### Requirement: Go interface dependents disclose what the index omits

Each paged Go interface seed SHALL carry a `dependents.note` on healthy and incomplete reads: "This index can omit
implementers declared in external test packages or build-constrained files, implementers outside the interface's
own package and its importing packages, other interfaces with the same or a larger method set, and references in
function signatures and bodies." `complete` SHALL be `false`. Only Go interfaces, structs, named types, functions
and methods carry a note.

#### Scenario: A healthy read of a Go interface carries the note

- **GIVEN** `graph.Graphable` (a Go interface) with three indexed production and eight internal test implementers
  and a healthy graph
- **WHEN** `code_impact` is called with `{"query": "Graphable"}` and every page is followed
- **THEN** its dependents carry `"complete": false` and that `note`, which no longer names test files in general,
  and the eight test handles appear under the `implemented_by` role with `test: true`

#### Scenario: A failed read of a Go interface keeps the note

- **WHEN** `code_impact` resolves a Go interface seed and its neighbors read fails
- **THEN** its dependents carry `"complete": false` and the same `note`

#### Scenario: Other seeds carry no note

- **WHEN** `code_impact` resolves a Go constant or a Python class
- **THEN** its dependents carry no `note`

### Requirement: Go function and method dependents disclose cross-repository callers that may be missing

On healthy and incomplete reads, every paged Go function or method seed SHALL carry a `dependents.note` holding,
after one space: "Go callers in another module, including a module in the same repository, may be missing when the
caller is in a Go workspace or its module has a replacement covering the import. Cross-repository callers may also
be missing when the caller's local package could not be inspected." `complete` SHALL be `false`; the note SHALL NOT
change `linked_by`.

#### Scenario: A method with a cross-repository caller carries the note

- **GIVEN** semengine and semsource are indexed on one instance and healthy
- **WHEN** `code_impact` is called with `{"query": "SubscribeForRequests"}`
- **THEN** semengine's `(*Client).SubscribeForRequests` dependents carry `"complete": false`, a `note` holding that
  text, and the `caller` `(*Component).subscribeVerb` with `"linked_by": "import_path_and_symbol"`

#### Scenario: A function with no caller carries the note

- **WHEN** `code_impact` resolves a Go function no indexed code calls
- **THEN** its dependents carry no entries, `"complete": false` and a `note` holding that text

#### Scenario: A failed read of a Go function keeps the note

- **WHEN** `code_impact` resolves a Go function seed and its neighbors read fails
- **THEN** its dependents carry `"complete": false` and a `note` holding that text

#### Scenario: A same-repository caller withheld by a replacement is disclosed

- **GIVEN** one repository's module `example.org/one` has `replace example.org/one/api => ./api`, and its caller's
  call to the nested module's `api.Run` is withheld as `external:example.org/one/api.Run`
- **WHEN** `code_impact` resolves `api.Run` on a healthy read
- **THEN** its dependents carry no entries, `"complete": false` and a `note` that is the value-use sentence, one
  space, that text, one space, and the one-shot sentence

### Requirement: Go function and method dependents disclose uses as a value

Each paged Go function or method seed SHALL carry a `dependents.note` on healthy and incomplete reads that begins
with: "This index links only calls made inside function and method bodies, so it can omit uses as a value (a struct
field, an argument, a map or slice entry) and calls in package-level variable initializers." Its
`dependents.complete` SHALL be `false` on every read. The note is that sentence, then the other-module text, then
the one-shot sentence, one space apart.

#### Scenario: A factory used only as a value

- **GIVEN** semengine indexed and healthy, where `CreateGraphIndexSpatial` is called only from test files and its
  one production use is `Factory: CreateGraphIndexSpatial` inside `Register`
- **WHEN** `code_impact` is called with `{"query": "CreateGraphIndexSpatial"}`
- **THEN** its dependents list the test callers with `"complete": false` and a `note` beginning with that sentence

#### Scenario: A Go method carries the note

- **WHEN** `code_impact` resolves a Go method seed on a healthy read
- **THEN** its dependents carry `"complete": false` and a `note` beginning with that sentence

#### Scenario: A failed read of a Go function keeps the note

- **WHEN** `code_impact` resolves a Go function seed and its neighbors read fails
- **THEN** its dependents carry `"complete": false` and a `note` beginning with that sentence

### Requirement: Go type dependents disclose that functions using the type are not indexed

Each paged Go struct or named type seed SHALL carry a `dependents.note` on healthy and incomplete reads: "This
index links a Go type only from type declarations and package-level variable and constant types in the same
module, so it can omit its methods, functions and methods that take, return, build or convert it, map and function
types that use it, and references from another module." Its `dependents.complete` SHALL be `false` on every read.

#### Scenario: A struct built and returned only by functions

- **GIVEN** semsource indexed and healthy, where `ManifestPayload` is returned and built by `marshalManifest` and
  built by `RegisterPayloads`, and no type declaration names it
- **WHEN** `code_impact` is called with `{"query": "ManifestPayload"}`
- **THEN** semsource's `ManifestPayload` dependents carry `"total": 0`, `"complete": false` and that `note`

#### Scenario: A named type carries the note

- **WHEN** `code_impact` resolves a Go named type seed (`type Phase string`) on a healthy read
- **THEN** its dependents carry `"complete": false` and that `note`

#### Scenario: A failed read of a Go struct keeps the note

- **WHEN** `code_impact` resolves a Go struct seed and its neighbors read fails
- **THEN** its dependents carry `"complete": false` and that `note`

#### Scenario: A healthy Go function read pages unchanged

- **WHEN** `code_impact` resolves a Go function seed with more dependents than one page on a healthy read
- **THEN** its dependents carry a `next_offset` and `"complete": false`

### Requirement: Go function and method dependents disclose one-shot callers that could not be re-linked

Every paged Go function or method seed's `dependents.note` SHALL end, after one space, with: "A caller indexed once
may be missing if its walk began before the target repository’s declarations were available and its original
checkout could not be verified for re-linking." Its `dependents.complete` SHALL be `false` on every read.

#### Scenario: A one-shot caller whose checkout changed is disclosed

- **GIVEN** a one-shot consumer's checkout was edited after its seed and before semengine's view installed, so its
  call to `NewBodyResolver` is not re-linked
- **WHEN** `code_impact` resolves semengine's `NewBodyResolver` on a healthy read
- **THEN** its dependents carry `"complete": false` and a `note` ending with that sentence
