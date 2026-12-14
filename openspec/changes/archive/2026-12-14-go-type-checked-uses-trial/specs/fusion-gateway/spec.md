## ADDED Requirements

### Requirement: Impact walks Go checked uses

The code lens SHALL walk `code.relationship.uses` for impact with the incoming role `used_by`, so an impact
request's closure and its paged dependents include each entity with a `uses` edge to the seed. No coverage row SHALL
gain completeness.

#### Scenario: A constant's user is a dependent

- **GIVEN** a function with a `code.relationship.uses` edge to a Go constant
- **WHEN** `code_impact` resolves the constant with a dependents page
- **THEN** the function is listed with the role `used_by`, and the seed's dependents carry `"complete": false`

### Requirement: A Go seed's note says which provider answered

Every paged Go seed, constants and variables included, SHALL stay `complete: false` and carry a note naming its
package's provider, read from the seed's published provider in the existing hydration batch (none reads as hand):
the provider sentence, the either-provider sentence, the stale-importer sentence, then its kind's sentences, one
space apart. Hand limitations SHALL be scoped to hand-resolved packages.

#### Scenario: The provider sentence

- **THEN** a seed whose provider is `checked` begins with "This symbol's package was type-checked, so uses from
  type-checked packages, functions used as values included, are linked by the type checker.", and any other Go seed
  with "This symbol's package was not type-checked and uses the hand resolver."

#### Scenario: Either provider and stale importers

- **THEN** the provider sentence is followed by "Dependents can come from either provider; the limits below apply
  only to dependents in hand-resolved packages." and "An importer not re-checked since this symbol changed can still
  point to the wrong live target until it is edited or reindexed."

#### Scenario: A checked and a hand Go function

- **WHEN** `code_impact` resolves a Go function whose provider is `checked`, and one whose provider is `hand`
- **THEN** each carries `"complete": false` and its provider sentence, the either-provider and stale-importer
  sentences, the value-use, other-module and one-shot sentences, and no sentence saying the index links only calls

#### Scenario: A Go constant

- **WHEN** `code_impact` resolves a Go constant whose provider is `checked`
- **THEN** its dependents carry `"complete": false` and a note of its provider sentence, the either-provider and
  stale-importer sentences, and "In hand-resolved packages, this index links no use of a Go constant or variable."

## MODIFIED Requirements

### Requirement: Go interface dependents disclose what the index omits

Each paged Go interface seed's `dependents.note`, on healthy and incomplete reads, SHALL end with the interface
sentence, scoped to hand-resolved packages. `complete` SHALL be `false`. Go interfaces, structs, named types,
functions, methods, constants and variables carry a note.

#### Scenario: The interface sentence

- **THEN** it reads "In hand-resolved packages, this index can omit implementers declared in external test packages
  or build-constrained files, implementers outside the interface's own package and its importing packages, other
  interfaces with the same or a larger method set, and references in function signatures and bodies."

#### Scenario: A healthy read of a Go interface carries the note

- **GIVEN** `graph.Graphable` (a Go interface) with three indexed production and eight internal test implementers
  and a healthy graph
- **WHEN** `code_impact` is called with `{"query": "Graphable"}` and every page is followed
- **THEN** its dependents carry `"complete": false` and a `note` ending with that sentence, which no longer names test
  files in general, and the eight test handles appear under the `implemented_by` role with `test: true`

#### Scenario: A failed read of a Go interface keeps the note

- **WHEN** `code_impact` resolves a Go interface seed and its neighbors read fails
- **THEN** its dependents carry `"complete": false` and the same `note`

#### Scenario: Other seeds carry no note

- **WHEN** `code_impact` resolves a Python class
- **THEN** its dependents carry no `note`

### Requirement: Go function and method dependents disclose uses as a value

Each paged Go function or method seed's `dependents.note`, on healthy and incomplete reads, SHALL hold after the
stale-importer sentence the value-use sentence, scoped to hand-resolved packages, then the other-module text, then
the one-shot sentence, one space apart. Its `dependents.complete` SHALL be `false` on every read.

#### Scenario: The value-use sentence

- **THEN** it reads "In hand-resolved packages, this index links only calls made inside function and method bodies,
  so it can omit uses as a value (a struct field, an argument, a map or slice entry) and calls in package-level
  variable initializers."

#### Scenario: A factory used only as a value

- **GIVEN** semengine indexed and healthy, where `CreateGraphIndexSpatial` is called only from test files and its
  one production use is `Factory: CreateGraphIndexSpatial` inside `Register`
