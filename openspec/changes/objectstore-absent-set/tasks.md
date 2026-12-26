# An object-store source names every gone object in each retraction — tasks

## 0. Approval

- [ ] 0.1 Owner (or judge) approves `proposal.md`, `design.md` and the spec delta. Hold: OPEN-Q proposal awaits owner approval

## 1. Tests (`processor/objectstore-source`; each fails on main unless marked a guard; each cites its scenario)

- [ ] 1.1 Two polls, `a` then `b` deleted, through a fake trigger sender: the second request's `Absent` is the literal
  `["a", "b"]` (D1 A).
- [ ] 1.2 One pass removing 300 keys signals once and causes one request naming all 300; a sender blocked on an
  earlier request has at most one call in flight (D1 A, D2 A). `handler/objectstore` tracker test: the move from
  `observed` to `gone` and the drop on re-listing happen in one step.
- [ ] 1.3 A sender that refuses once: the same set is sent again after the poll interval (fake clock), with no new
  pass, and with watch disabled (D2 A).
- [ ] 1.4 Start-up reconcile with a fake listing client holding owned documents `x` (gone) and `y` (listed), and a
  foreign-owner document `z`: the first request is `["x"]`; a later deletion of `y` sends `["x", "y"]` (D3 A). Second
  case: owned `u` is listed but unreadable at start-up (no token), then deleted before any successful read; the next
  completed pass sends a request naming `u`, and the listing client is called exactly once.
- [ ] 1.5 A listing client that fails, then one that reports truncation: no request is sent; the next attempt after
  the poll interval reconciles and sends (D3 A).
- [ ] 1.6 The sole gone key `a` returns: after the request naming `a` is accepted, the next pass ingests `a` and the
  sender makes an actual second send with a non-nil empty `Absent`, with no further poll or restart. A refusal of
  that send is retried with the current (still empty, non-nil) snapshot (D1 A, D2 A). Guard: an empty start-up set
  is sent as a non-nil empty `Absent` (existing JSON test kept).

## 2. Implementation

- [ ] 2.1 `handler/objectstore/changes.go`, `handler.go`: gone set, latest listed keys, `Reconcile`, and the
  once-per-pass signal (D1 A).
- [ ] 2.2 `processor/objectstore-source/component.go`: one sender worker with owed flag and retry timer (D2 A); watch
  delete events no longer retract; remove the incorrect "re-derived by the next pass" comment; growth shortcut per 2.4.
- [ ] 2.3 Start-up reconcile per D3 A, with injectable trigger sender and `prefixlist.Client`.
- [ ] 2.4 Disclosure (Q1 A): the `// shortcut:` comment at the snapshot that builds `Absent` names the ~10,000-key
  payload limit and #891; README § Source Types gains a note under the table that an `s3` source's staleness requests
  grow with the bucket's deletion history and stop past about 10,000 deleted objects, linking #891.
- [ ] 2.5 `go test -race ./processor/objectstore-source/ ./handler/objectstore/`, `task lint`, `task verify`.

## 3. Archive

- [ ] 3.1 After the approving review record, archive this change in a document-only commit.
