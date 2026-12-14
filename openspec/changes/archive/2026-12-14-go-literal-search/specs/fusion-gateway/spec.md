## ADDED Requirements

### Requirement: Code search finds Go symbols by the string literals and struct tags they hold

`code_search` SHALL seed, after its normal resolve and in every resolve mode, each live Go symbol in the request's
scope that holds a string literal or struct tag byte-equal to the trimmed query, adding holders the normal resolve
did not already seed. It SHALL NOT change other verbs or the docs lens, SHALL keep literal text out of every
ranking text, and a failed lookup SHALL fail the search.

#### Scenario: A wire subject finds the symbols holding it

- **GIVEN** Go function `QueryVerbs` holds the literal `graph.query.entity` and no symbol is named that
- **WHEN** an agent calls `code_search` with query `graph.query.entity`
- **THEN** the reply's nodes include `QueryVerbs`

#### Scenario: Only a whole, byte-equal literal matches

- **GIVEN** `QueryVerbs` holds `graph.query.entity` and no symbol holds `graph.query` or `Graph.Query.Entity`
- **WHEN** an agent searches `graph.query` or `Graph.Query.Entity`
- **THEN** `QueryVerbs` is not seeded by a literal

#### Scenario: A struct tag finds its struct

- **GIVEN** struct `ManifestSource` has a field tagged `json:"index_interval,omitempty"`
- **WHEN** an agent calls `code_search` with query `json:"index_interval"`
- **THEN** the reply's nodes include `ManifestSource`

#### Scenario: Searching a value finds only its holder

- **GIVEN** `var a, b = "x", "y"` and no other holder of `x`
- **WHEN** an agent calls `code_search` with query `x`
- **THEN** `a` is seeded by a literal and `b` is not

#### Scenario: Raw and ignored tags do not match

- **GIVEN** a struct field tagged `json:"index_interval,omitempty"` and another tagged `json:"-"`
- **WHEN** an agent searches `json:"index_interval,omitempty"` or `json:"-"`
- **THEN** the struct is not seeded by a literal

#### Scenario: A query no value can equal skips the lookup

- **GIVEN** a query empty after trimming or longer than 200 bytes
- **WHEN** an agent calls `code_search`
- **THEN** no literal lookup is sent and the answer is the normal resolve's

#### Scenario: Exact verbs ignore literals

- **GIVEN** only literals hold `graph.query.entity`
- **WHEN** an agent calls `code_context` or `code_impact` with that query
- **THEN** the answer is a miss, as before

#### Scenario: Literals stay out of ranking text

- **GIVEN** the text suffixes graph-lexical, graph-embedding and graph-clustering are configured with
- **WHEN** any literal predicate is matched against them
- **THEN** none selects it, and no literal predicate is a label or alias predicate

#### Scenario: A failed lookup fails the search

- **GIVEN** the literal lookup times out
- **WHEN** an agent calls `code_search`
- **THEN** the search fails with a classified dependency error, not the name hits alone
