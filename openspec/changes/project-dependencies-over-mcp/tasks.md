# Tasks: an agent can ask what a project depends on

## 0. Approval

- [ ] 0.1 Approve `proposal.md`, `design.md` and the spec deltas. Hold: OPEN-Q proposal awaits owner approval

## 1. The listing

- [ ] 1.1 `dependencies_of` on `GraphSearchInput` (`processor/mcp-gateway/query_tools.go:82`), `query` optional, both or
  neither refused. Proof: a tool-call test for each of the three cases, and `query` alone byte for byte as before.
- [ ] 1.2 Find the project and its manifest (D2), in a new file beside `dependency_rows.go`, reusing `prefixlist.All`,
  `isStale` and `isMajorVersion`. Premise: `handler/cfgfile/entities.go:39`, `:530`. Proof: entities made by the real
  `cfgfile` handler from a `go.mod`, `package.json`, `pom.xml` with a module, `build.gradle`, plus negative cases for standalone scripts and Dockerfiles, served through the gateway's `requestFn`; the same name in two repositories; a stale project.
- [ ] 1.3 Rows, totals, limits and notes (D3, D4). Premise: edges at `entities.go:111`, `:224`, `:422`, `:601`. Proof: one test per
  scenario of the three requirements, expected values written as literals. Cover a cut scan, a missing Go target, mismatched manifest and project edges in each direction, a dependency named by both but marked stale, and a miss during ingest.
- [ ] 1.4 One integration test through the real `graph-ingest` listing and batch read. It needs a container, so it runs in CI.

## 2. What the agent and the reader see

- [ ] 2.1 The tool description and argument text; raise `toolsListBudgetBytes` (`schema_budget_test.go`) from 11,264 to 12,288 with the
  measured breakdown in its comment.
- [ ] 2.2 Regenerate the workbench's recorded tool list (`workbench_exchange_test.go`) and run its tests: the form must
  offer the new argument and allow a run without `query`.
- [ ] 2.3 `docs/integration/mcp-quickstart.md`, the `graph_search` row: the argument, and what a Gradle list leaves out.
- [ ] 2.4 Before handing off ready: `task lint`, `task spec:check`, `scripts/ateam test-spec --base origin/main`.

## 3. Archive

- [ ] 3.1 Archive the change after the approving review record.
