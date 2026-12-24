## MODIFIED Requirements

### Requirement: Dependents are listed production first, in pages, with no cutoff

Entries SHALL be ordered `test: false` first; within each group, the seed's own members (every entry of a
source with a `receiver_of` edge to the seed) after its other dependents; then repository, path, line, role, handle.
A page SHALL hold at most `limit` entries (default 25, 1–100) from `offset` (default 0), with `total`, and
`next_offset` only when entries remain. Every dependent of a healthy, stable graph SHALL be reachable by paging, with
no cutoff on edge count.

#### Scenario: Pages cover every dependent once

- **GIVEN** a seed with 30 callers, 10 of them tests
- **WHEN** the impact request pages with `limit` 25, then with `offset` 25
- **THEN** the first page holds the 20 production callers then 5 tests with `next_offset` 25, the second the remaining
  5 tests with no `next_offset`, and no entry appears twice

#### Scenario: A production caller past edge 2,000 is reachable

- **GIVEN** a seed with 2,001 test callers and 1 production caller whose edge is read last
- **WHEN** the first page is requested
- **THEN** its first entry is the production caller and `total` is 2,002

#### Scenario: A type's subclass comes before its own methods

- **GIVEN** a Java class `Base` with methods `a()`, `b()` and `Base c(Base other)`, and `class Sub extends Base` in
  a file whose path sorts after `Base`'s, all production code
- **WHEN** the impact request for `Base` pages with `limit` 2
- **THEN** the first entry is `Sub` under `extended_by`, `total` is 6, and paging on lists `a`, `b` and `c` under
  `receiver_of` and `c` under `parameter_of` and `returned_by`

#### Scenario: An own production method still precedes an outside test

- **GIVEN** a Go struct `T` with method `func (t *T) M()` and a test function that takes `T`
- **WHEN** the impact request for `T` is made
- **THEN** `M` under `receiver_of` comes before the test function under `parameter_of`
