# Status reports whether doc-to-code links have landed — tasks

## 0. Approval

- [x] 0.1 Judge approved `proposal.md`, `design.md` and the spec delta at sha256:f8a3c4ef0830 (PR #693, after a
  No at sha256:a7153b6dda0a).

## 1. Staleness service (D1, D3)

- [x] 1.1 Under the existing `linksOwed.mu`, a `snapshot` reports `retrying` (owed, `retryAt` set), `pending` (owed)
  or the one retained idle outcome: `none_requested` on Start, `gave_up` where `tick` reports the stop, `reconciled`
  where `covered` leaves nothing owed; a new admission takes precedence. Fixed reason strings; no stored error, no
  extra flags. Premise: `processor/supersession/links_deadlines.go:17-34`, `:91`, `:128`, `:173`. Check: fake-clock
  tests for each transition, including stop → `gave_up` → accepted request → `pending` (not `reconciled`) →
  covered → `reconciled`.
- [x] 1.2 Serve `graph.lifecycle.links.status` (request/reply) from the snapshot; add it to `RequestSubjects` and the
  component's ports. Premise: `processor/supersession/component.go:250-275`, `:513`. Check: handler test; subject
  ownership guard passes.

## 2. Sources indexed once (D2)

- [x] 2.1 `sourcestatus.Report` gains `doc_links,omitempty`; `linkvis.Waiter` reports `awaiting` → `requested` /
  `gave_up` (bound passed, settlement failed) through a callback, and the AST and doc sources publish a report on
  each change. Premise: `internal/sourcestatus/report.go:21`, `internal/linkvis/linkvis.go:174-239`. Check: linkvis
  tests for each outcome; a watched source's report carries no `doc_links`.

## 3. Status fold (D3)

- [x] 3.1 `handleStatus` adds `doc_links` from the fold in design D3, with the readiness timeout. Premise:
  `processor/source-manifest/component.go:830-862`. Check: table test over the fold's five rows, literal expected
  states, including a source's `gave_up` held while another source's pass succeeds; HTTP and MCP parity test.

## 4. Repro on the relationship corpus

- [x] 4.1 The chain, tested per link rather than in one multi-component stack: the staleness service reads
  `retrying` while the index is behind and the passage has no link, and `reconciled` only once the retry writes it
  (`TestLinksStatusFollowsTheIndexLag`); a stop reads `gave_up` and a later request `pending` until covered
  (`TestLinksStatusAfterTheStop`); a frozen doc source reports `awaiting` while it waits and publishes `requested`
  when accepted (`TestIntegration_FrozenDocSeedAsksForLinksOnceVisible`); the fold over both, on HTTP
  (`TestDocLinksFold`, `TestHTTPStatusCarriesDocLinks`) and MCP (`TestIntegration_SourceStatusMergesSignals`).
  Each fails on main (no snapshot, no `doc_links`). The end-to-end check on a real stack is 5.3.

## 5. Scorecard and docs

- [x] 5.1 `scripts/scorecard/run.sh` and `inventory-lib.sh` also wait for `doc_links.state` in
  `reconciled`/`none_requested`; `run.sh` fails on `gave_up`; an image without `doc_links` is gated as before.
  Premise: `scripts/scorecard/run.sh:43-57`. Check: `task ui:image:release:test`, `scripts/scorecard/test-matcher.sh`.
- [x] 5.2 The regrade recipe drops `linked` (scorecard README / next recipe); README readiness note, MCP quickstart,
  and `ReadinessNote` name `doc_links`, and say that `none_requested` says nothing about
  ordinary (watched or swept) passes.
- [x] 5.3 R07 correct at the harness gate on the relationship corpus: a fresh store on an image built from 248d541,
  this head's `run.sh`, and no log-based wait. The gate held on `doc_links: pending` for 50 s after `index.ready`,
  then passed; relationship 4/7 with R07 `correct` (evidence comment on PR #693, 2026-12-13).

## 6. Archive

- [x] 6.1 Archive the change after the approving review record (round-2 APPROVE at 185a58f).
