# Delta: fusion-gateway

## ADDED Requirements

### Requirement: Code answers leave out stale symbols

The code lens SHALL leave every entity carrying `entity.lifecycle.stale` out of an impact request's dependents
page and its `total`, and out of the exact symbol seeds of the answer verbs; when every exact match is marked, the
reply is a miss. A full handle SHALL still resolve a marked entity. Engine-computed relations and impact counts MAY
still include one.

#### Scenario: A removed caller is not a dependent

- **GIVEN** a seed with two callers, one marked `symbol_removed`
- **WHEN** an impact request pages the seed's dependents
- **THEN** only the unmarked caller is listed and `total` is 1

#### Scenario: A name that matches only removed code is a miss

- **GIVEN** the only function titled `subscribeQueries` in scope is marked `symbol_removed`
- **WHEN** `code_context` is asked for `subscribeQueries`
- **THEN** the reply is a miss, not that function

#### Scenario: A live match is kept beside a removed one

- **GIVEN** two functions titled `subscribeQueries`, one marked `symbol_removed`
- **WHEN** `code_context` is asked for `subscribeQueries`
- **THEN** only the unmarked function is a seed

#### Scenario: A marked entity is reachable by handle

- **WHEN** the code lens is queried with the full handle of a marked function
- **THEN** that function is returned
