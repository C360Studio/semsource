## ADDED Requirements

### Requirement: Impact walks Go checked uses

The code lens SHALL walk `code.relationship.uses` for impact with the incoming role `used_by`, so an impact
request's closure and its paged dependents include each entity with a `uses` edge to the seed. No coverage row SHALL
gain completeness: a Go seed's dependents keep `complete: false`.

#### Scenario: A constant's user is a dependent

- **GIVEN** a function with a `code.relationship.uses` edge to a Go constant
- **WHEN** `code_impact` resolves the constant with a dependents page
- **THEN** the function is listed with the role `used_by`, and the seed's dependents carry `"complete": false`

### Requirement: A Go seed's note says which provider answered

A paged Go seed's `dependents.note` SHALL come from its coverage row and the seed's provider. A `hand` seed SHALL
keep today's note. A `checked` seed's note SHALL say its uses were type-checked in packages that checked, that
dependents in packages that did not check, in importers not re-checked since the seed changed, or in another
repository may be missing, and SHALL NOT say only calls are linked.

#### Scenario: A checked function seed

- **WHEN** `code_impact` resolves a Go function whose provider is `checked`
- **THEN** its note is the checked note, it names unchecked dependents as possibly missing, and `complete` is false

#### Scenario: A hand fallback function seed

- **WHEN** `code_impact` resolves a Go function whose provider is `hand`
- **THEN** its note is today's callable note, and `complete` is false
