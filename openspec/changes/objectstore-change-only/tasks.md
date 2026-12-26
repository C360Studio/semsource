# Change-only staleness requests for object-store sources — tasks

## 0. Approval

- [ ] 0.1 Owner (or judge) approves `proposal.md`, `design.md` and the
  spec deltas, with design.md Q1 answered.

## 1. Tests (each fails on main; each cites its scenario)

- [x] 1.1 `processor/supersession`: a change-only pass with an empty `absent` keeps an unnamed `file_deleted` document
  and its passages marked, leaves an unmarked document unmarked, marks a vanished passage of it, marks a named absent
  path and clears a named present one (`source_removed` kept); an unnamed path's passages follow their document's
  marker both ways; a group with no document is untouched (D2).
- [x] 1.2 `processor/supersession`: refusals: `present` without `changes_only`, a path in both, `changes_only` with nil
  `absent`, with `root_path`, with `deleted`, without owner, with another reason, links-only with either field; a
  full-set request unchanged (D1).
- [x] 1.3 `handler/objectstore`: `Settle`, `Reconcile` and `Confirm` move keys between gone, to-mark and to-clear as
  D3 states, including a key that returns before it is confirmed marked, a key that moves outbox between the snapshot
  and `Confirm`, and a `source_removed` document.
- [x] 1.4 `processor/objectstore-source`: a request names only unconfirmed keys; a confirmed key is not named again;
  the start-up request is sent empty, later empty sends are not; start-up names an unmarked unlisted document and a
  marked listed one only; 5,000 gone keys go out as 2,000-key requests as each confirms (Q1 A); with a fake clock,
  a later-sorting deletion arriving before each check deadline and every pass marking its batch, the original 5,000
  drain while changes continue, and a change never postpones the pending check (D4);
  existing retraction, reconcile and confirm tests updated to the change-only wire shape (D4).

## 2. Implementation

- [x] 2.1 `graph/lifecycle.go`: `ChangesOnly`, `Present`, doc comments (D1).
- [x] 2.2 `processor/supersession/lifecycle.go`: validation in `livenessOracle`, and the links-only refusal in
  `validateLinksOnly`; the change-only oracle in `decideRequest` and the per-path loop (D1, D2).
- [x] 2.3 `handler/objectstore/changes.go` and `handler.go`: outboxes, `Changes`, `Confirm`, `Reconcile` with markers
  (D3).
- [x] 2.4 `processor/objectstore-source/component.go`: change-only request, skip empty sends, confirm per key;
  apply the 2,000-key cap; replace the #891 `// shortcut:`; README note (D4, Q1).

## 3. Verify and land

- [x] 3.1 `task verify`, `go test -race ./processor/supersession/... ./processor/objectstore-source/... ./handler/objectstore/...`,
  `scripts/ateam mutate` on the `keep` branch and `Confirm`.
- [x] 3.2 Review round 1 (REQUEST CHANGES at d8724ed): `Tracker.Reconcile` holds a file-marked owned key gone when
  a running poll already recorded it, so the completed listing that shows the restored object queues its clear;
  regression test for both orderings with an unchanged poll and confirmation, and `ownedDocs` pinned for
  `file_deleted`/`path_missing`.
- [ ] 3.3 Archive this change in a document-only commit after the approving review record.
