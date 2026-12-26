# An object-store source sends a retraction again until the graph shows it — tasks

## 0. Approval

- [ ] 0.1 Owner (or judge) approves `proposal.md`, `design.md` and the spec delta, (Q1 and Q2 answered by the owner 2026-12-26).
  Hold: OPEN-Q proposal awaits owner approval

## 1. Tests (`processor/objectstore-source`; each fails on main; each cites its scenario)

- [ ] 1.1 Gone key `a` accepted; the fake listing shows `a`'s owned document unmarked at the first check (fake clock):
  the sender sends `["a"]` again; at the next check the listing shows it marked and nothing more is sent, including
  after later timer fires (D1, D2).
- [ ] 1.2 Check waits double from one poll interval to the 16-interval cap, and reset on a new gone-set change (D2).
- [ ] 1.3 A gone key with no document in the graph, and one whose document carries any marker, are confirmed; a
  foreign-owner document at the same key does not count (D1).
- [ ] 1.4 A failed and a truncated check listing send nothing; the next check runs (D1).

## 2. Implementation

- [ ] 2.1 `processor/objectstore-source/component.go`: `confirming` state and backoff timer in `runRetractions`; a
  check that lists documents (shared with `reconcileGone`'s listing, without merging into the tracker) (D1, D2).
- [ ] 2.2 Replace the #449 accepted-limit sentence in the code comments with this behaviour; disclose the missed-passage
  limit (Q2 A) as a `// shortcut:` at the check and one line in the object-store docs.

## 3. Verify and land

- [ ] 3.1 `task verify`, `go test -race ./processor/objectstore-source/...`, `scripts/ateam mutate` on the check.
- [ ] 3.2 Archive this change in a document-only commit after the approving review record.
