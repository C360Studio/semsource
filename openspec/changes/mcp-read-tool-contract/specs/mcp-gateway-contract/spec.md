## ADDED Requirements

### Requirement: A read-tool result names each node's repository

Every node returned by `code_search`, `code_context`, `code_impact` and `doc_context`, every `code_impact` dependent,
and every `graph_search` match SHALL carry a `repository` field whose value is the system segment of its entity ID,
the same value the read tools' `repository` argument takes. The gateway SHALL derive it from the node's own handle or
ID and SHALL NOT omit it for a node that has one.

#### Scenario: Nodes from two repositories are told apart

- **GIVEN** an instance indexing `github-com-c360studio-semengine` and `github-com-c360studio-semsparql`, each with a
  file `reader/reader.go`
- **WHEN** `code_search` returns a node from each
- **THEN** one node carries `"repository": "github-com-c360studio-semengine"` and the other
  `"repository": "github-com-c360studio-semsparql"`, and both carry `"path": "reader/reader.go"`

#### Scenario: A graph_search match names its repository

- **WHEN** `graph_search` returns a match with ID `acme.semsource-1a2b3c.github-com-acme-svc.golang.function.Start`
- **THEN** the match carries `"repository": "github-com-acme-svc"`

### Requirement: A read tool can be scoped to one repository

`code_search`, `code_context`, `code_impact` and `doc_context` SHALL accept an optional `repository` argument. When it
is given, every seed the answer starts from SHALL belong to that repository, whatever the resolve mode; dependents
and relations SHALL still be reported from every repository. A `repository` that names no configured source system
SHALL return a tool error (`isError: true`) whose text lists the configured systems, and SHALL NOT be retried as
transient.

#### Scenario: An exact name is answered from one repository

- **GIVEN** `Start` is a method in both `github-com-acme-gateway` and `github-com-acme-engine`
- **WHEN** `code_context` is called with `{"query": "Start", "repository": "github-com-acme-engine"}`
- **THEN** every returned node carries `"repository": "github-com-acme-engine"`

#### Scenario: A dependent in another repository is still listed

- **GIVEN** `github-com-acme-app` calls `NewDecoder` declared in `github-com-acme-engine`
- **WHEN** `code_impact` is called with `{"query": "NewDecoder", "repository": "github-com-acme-engine"}`
- **THEN** the dependents include the caller with `"repository": "github-com-acme-app"`

#### Scenario: An unknown repository is refused

- **WHEN** `doc_context` is called with `{"query": "flake policy", "repository": "github-com-acme-nope"}`
- **THEN** the result has `isError: true` and its text names every configured source system

### Requirement: code_impact lists every direct dependent in pages, production before tests

`code_impact` SHALL accept optional `offset` (default 0), `limit` (default 25, 1–100) and `tests` (default `true`)
arguments, and SHALL return for each resolved seed a `dependents` list as the `fusion-gateway` requirements "The code
lens lists a symbol's direct dependents" and "Dependents are listed production first, in pages" define it; its
`limit` pages dependents, not nodes. The nodes of a `code_impact` result SHALL NOT carry `relations`.

#### Scenario: Production callers come first

- **GIVEN** `NewDecoder` has 12 test callers and 4 production callers
- **WHEN** `code_impact` is called with `{"query": "NewDecoder", "limit": 5}`
- **THEN** the first 4 dependents have `"test": false`, the fifth has `"test": true`, `total` is 16 and `next_offset`
  is 5

#### Scenario: Tests can be left out

- **WHEN** the same call is made with `"tests": false`
- **THEN** 4 dependents are listed, `total` is 4, and `next_offset` is absent

### Requirement: A search caller chooses the result size

`code_search` and `doc_context` SHALL return nodes without `body` unless called with `"bodies": true`; such a node
SHALL still carry its name, kind, path, lines or fragment, handle and repository. `code_search`, `code_context`
and `doc_context` SHALL accept `limit` from 1 to 50, defaulting to 20, and return at most `limit` nodes; a value
outside the range SHALL be a tool error.

#### Scenario: A search returns headings by default

- **WHEN** `doc_context` is called with `{"query": "can a PR merge while a known flake issue is open"}`
- **THEN** at most 20 nodes return, none carries `body`, and each carries `path`, `fragment`, `handle` and `repository`

#### Scenario: A limit and bodies are honoured

- **WHEN** `code_search` is called with `{"query": "rule deadline timer re-arm", "limit": 3, "bodies": true}`
- **THEN** at most 3 nodes return and each carries `body`

#### Scenario: A limit outside the range is refused

- **WHEN** `code_search` is called with `"limit": 0` or `"limit": 51`
- **THEN** the result has `isError: true`

### Requirement: A handle answers its one node

A node's handle passed as `query` to `code_context` or `doc_context` SHALL answer that one entity with its body.

#### Scenario: A code handle is followed to its body

- **GIVEN** a `code_search` node with handle `acme.semsource-1a2b3c.github-com-acme-svc.golang.function.Start`
- **WHEN** `code_context` is called with that handle as `query`
- **THEN** exactly one node returns, with that handle and its verbatim body
