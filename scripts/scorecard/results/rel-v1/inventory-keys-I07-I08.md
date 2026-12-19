# Inventory questions I07 and I08: answer keys (rel-v1)

Two questions whose answer is half Go and half TypeScript or Svelte (#679). Set version 2006 of
[`inventory-rel.json`](../../inventory-rel.json). **Pins** are the same as for
[I02–I06](inventory-keys-I02-I06.md), so I01–I06 are unchanged. Both keys were written from the pinned trees and
committed before any SemSource answer to these questions was read. Tests and `ui/e2e` are never graded.

**Naming rule.** A TypeScript or Svelte entry is the outermost named function holding the use, so a poll inside
`createRunStatusStore` is credited to that function. A span takes in the doc comment right above a declaration.

## I07: the `/graph/triples` route

**Question:** What in semteams' UI (ui/src) reads GET /graph/triples, which semengine Go code registers, validates and answers that route, and which semengine spec governs it?

| Id | Repository | Entry | Span |
| --- | --- | --- | --- |
| T1 | semteams | `getTriples`: the browser client: builds the query and fetches TRIPLES_ENDPOINT | `ui/src/lib/services/runStatusApi.ts:23-55` |
| T2 | semteams | `createRunStatusStore`: polls it for the run pause markers (lines 216-221, 234) | `ui/src/lib/stores/runStatus.svelte.ts:198-321` |
| T3 | semteams | `createControlsStore`: reads one loop entity per control candidate (line 124) | `ui/src/lib/stores/controlsStore.svelte.ts:58-272` |
| T4 | semteams | `read`: reads the firing run and each control loop (line 52) | `ui/src/lib/services/controlEvidence.ts:50-64` |
| T5 | semteams | `refresh`: the Svelte panel: reads the run entity (line 36) | `ui/src/lib/components/board/RunEvidencePanel.svelte:21-59` |
| T6 | semteams | `createReader`: the UI server: fetches the route itself, not through getTriples (line 116) | `ui/src/lib/server/work/overlays.ts:110-133` |
| G1 | semengine | `prepareFullMux`: registers the route (line 239) | `service/service_manager_http.go:233-253` |
| G2 | semengine | `handleGraphTriples`: the registered handler | `service/graph_triples_http.go:123-126` |
| G3 | semengine | `serveGraphTriples`: answers the request: method, parameters, query, JSON | `service/graph_triples_http.go:141-191` |
| G4 | semengine | `parseTripleQueryParams`: validates subject, predicate, object and limit | `service/graph_triples_http.go:51-103` |
| G5 | semengine | `queryGraphTriples`: opens ENTITY_STATES for the handler | `service/graph_triples_http.go:128-139` |
| G6 | semengine | `scanGraphTriples`: reads, sorts, filters and limits the triples | `service/graph_triples_http.go:193-252` |
| D1 | semengine | `/graph/triples answers a sorted`: the five /graph/triples requirements; one is enough | `openspec/specs/operator-surface/spec.md:138-192` |

T2 to T5 are all of `getTriples`' callers outside tests. T6 does not call it. The two halves are joined only by the route
string. semteams at this pin still builds against SemStreams (`go.mod:6`), so the link is by contract, not by import:
semengine serves the route its UI reads. semteams' `testkit.ts` fakes the route for tests and is not an entry, nor are
semengine's `doc.go`, `docs/contract.md` and `service/README.md`, which describe the route but are not specs.

## I08: the `agent.run.approval-pending` marker

**Question:** In semteams, which Go code declares, writes and checks the agent.run.approval-pending run marker, which UI code reads it, and which ADR decides it?

| Id | Repository | Entry | Span |
| --- | --- | --- | --- |
| M1 | semteams | `predicates`: the vocabulary row that declares the predicate | `cmd/semteams/vocab/vocab.go:161-165` |
| M2 | semteams | `MarkerApprovalPending`: the constant | `cmd/semteams/approvalpause/pauser.go:16-18` |
| M3 | semteams | `HandlePending`: stamps the marker when a gate opens (line 101) | `cmd/semteams/approvalpause/pauser.go:85-103` |
| M4 | semteams | `approvalPredicates`: names it in the projection contract | `cmd/semteams/approvalpause/projection.go:58-60` |
| M5 | semteams | `approvalFacts`: reads the stored pairs and builds the new fact (lines 208, 244) | `cmd/semteams/approvalpause/projection.go:194-267` |
| M6 | semteams | `sameApprovalFacts`: checks the write receipt against it (line 281) | `cmd/semteams/approvalpause/projection.go:278-304` |
| U1 | semteams | `deriveRunStatuses`: derives which runs wait for approval (line 105) | `ui/src/lib/stores/runStatus.svelte.ts:86-196` |
| U2 | semteams | `createRunStatusStore`: polls the predicate (line 216) | `ui/src/lib/stores/runStatus.svelte.ts:198-321` |
| D1 | semteams | `Decision and framework alignment`: ADR-029's 2026-10-01 addendum | `docs/adr/029-product-shell-wiring.md:165-202` |

Traps: `docs/adr/053-adoption-plan.md` names the marker under a retired spelling, `agent.run.approval_pending`, and is
not an entry. `stampRunMarker` gets the predicate as an argument and compares it with another constant.
`deriveGraphRunHealthFacts` is handed the triples but never looks at this predicate. Rule 12's JSON keys on
`agent.run.approval-outstanding`. The subject `agent.approval_pending.>` is a different thing.
