## ADDED Requirements

### Requirement: Checked Go uses of another indexed repository's declarations link to its admitted entity

A type-checked use of a package-level type, interface, constant, variable or generic function of another indexed
repository SHALL give the enclosing entity a `uses` edge, or a `calls` edge where a generic function is called, to the
ID that repository's last successful index admitted, under the import conditions cross-repository calls have. The name
SHALL have exactly one declaration there, in an unconstrained non-test file; otherwise the use SHALL get no edge.

#### Scenario: A type, a constant and a variable of another repository

- **GIVEN** semengine and semsource are indexed on one instance, and a checked semsource function takes a
  `message.Triple`, compares with `errs.ErrorInvalid` and returns `errs.ErrInvalidConfig`
- **THEN** it has a `code.relationship.uses` edge to each of the three IDs semengine's source admitted

#### Scenario: An interface named in a declaration

- **WHEN** a checked semsource function returns `component.Discoverable`
- **THEN** it has a `uses` edge to semengine's `Discoverable` entity

#### Scenario: A generic function

- **WHEN** a checked semsource function calls `metric.RegisterOrGet(...)`, with or without explicit type arguments, and
  another passes an instantiation of it as a value
- **THEN** the first has a `calls` edge to semengine's `RegisterOrGet`, and the second a `uses` edge

#### Scenario: A generic function called from a hand-resolved package

- **GIVEN** a hand-resolved package with `v := metric.RegisterOrGet(r, c)` followed by `v.Inc()`
- **THEN** the caller has a `calls` edge to `RegisterOrGet`, and the result types no local, so `v.Inc()` adds no edge

#### Scenario: A name that does not resolve to one declaration

- **WHEN** the other repository declares the name in two files, only in a build-constrained file, or not at all in its
  last index
- **THEN** the use gets no edge to an admitted entity

#### Scenario: A workspace or a replacement withholds the link

- **WHEN** the using file lies under a `go.work`, or its module has a `replace` covering the import
- **THEN** its use of another repository's type or constant gets no edge

#### Scenario: The other repository is indexed second

- **GIVEN** a consumer whose pass ran before the other repository's first view was installed
- **WHEN** the consumer is next swept or, indexed once, re-linked
- **THEN** its uses of that repository's types and constants are linked with no source edit

#### Scenario: A removed constant loses its user

- **WHEN** the other repository removes a linked constant and completes a pass, and the consumer is then swept
- **THEN** the unchanged consumer no longer has an edge to it
