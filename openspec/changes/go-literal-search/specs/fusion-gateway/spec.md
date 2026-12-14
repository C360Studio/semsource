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

#### Scenario: Exact verbs ignore literals

- **GIVEN** only literals hold `graph.query.entity`
- **WHEN** an agent calls `code_context` or `code_impact` with that query
- **THEN** the answer is a miss, as before

#### Scenario: Literals stay out of ranking text

- **GIVEN** the text suffixes graph-lexical, graph-embedding and graph-clustering are configured with
- **WHEN** any literal predicate is matched against them
- **THEN** none selects it, and no literal predicate is a label or alias predicate
