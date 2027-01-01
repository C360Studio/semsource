# Tasks: the workbench runs every agent read tool

## 0. Approval

- [ ] 0.1 Approve `proposal.md`, `design.md` and the spec deltas. Hold: OPEN-Q proposal awaits owner approval

## 1. Part 1: run the tools and show the reply (pull request #966, "Addresses #925")

- [ ] 1.1 `queries.agent_tools` in `workbench_capabilities.go:184`. Proof: `workbench_capabilities_test.go`, and a test in
  `cmd/semsource` that the advertised path is the mounted one (`run.go:778`).
- [ ] 1.2 MCP client in `ui/src/lib/api`: session, SSE reply, tool error, protocol error, cancel, `DELETE`, refusal of a
  seventh name before any request. Proof: unit tests on responses recorded from the real handler.
- [ ] 1.3 Form from `inputSchema`: the six real schemas, recorded; nullable types; omitted against false; whole numbers; required inputs.
- [ ] 1.4 Reply view and limits sentences. Proof: a test walks each recorded reply and finds every field name and value on
  the page, an unknown field and markup in a body included. A 2,000-change, 512 KiB `code_changes` reply stays usable.
  Also: both missing-body sentences kept from `SearchPanel.test.ts:579`, and a `code_changes` reply without `truncated`
  that has `omitted_bodies: 2` and `failed_bodies: 1`, each explained on its own.
- [ ] 1.5 `SearchPanel.svelte` uses 1.2 to 1.4; `searchCode` and its tests go. #475's keep-results tests still hold.
- [ ] 1.6 With `agent_tools` ready and an index not ready, the panel names each such index with its supplied reason and a run is
  sent; the graph panel refuses while `graph_projection` is not ready. A building index has no reason of its own (`readiness.go:43`), only an unavailable or
  disabled one does, so the reason then comes from a query entry that names that index. Proof: unit tests with one and
  with two lagging indexes, and the file-save browser test.
- [ ] 1.7 Browser tests: one call per tool, an error reply, an index that is behind; keyboard use and the accessibility scan.
- [ ] 1.8 Container test (`test/ui/ui-profile.spec.mjs:319`): one call per tool through Caddy against the real backend.
- [ ] 1.9 `README.md`'s workbench text and the `source-workbench` Purpose.
- [ ] 1.10 UI format, lint, type check, unit and browser tests; focused Go tests; `scripts/ateam test-spec --base origin/main`;
  each rule mutated to show that a test fails without it.

## 2. Part 2: open a result in the graph view (second pull request, "Closes #925")

- [ ] 2.1 Full IDs on request: `trimReply` and `trimDependents` return the map (`short_id.go:153`), and the request reaches
  `fusionQuery`, `fusionSend` and `searchQuery` (`query_tools.go`). Proof: with the request every shortened ID maps to its source ID, two
  repositories with one short ID included; without it the result has no `_meta` and the same text.
- [ ] 2.2 `/doc-context/context` with `want: ["graph"]` and a passage or dependency ID returns that one entity's graph: an
  integration test, before any UI work relies on it. If it does not, stop and bring D5 back to the owner.
- [ ] 2.3 "Open in graph" in the reply view and the graph panel. Proof: unit and browser tests for a code, a passage, a
  `graph_search` and a `code_changes` result; no button for a commit, a folder or a short ID without a map; the graph
  not ready; `doc_context` partial; a shown graph kept until the document's reply.
- [ ] 2.4 The `source-workbench` Purpose names both graph routes. The checks of 1.10 again.

## 3. Archive

- [ ] 3.1 Archive the change after the second pull request's approving review record.