- **WHEN** `code_impact` is called with `{"query": "CreateGraphIndexSpatial"}`
- **THEN** its dependents carry `"complete": false` and a `note` holding that sentence; where `Register`'s package was
  checked, `Register` is listed with the role `used_by`

#### Scenario: A Go method carries the note

- **WHEN** `code_impact` resolves a Go method seed on a healthy read
- **THEN** its dependents carry `"complete": false` and a `note` holding that sentence

#### Scenario: A failed read of a Go function keeps the note

- **WHEN** `code_impact` resolves a Go function seed and its neighbors read fails
- **THEN** its dependents carry `"complete": false` and a `note` holding that sentence

### Requirement: Go function and method dependents disclose cross-repository callers that may be missing

On healthy and incomplete reads, every paged Go function or method seed SHALL carry a `dependents.note` holding,
after one space, the other-module text. `complete` SHALL be `false`; the note SHALL NOT change `linked_by`.

#### Scenario: The other-module text

- **THEN** it reads "Go callers in another module, including a module in the same repository, may be missing when the
  caller is in a Go workspace or its module has a replacement covering the import. Cross-repository callers may also
  be missing when the caller's local package could not be inspected."

#### Scenario: A method with a cross-repository caller carries the note

- **GIVEN** semengine and semsource are indexed on one instance and healthy
- **WHEN** `code_impact` is called with `{"query": "SubscribeForRequests"}`
- **THEN** semengine's `(*Client).SubscribeForRequests` dependents carry `"complete": false`, a `note` holding that
  text, and the `caller` `(*Component).subscribeVerb` with `"linked_by": "import_path_and_symbol"`

#### Scenario: A function with no indexed dependents carries the note

- **WHEN** `code_impact` resolves a Go function with no incoming indexed impact edge
- **THEN** its dependents carry no entries, `"complete": false` and a `note` holding that text

#### Scenario: A failed read of a Go function keeps the note

- **WHEN** `code_impact` resolves a Go function seed and its neighbors read fails
- **THEN** its dependents carry `"complete": false` and a `note` holding that text

#### Scenario: A same-repository caller withheld by a replacement is disclosed

- **GIVEN** one repository's module `example.org/one` has `replace example.org/one/api => ./api`, and its caller's
  call to the nested module's `api.Run` is withheld as `external:example.org/one/api.Run`
- **WHEN** `code_impact` resolves `api.Run` on a healthy read
- **THEN** its dependents carry no entries, `"complete": false` and a `note` that ends with the value-use sentence,
  one space, that text, one space, and the one-shot sentence

### Requirement: Go type dependents disclose that functions using the type are not indexed

Each paged Go struct or named type seed's `dependents.note`, on healthy and incomplete reads, SHALL end with the type
sentence, scoped to hand-resolved packages. Its `dependents.complete` SHALL be `false` on every read.

#### Scenario: The type sentence

- **THEN** it reads "In hand-resolved packages, this index links a Go type from type declarations, package-level
  variable and constant types, and function signatures and receivers in the same module, so it can omit functions
  that build or convert it in their bodies, map, channel, function, generic and variadic types that use it, uses it
  cannot bind to one declaration across build variants or test packages, and references from another module."

#### Scenario: A struct built and returned only by functions

- **GIVEN** semsource indexed and healthy, where `ManifestPayload` is returned and built by `marshalManifest` and
  built in a function literal inside `RegisterPayloads`, and no type declaration names it
- **WHEN** `code_impact` is called with `{"query": "ManifestPayload"}`
- **THEN** semsource's `ManifestPayload` dependents list `marshalManifest` under `returned_by` and carry
  `"complete": false` and a `note` ending with that sentence; with `processor/source-manifest` checked, both
  functions are also listed under `used_by`, and with it on hand fallback `RegisterPayloads` is not listed

#### Scenario: A named type carries the note

- **WHEN** `code_impact` resolves a Go named type seed (`type Phase string`) on a healthy read
- **THEN** its dependents carry `"complete": false` and a `note` ending with that sentence

#### Scenario: A failed read of a Go struct keeps the note

- **WHEN** `code_impact` resolves a Go struct seed and its neighbors read fails
- **THEN** its dependents carry `"complete": false` and a `note` ending with that sentence

#### Scenario: A healthy Go function read pages unchanged

- **WHEN** `code_impact` resolves a Go function seed with more dependents than one page on a healthy read
- **THEN** its dependents carry a `next_offset` and `"complete": false`
