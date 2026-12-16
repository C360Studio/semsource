## ADDED Requirements

### Requirement: Go type and value dependents disclose uses from other repositories that may be missing

Each paged Go struct, named type, interface, constant or variable seed's `dependents.note`, on healthy and incomplete
reads, SHALL hold the other-repository sentence after the stale-importer sentence, and an interface's SHALL then hold
the implementer sentence. The kind's sentence SHALL follow them, last. Function, method and field notes SHALL NOT
carry either sentence.

#### Scenario: The other-repository sentence

- **THEN** it reads "Whatever the provider, a use from another repository can be missing when the using module is in a
  Go workspace or has a replacement covering the import, when the using file is under a build constraint, when that
  repository was last indexed before this one, or when this symbol is declared more than once or in a
  build-constrained file."

#### Scenario: The implementer sentence

- **THEN** it reads "A type in another repository that implements this interface without naming it is not linked."

#### Scenario: A type used from another repository

- **GIVEN** semengine and semsource are indexed on one instance and healthy, and semengine's package is hand-resolved
- **WHEN** `code_impact` is called with `{"query": "Triple"}` scoped to semengine
- **THEN** its dependents list semsource's checked users under `used_by` with semsource's `repository`, carry
  `"complete": false`, and a note holding the other-repository sentence and ending with the type sentence

#### Scenario: An interface with no dependents

- **WHEN** `code_impact` resolves a Go interface with no incoming indexed edge
- **THEN** its note holds both sentences in order and ends with the interface sentence

## MODIFIED Requirements

### Requirement: A Go seed's note says which provider answered

Every paged Go seed, constants, variables and struct fields included, SHALL stay `complete: false` and carry a note naming its
package's provider, read from the seed's published provider in the existing hydration batch (none reads as hand):
the provider sentence, the either-provider sentence, the stale-importer sentence, the other-repository sentences its
kind has, then its kind's sentences, one space apart. Hand limitations SHALL be scoped to hand-resolved packages.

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
  stale-importer sentences, the other-repository sentence, and "In hand-resolved packages, this index links no use of
  a Go constant or variable."

#### Scenario: A Go struct field

- **WHEN** `code_impact` resolves the Go field `SourceRoots` whose provider is `checked`, read by
  `mcpGatewayComponentConfig` and `ingestHandlerConfig` in a checked package
- **THEN** both are listed as `used_by` dependents, the page carries `"complete": false`, and its note is the
  provider sentence, the either-provider and stale-importer sentences, and "In hand-resolved packages, this index
  links no use of a Go struct field, and it links no use from another repository."
