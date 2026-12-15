## MODIFIED Requirements

### Requirement: The fusion graph client maps onto graph query verbs

The `fusionnats` client SHALL serve the fusion engine's graph reads over the live `graph.query.*` verbs. Its
status read SHALL succeed against a ready graph. A batch entity read SHALL return each requested entity. A
single-entity read of an absent ID SHALL return no entity and no error. A relationship read SHALL return outgoing
edges with the target as the related entity and incoming edges with the source as related. A prefix
resolve SHALL return the IDs of the ingested entities under that prefix.

#### Scenario: Reads against an ingested caller and callee

- **GIVEN** a caller and a callee entity ingested through graph-ingest, with a call edge between them
- **WHEN** the client reads status, both entities in a batch, an absent ID, both edge directions, and the prefix
- **THEN** status succeeds, the batch returns both entities, the absent read returns nothing without error, the
  outgoing edge names the callee, the incoming edge names the caller, and the prefix resolve includes both IDs

#### Scenario: A batch refused as too large is read in halves

- **WHEN** a code-context or doc-context batch read of more than one ID is refused as `response_too_large`
- **THEN** each half is read instead, halving again until each part fits, and the parts return as one read in request
  order

#### Scenario: Any other refused batch fails

- **WHEN** a batch read fails for another reason, or a batch of one ID is refused as `response_too_large`
- **THEN** the read fails and is not split

#### Scenario: Dependents over the payload limit are all listed

- **GIVEN** a seed with 60 callers of about 30 KB each, so a batch of 50 exceeds the 1,048,576-byte NATS limit
- **WHEN** an impact request pages the seed's dependents
- **THEN** all 60 callers are reachable, `total` is 60, and the note names no unread dependent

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

#### Scenario: The note opens with what a read left out

- **WHEN** a seed's reads leave something out, whatever its language
- **THEN** its note opens with each sentence below that applies, before every other sentence, and `total` counts only
  the dependents that were read; a seed whose reads left nothing out carries none of these sentences

#### Scenario: Dependents that did not hydrate are counted

- **WHEN** 50 of a seed's 195 dependents do not hydrate
- **THEN** its `total` is 145 and its note begins "Dependents that could not be read, so they are missing from entries
  and total: 50."

#### Scenario: A failed neighbors read is named

- **WHEN** a Python class seed's neighbors read fails
- **THEN** its note is "The read of this symbol's dependents failed, so entries and total do not count them."

#### Scenario: Damaged entities are named

- **WHEN** a seed's neighbors read reports 2 damaged entities
- **THEN** its note begins "The index reported 2 damaged entities on this read, so dependents may be missing from
  entries and total."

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
- **THEN** its dependents carry `"complete": false` and a `note` ending with that sentence

#### Scenario: Other seeds carry no note

- **WHEN** `code_impact` resolves a Python class on a healthy read
- **THEN** its dependents carry no `note`

### Requirement: A Go seed's note says which provider answered

Every paged Go seed, constants, variables and struct fields included, SHALL stay `complete: false` and carry a note naming its
package's provider, read from the seed's published provider in the existing hydration batch (none reads as hand):
the provider sentence, the either-provider sentence, the stale-importer sentence, then its kind's sentences, one
space apart. Hand limitations SHALL be scoped to hand-resolved packages.

#### Scenario: The provider sentence

- **THEN** after any sentence naming what a read left out, the note of a seed whose provider is `checked` begins with "This symbol's package was type-checked, so uses from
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

#### Scenario: A Go struct field

- **WHEN** `code_impact` resolves the Go field `SourceRoots` whose provider is `checked`, read by
  `mcpGatewayComponentConfig` and `ingestHandlerConfig` in a checked package
- **THEN** both are listed as `used_by` dependents, the page carries `"complete": false`, and its note is the
  provider sentence, the either-provider and stale-importer sentences, and "In hand-resolved packages, this index
  links no use of a Go struct field, and it links no use from another repository."
