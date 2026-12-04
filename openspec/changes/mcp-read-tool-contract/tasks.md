# MCP read-tool contract — tasks

Each unit lands as its own PR in milestone I order: #529 → #534 → #539. Every new or changed test carries a
`// spec:` citation of this change's requirement and asserts literal expected values. The change stays under
`openspec/changes/` across those PRs so their tests can cite it; #539 archives it (4.1).

## 0. Approval

- [x] 0.1 Proposal and design approved by the judge.

## 1. Repository field and scoping (#529; D1, D2)

- [x] 1.1 Test first, then implement: code-context accepts `repository`; NL scope narrows to that system; symbol
  candidates are filtered by system before the 40-candidate cut on both the search and the answer engine, keeping
  folded matches for search and the byte-exact check for answer verbs (the 41st-`Start` context case and the scoped
  search case on the same fixture); path and prefix seeds keep to the system; an unknown system or one beside a
  `scope` is 400 `invalid_request` with no graph request. Check: `go test -run 'TestRepositoryScope'
  ./processor/code-context/` (the five repository scenarios in `fusion-gateway`).
- [x] 1.2 Test first, then implement: the MCP gateway passes the `repository` argument through, adds `repository` from
  `message.ParseEntityID(...).System` to every node with a handle and every `graph_search` match (dependents' values
  come from code-context, 2.1), and surfaces the refusal as a permanent `isError`. Check: `go test -run
  'TestRepository' ./processor/mcp-gateway/` (the two `mcp-gateway-contract` repository requirements).
- [x] 1.3 Tool descriptions and ROADMAP beta.13 note. Check: `task lint`, `task spec:check`, `go test ./...`.
- [x] 1.4 Review round 1 on #550: an explicit empty `repository` is kept apart from an omitted one through both
  code-context decoders and the MCP forwarder, and is refused as an unknown repository before any read. Check: `go
  test -run TestRepositoryScope_RefusedBeforeAnyRead ./processor/code-context/`, `go test -run
  TestRepositoryArgument ./processor/mcp-gateway/`, `go test -tags=integration -run
  TestIntegration_RepositoryScopedTools ./processor/mcp-gateway/`.
- [x] 1.5 Review round 1 on #550: a scoped code path filters its basename candidates by system before hydrating
  them, so an unreadable file in another system cannot fail it, while one inside the system still does. Check: `go
  test -run TestRepositoryScope_PathAndPrefixKeepToTheSystem ./processor/code-context/`.
- [x] 1.6 Review round 2 on #550: an explicit JSON `null` `repository` on the direct HTTP and NATS routes is refused
  as an unknown repository before any read; an omitted key still answers unscoped. Check: `go test -run
  TestRepositoryScope_RefusedBeforeAnyRead ./processor/code-context/`.

## 2. Direct dependents (#534; D3)

- [x] 2.1 Test first, then implement: an impact request carrying a `dependents` page enriches each returned seed with
  one incoming neighbors read over the impact predicates and hydration of the distinct sources in batches of at most
  50 IDs; order, paging, `complete: false` on
  damage, a failed neighbors read with zero entries, or a source that does not hydrate; each entry's `repository`; a
  production caller past edge 2,000 on the first page; an impact request without a page byte-unchanged (the MODIFIED
  "Successful fusion semantics" scenario). Check: `go test -run 'TestImpactDependents' ./processor/code-context/` and
  `go test -tags=integration -run 'TestImpactDependents|TestIntegration_(ImpactDependents|DocsImpact)'
  ./processor/code-context/`.
- [x] 2.2 Test first, then implement: MCP `code_impact` takes `offset` and `limit`, sends a page with `want: [body,
  impact]`, and returns the dependents. Check: `go test -run TestCodeImpactDependents ./processor/mcp-gateway/` (the
  "Impact names its dependents" MCP scenario and the `code_impact` requirement).
- [x] 2.3 Re-measure #534 on a local stack over semengine: `NewDecoder`'s four production callers are on the first
  page, and the first-page latency of the symbol with the most direct dependents. Check: recorded in the PR.

## 3. Result size and handles (#539; D4, D5)

- [x] 3.1 Test first, then implement: `limit` (1–50) and `bodies` on `code_search` and `doc_context`; headings request
  `want: [body]` alone, omit `body` at MCP and keep every truncation and failure signal; body scenarios hold on
  successful hydration and keep `body_reason` otherwise. Check: `go test -run 'TestResultSize'
  ./processor/mcp-gateway/`.
- [x] 3.2 Test first, then implement: a full code or docs handle resolves as one exact seed under the `repository`
  scope (the `StartAll` and `-10` neighbours are not seeds, an absent handle is a miss); partial-prefix and path
  queries unchanged. Check: `go test -run 'TestHandleSeed' ./source/fusion/lens/... ./processor/code-context/`.
- [x] 3.3 Test first, then implement: a bare exact handle to `doc_context` requests the passage body without `bodies`,
  and keeps `body_reason` when the body does not load. Check: `go test -run 'TestDocHandleBody'
  ./processor/mcp-gateway/`.
- [x] 3.4 Re-measure #539's table on a local stack: reply bytes for the five search and doc queries. Check: recorded
  in the PR.
- [x] 3.5 Review round 1 on #553: every full docs handle, a config handle included, resolves exactly before the nl
  fallback (the docs lens routes it to prefix; `handleSeedClient` answers a handle in every resolve mode, marked
  deterministic); paths and partial prefixes keep their routes; present, absent and other-repository config handles
  at the component boundary. Check: `go test -run 'TestHandleSeed' ./source/fusion/lens/docs/
  ./processor/code-context/`.
- [x] 3.6 Review round 1 on #553: an explicit `bodies: false` wins over the passage-handle default (headings, with
  `body_reason` kept); `true` and omission return the body. Check: `go test -run TestDocHandleBody
  ./processor/mcp-gateway/`.

## 4. Archive

- [ ] 4.1 After #529, #534 and #539 are complete and #539's approving review record is posted: archive this change in
  a document-only commit that applies the deltas to the canonical specs, ticks every task, and passes `task
  spec:check` before auto-merge is armed.
