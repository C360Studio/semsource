## MODIFIED Requirements

### Requirement: A Go seed's note says which provider answered

Every paged Go seed, constants, variables and struct fields included, SHALL stay `complete: false` and carry a note naming its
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

#### Scenario: A Go struct field

- **WHEN** `code_impact` resolves the Go field `SourceRoots` whose provider is `checked`, read by
  `mcpGatewayComponentConfig` and `ingestHandlerConfig` in a checked package
- **THEN** both are listed as `used_by` dependents, the page carries `"complete": false`, and its note is the
  provider sentence, the either-provider and stale-importer sentences, and "In hand-resolved packages, this index
  links no use of a Go struct field, and it links no use from another repository."
