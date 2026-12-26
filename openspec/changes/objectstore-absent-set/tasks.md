# An object-store source names every gone object in each retraction — tasks

## 0. Approval

- [ ] 0.1 Owner (or judge) approves `proposal.md`, `design.md` and the spec delta. Hold: OPEN-Q proposal awaits owner approval

## 1. Tests (`processor/objectstore-source`; each fails on main unless marked a guard; each cites its scenario)

- [ ] 1.1 Two polls, `a` then `b` deleted, through a fake trigger sender: the second request's `Absent` is the literal
  `["a", "b"]` (D1 A).
- [ ] 1.2 A sender that blocks the first request while 300 delete events arrive: at most one call is in flight, and
  the next request names all 300 keys (D2 A).
- [ ] 1.3 A sender that refuses once: the same set is sent again after the poll interval (fake clock), with no new
  event (D2 A).
- [ ] 1.4 Start-up reconcile with a fake listing client holding owned documents `x` (gone) and `y` (listed), and a
  foreign-owner document `z`: the first request is `["x"]`; a later deletion of `y` sends `["x", "y"]` (D3 A).
- [ ] 1.5 A listing client that fails, then one that reports truncation: no request is sent; the next attempt after
  the poll interval reconciles and sends (D3 A).
- [ ] 1.6 A gone key listed again leaves the set; the next request omits it (D1 A). Guard: an empty start-up set is
  sent as a non-nil empty `Absent` (existing JSON test kept).

## 2. Implementation

- [ ] 2.1 `processor/objectstore-source/component.go`: gone set, owed flag and one sender worker per D1 A and D2 A;
  remove the per-key send and the incorrect "re-derived by the next pass" comment. Shortcut comment for growth.
- [ ] 2.2 Start-up reconcile per D3 A, with injectable trigger sender and `prefixlist.Client`.
- [ ] 2.3 `go test -race ./processor/objectstore-source/ ./handler/objectstore/`, `task lint`, `task verify`.

## 3. Archive

- [ ] 3.1 After the approving review record, archive this change in a document-only commit.
