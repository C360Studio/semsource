# Delta: fusion-gateway

## MODIFIED Requirements

### Requirement: Code answers leave out symbols removed from a live file

The code lens SHALL exclude entities marked `symbol_removed` before counting and paging `code_impact` dependents
and when selecting exact symbol seeds for its answer verbs. If every exact match is excluded, the reply SHALL be a
miss. Their misses SHALL suggest only other symbol-routed names with an eligible seed in the request's repository.
Other stale reasons SHALL stay visible, and a full handle SHALL resolve any entity. Engine-computed relations and
impact counts MAY still include one.

#### Scenario: A removed caller is not a dependent

- **GIVEN** a seed with two callers, one marked `symbol_removed`
- **WHEN** an impact request pages the seed's dependents
- **THEN** only the unmarked caller is listed and `total` is 1

#### Scenario: A name that matches only removed code is a miss

- **GIVEN** the only function titled `subscribeQueries` in scope is marked `symbol_removed`
- **WHEN** `code_context` is asked for `subscribeQueries`
- **THEN** the reply is a miss, not that function

#### Scenario: A miss does not suggest the removed name

- **GIVEN** the only function titled `invalidQueryRequest` is marked `symbol_removed` and a live function is titled
  `InvalidQueryRequest`
- **WHEN** `code_context` is asked for `invalidQueryRequest`
- **THEN** the reply is a miss whose `did_you_mean` is `["InvalidQueryRequest"]`

#### Scenario: A suggestion names a live match in the request's repository

- **GIVEN** a request naming a repository, and a suggested name whose only live match is in another repository
- **WHEN** a code answer verb misses
- **THEN** that name is not in `did_you_mean`; without a repository it is

#### Scenario: A miss does not suggest a name the lens would route as a path

- **GIVEN** a live Go module entity titled `github.com/c360studio/semsource` and no file at that path
- **WHEN** `code_context` is asked for `github.com/c360studio/SemSource`
- **THEN** the reply is a miss whose `did_you_mean` omits `github.com/c360studio/semsource`, as it omits any
  candidate routed as a path, handle or natural-language query

#### Scenario: A live match is kept beside a removed one

- **GIVEN** two functions titled `subscribeQueries`, one marked `symbol_removed`
- **WHEN** `code_context` is asked for `subscribeQueries`
- **THEN** only the unmarked function is a seed

#### Scenario: A deleted file's symbol is still an exact match

- **GIVEN** the only function titled `Run` is marked `path_missing` because its file was deleted
- **WHEN** `code_context` is asked for `Run`
- **THEN** that function is returned

#### Scenario: A marked entity is reachable by handle

- **WHEN** the code lens is queried with the full handle of a marked function
- **THEN** that function is returned
