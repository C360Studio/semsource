# Delta: code-reference-resolution

## ADDED Requirements

### Requirement: Go internal test types implement production interfaces by the same rule

A type declared in a same-package internal test file SHALL get `implements` edges by the Go implementer rule, its
declaration and methods read from that directory's internal test files, each declared once, unconstrained, and
not in production files. Its candidates SHALL be production interfaces of the production rule's packages and of
in-module packages whose production files import its package. A production type's edges SHALL NOT depend on tests.

#### Scenario: A test double implements an imported interface

- **GIVEN** in-repo package `graph` declares `type Graphable interface { EntityID() string; Triples()
  []message.Triple }`, and a production file of package `graphingest` imports `graph`
- **AND** `component_fixture_test.go` (`package graphingest`, unconstrained) declares `type mergeTestGraphable
  struct{}` with `func (g *mergeTestGraphable) EntityID() string` and `func (g *mergeTestGraphable) Triples()
  []message.Triple`
- **WHEN** the test file is parsed
- **THEN** `mergeTestGraphable`'s `implements` includes `Graphable`'s entity ID
- **AND** `code_impact` on `Graphable` names `mergeTestGraphable` under `implemented_by` with `test: true`

#### Scenario: A test double implements an interface of a package importing its own

- **GIVEN** `graph` (production) imports `message` and declares `Graphable` as above
- **AND** `storable_test.go` (`package message`, unconstrained) declares `type TestStoredEntity struct{}` with
  `func (t *TestStoredEntity) EntityID() string` and `func (t *TestStoredEntity) Triples() []Triple`
- **WHEN** the test file is parsed
- **THEN** `TestStoredEntity`'s `implements` includes `Graphable`'s entity ID
- **AND** a production type of `message` with the same methods gets no edge to `Graphable`

#### Scenario: Uncertain test types give no edge

- **WHEN** the test type is declared in an external `package p_test` file, a build-constrained test file (a
  `//go:build` line or a `_linux_test.go` name), twice across test files, or under a name production also declares,
  or a needed method is declared twice or only in a constrained test file, or its signature names a test-declared
  type, or the interface is declared in a test file, reachable only through a test file's imports, or in an
  importing package that is excluded, behind a link, or in a nested module
- **THEN** no `implements` edge is emitted for that pair

#### Scenario: Test files never change a production type's edges

- **GIVEN** a production type `Store` implementing production interface `Getter`, and production interface `Closer`
  with `Close()` that `Store` does not declare
- **WHEN** an internal test file declares `func (s *Store) Close()` and a second `type Store`
- **THEN** `Store`'s `implements` is exactly `Getter`'s entity ID, as without the test file
