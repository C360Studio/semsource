## MODIFIED Requirements

### Requirement: Capability-gated explicit directed graph projection

When `graph_projection` is ready, the drill-down SHALL render the nodes, directed relationships, facts and evidence of
`POST /code-context/context` with `want: ["graph"]`, and SHALL use no other graph endpoint. Handles SHALL be opaque, and
no relationship SHALL be inferred from a value. Each reply that holds a graph SHALL replace the graph on screen and its
selection, truncated or not. When the capability is unsupported or not ready, the panel SHALL show the supplied reason
and request no graph.

#### Scenario: Governed graph projection is unavailable

- **GIVEN** SemSource advertises `graph_projection` as unsupported with reason
  `upstream_contract_pending`
- **WHEN** the workbench loads
- **THEN** it presents source, readiness, project, and search surfaces that are supported
- **AND** it shows graph drill-down as unavailable with the supplied reason
- **AND** it does not request or infer graph nodes or relationships

#### Scenario: Parallel directed relationships are rendered

- **GIVEN** two entities have multiple predicates in one direction and a different predicate in the
  opposite direction
- **WHEN** the workbench renders the backend projection
- **THEN** it preserves each directed relationship without collapsing it into an undirected edge

#### Scenario: Literal resembles an entity identifier

- **GIVEN** a property literal has a dotted string value that resembles a deterministic entity ID but
  the backend does not classify it as a relationship
- **WHEN** the workbench renders the property
- **THEN** it remains a literal fact and does not create a graph edge

#### Scenario: Edge endpoint details are not returned

- **GIVEN** the backend returns an explicit directed edge whose source or target handle has no node
  detail in the bounded projection
- **WHEN** the workbench renders the projection
- **THEN** it creates an unresolved display stub only for that explicit opaque handle
- **AND** it does not infer identity, label, type, facts, or evidence for the endpoint
- **AND** this holds even if an earlier reply gave that entity's details

#### Scenario: Partial projection omits previously displayed items

- **GIVEN** the panel shows the graph of one query with an entity selected
- **WHEN** another query returns a truncated graph without some of those entities and relationships
- **THEN** only the entities and relationships of the new reply are shown
- **AND** the selection follows the new reply: the queried symbol's entity, otherwise the first resolved entity
- **AND** a caveat beside the graph says that some facts, relationships or evidence are left out, names no cause and does
  not advise a retry

#### Scenario: Complete projection omits previously displayed items

- **GIVEN** the panel shows a truncated graph with its caveat
- **WHEN** another query returns an untruncated graph
- **THEN** only the entities and relationships of the new reply are shown, and the truncation caveat is gone

#### Scenario: A query brings no graph

- **GIVEN** the panel shows a graph with an entity selected
- **WHEN** the next query is a miss, is deferred, fails or is cancelled
- **THEN** the graph, its selection and its caveats stay as they were

#### Scenario: An entity is chosen

- **GIVEN** the panel shows a graph
- **WHEN** the user chooses one of its entities
- **THEN** its supplied details are shown, no query is sent and the graph does not change

## REMOVED Requirements

### Requirement: Projection retention preserves facts

**Reason**: It kept items of an earlier query after a truncated reply, which mixed two answers on screen (#478).
**Migration**: None. A new query shows its own reply; query the earlier symbol again to see it.
