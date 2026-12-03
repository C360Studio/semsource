# MCP read-tool contract — tasks

Each unit lands as its own PR in milestone I order: #529 → #534 → #539. Every new or changed test carries a
`// spec:` citation of this change's requirement and asserts literal expected values. The change stays open until the
last unit (#539) archives it.

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval

## 1. Repository field and scoping (#529; D1, D2)

- [ ] 1.1 Test first: `entityid` returns the system segment of a 6-part ID and refuses anything else. Check:
  `go test -run TestSystemOf ./entityid/`.
- [ ] 1.2 Test first, then implement: code-context accepts `repository`; NL scope narrows to that system, symbol, path
  and prefix seeds from other systems are dropped, an unknown system or one beside a `scope` is 400 `invalid_request`
  with no graph request. Check: `go test -run 'TestRepositoryScope' ./processor/code-context/` (the three
  `fusion-gateway` scenarios).
- [ ] 1.3 Test first, then implement: the MCP gateway passes `repository` through, adds `repository` to every node
  and `graph_search` match, and surfaces the refusal as `isError`. Check:
  `go test -run 'TestRepository' ./processor/mcp-gateway/` (the two `mcp-gateway-contract` repository requirements).
- [ ] 1.4 Tool descriptions and ROADMAP beta.13 note. Check: `task lint`, `task spec:check`, `go test ./...`.

## 2. Direct dependents (#534; D3)

- [ ] 2.1 Test first, then implement: the code-context `dependents` verb over NATS and HTTP, ordering, paging,
  `tests: false`, `complete: false` past 2,000 edges (`// shortcut:`). Check:
  `go test -run 'TestDependents' ./processor/code-context/` and its integration test over a live graph-ingest
  (`go test -tags=integration -run TestDependents ./processor/code-context/`).
- [ ] 2.2 Test first, then implement: MCP `code_impact` takes `offset`, `limit`, `tests`; calls `impact` without
  relations plus `dependents`; returns `dependents` per seed. Check: `go test -run TestCodeImpactDependents
  ./processor/mcp-gateway/`.
- [ ] 2.3 File the SemEngine framework ask (issue only) for ordered, paged relations with handles on `Ref`, with
  mechanism, `engine_lens.go:484` evidence, reproduction and this workaround; link it from the PR.
- [ ] 2.4 Re-measure #534's `NewDecoder` case on a local stack over semengine: the four production callers appear on
  the first page. Check: recorded in the PR.

## 3. Result size and handles (#539; D4, D5)

- [ ] 3.1 Test first: against the pinned engine, a request whose `Want` names no facet returns nodes with name, kind,
  path, lines, fragment and handle and no body or relations. Check: `go test -run TestNodesOnlyWant
  ./processor/code-context/`.
- [ ] 3.2 Test first, then implement: `limit` (1–50) on `code_search`, `code_context` and `doc_context`; `bodies` on
  `code_search` and `doc_context` (default off). Check: `go test -run 'TestResultSize' ./processor/mcp-gateway/`.
- [ ] 3.3 Test first, then implement: the code lens routes a code-domain 6-part ID to prefix mode and the path
  decorator passes it through. Check: `go test -run 'TestHandleQuery' ./source/fusion/lens/code/
  ./processor/code-context/`.
- [ ] 3.4 File the SemEngine framework ask (issue only) for a documented nodes-only request (`// shortcut:` names it).
- [ ] 3.5 Re-measure #539's table on a local stack: reply bytes for the five search and doc queries. Check: recorded in
  the PR.

## 4. Archive

- [ ] 4.1 After #539's approving review record: archive this change in a document-only commit. Check:
  `task spec:check`.
