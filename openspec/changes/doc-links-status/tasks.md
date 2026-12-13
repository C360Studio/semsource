# Status reports whether doc-to-code links have landed — tasks

## 0. Approval

- [ ] 0.1 Owner approves `proposal.md`, `design.md` and the spec delta.
  Hold: OPEN-Q proposal awaits owner approval

## 1. Staleness service (D1, D3)

- [ ] 1.1 Under the existing `linksOwed.mu`, a `snapshot` reports `retrying` (owed, `retryAt` set), `pending` (owed)
  or the one retained idle outcome: `none_requested` on Start, `gave_up` where `tick` reports the stop, `reconciled`
  where `covered` leaves nothing owed; a new admission takes precedence. Fixed reason strings; no stored error, no
  extra flags. Premise: `processor/supersession/links_deadlines.go:17-34`, `:91`, `:128`, `:173`. Check: fake-clock
  tests for each transition, including stop → `gave_up` → accepted request → `pending` (not `reconciled`) →
  covered → `reconciled`.
- [ ] 1.2 Serve `graph.lifecycle.links.status` (request/reply) from the snapshot; add it to `RequestSubjects` and the
  component's ports. Premise: `processor/supersession/component.go:250-275`, `:513`. Check: handler test; subject
  ownership guard passes.

## 2. Sources indexed once (D2)

- [ ] 2.1 `sourcestatus.Report` gains `doc_links,omitempty`; `linkvis.Waiter` reports `awaiting` → `requested` /
  `gave_up` (bound passed, settlement failed) through a callback, and the AST and doc sources publish a report on
  each change. Premise: `internal/sourcestatus/report.go:21`, `internal/linkvis/linkvis.go:174-239`. Check: linkvis
  tests for each outcome; a watched source's report carries no `doc_links`.

## 3. Status fold (D3)

- [ ] 3.1 `handleStatus` adds `doc_links` from the fold in design D3, with the readiness timeout. Premise:
  `processor/source-manifest/component.go:830-862`. Check: table test over the fold's five rows, literal expected
  states, including a source's `gave_up` held while another source's pass succeeds; HTTP and MCP parity test.

## 4. Repro on the relationship corpus

- [ ] 4.1 Integration test: a frozen doc source and AST source on a fresh store, index held behind: status reads
  `pending`/`retrying` after `phase: ready`, then `reconciled` once the pass succeeds, and only then does the
  passage carry its link. Fails on main (no `doc_links` key).

## 5. Scorecard and docs

- [ ] 5.1 `scripts/scorecard/run.sh` also waits for `doc_links.state` in `reconciled`/`none_requested`, fails on
  `gave_up`. Premise: `scripts/scorecard/run.sh:43-57`. Check: `task ui:image:release:test`.
- [ ] 5.2 The regrade recipe drops `linked` (scorecard README / next recipe); README readiness note, MCP quickstart,
  and `ReadinessNote` name `doc_links`, and say that `none_requested` says nothing about
  ordinary (watched or swept) passes.
- [ ] 5.3 R07 correct at the harness gate on the relationship corpus (owner-scheduled run on the mini; needs the
  measurement slot).

## 6. Archive

- [ ] 6.1 Archive the change after the approving review record.
