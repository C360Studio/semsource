## ADDED Requirements

### Requirement: Impact walks Go checked uses

The code lens SHALL walk `code.relationship.uses` for impact with the incoming role `used_by`, so an impact
request's closure and its paged dependents include each entity with a `uses` edge to the seed. The trial SHALL NOT
change any coverage row: a seed's `complete` stays as the coverage table decides.

#### Scenario: A constant's user is a dependent

- **GIVEN** a function with a `code.relationship.uses` edge to a Go constant
- **WHEN** `code_impact` resolves the constant with a dependents page
- **THEN** the function is listed with the role `used_by`, and the seed's dependents carry `"complete": false`
