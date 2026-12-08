## MODIFIED Requirements

### Requirement: Matches carry bounded value properties when the substrate supplies triples

A `graph_search` match SHALL carry a bounded `properties` map of the entity's own value facts, drawn only from a predicate allowlist and only when the substrate response already carries its triples. Values SHALL be the substrate's triple objects; a predicate with several values SHALL render every distinct value, sorted and joined by ` | `. The map SHALL be capped in entries per match and bytes per value. A triple-less response path SHALL render no properties and issue no extra substrate query.

#### Scenario: Config dependency values are answerable in one call

- **WHEN** `graph_search` matches a config dependency entity on a response path that carries the entity's triples
- **THEN** the match's `properties` include the allowlisted config values present on the entity (such as dependency version and kind), so a value question is answerable without a follow-up call

#### Scenario: A multi-valued fact shows every value

- **GIVEN** a Maven dependency declared under both the `compile` and `test` scopes
- **WHEN** `graph_search` matches it on a response path that carries the entity's triples
- **THEN** its `source.config.dependency-scope` property reads `compile | test`, not `compile` alone

#### Scenario: Absence stays absence on triple-less paths

- **WHEN** the substrate response carries digests or bare entity IDs instead of entity triples
- **THEN** matches render without a `properties` map, and no substrate query is issued to fill it

#### Scenario: Rendering stays bounded

- **WHEN** a matched entity carries more allowlisted properties than the per-match cap, or a property value longer than the per-value byte cap
- **THEN** the rendered map is truncated to the caps deterministically, and the match otherwise renders normally

#### Scenario: Non-allowlisted predicates never render

- **WHEN** a matched entity carries triples whose predicates are not on the allowlist (relationship edges, bodies, timestamps)
- **THEN** none of them appear in `properties`, regardless of remaining cap headroom
