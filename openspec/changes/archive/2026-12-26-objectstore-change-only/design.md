# Design: change-only staleness requests for object-store sources

## Context

- The absent-set oracle (`processor/supersession/lifecycle.go` `livenessOracle`) answers "gone" for a named path and
  "present" for every other owned path; `decideLifecycleActionsNamed` then marks gone groups and, for present ones,
  clears ordinary markers and judges passages, keyframes, symbols and declarations.
- objectstore-source (`processor/objectstore-source/component.go`) builds `Absent` from `Tracker.Gone()`
  (`handler/objectstore/changes.go`): every owned key a completed listing stopped showing, plus what the start-up
  `Reconcile` adds from the graph. One sender, `runRetractions`, sends at start-up, on a gone-set signal, after a
  refusal, and, since #496, again while `goneMarked` finds a gone key's document unmarked (backoff to 16 intervals).
- Absent-set requests never merge in the staleness queue (`lifecycle_queue.go` `push`) and run in arrival order.
- Only objectstore-source sends `Absent` today; doc, config, AST and media sources send `RootPath`.

## Goals / Non-Goals

Goals: a request's size follows what changed and is not yet confirmed, not the deletion history; a deleted object is
marked and a returned one cleared across polls and restarts as today. Non-goals: other sources, queue merging,
persisting the tracker, passages a part-failed pass missed (#496 Q2).

## Decisions

### D1. Contract: `changes_only` plus `present` (recommended)

- **A (recommended):** `ChangesOnly bool json:"changes_only,omitempty"` and `Present []string json:"present,omitempty"`.
  A change-only request needs a non-nil `Absent`, an `Owner`, reason `file_deleted`, and no `RootPath` or `Deleted`;
  `Present` without `ChangesOnly`, or a path in both sets, is refused. Validation lives in `livenessOracle`, which
  the handler and the queued pass both call; a links-only request returns before it (`validateLifecycleRequest`), so
  `validateLinksOnly` refuses either field itself.
- **B:** infer the mode from `Present != nil`. An empty `present` would drop off the wire and the request would read
  as a full set, clearing every unnamed marker.

### D2. The change-only oracle (recommended)

- **A (recommended):** a path in `absent` is gone, one in `present` is present (ordinary markers clear as today;
  `source_removed` stays). A path in neither (compared after `unmarkedPath`) follows its document, the group's entity
  with a doc path and no chunk index: gone when it carries `file_deleted` or `path_missing` (`markMissing` adds only to
  unmarked entities), present when it carries neither, skipped when the group has none. So a passage a part-failed
  pass left unmarked beside its marked document, or marked beside its cleared one, heals on the next request, as the
  full-set mode does today. One function replaces the oracle for change-only requests.
- **B:** skip every unnamed group carrying `file_deleted` or `path_missing`. Those passages then stay wrong for good,
  since the start-up read and the confirm check look only at documents (specialist review W1).

### D3. Tracker: gone, to mark, to clear (recommended)

- **A (recommended):** `objectstore.Tracker` keeps `gone` (in memory, all known gone, used to see a return) and two
  outboxes under the same lock: `toMark` and `toClear`. `Settle`: a removed key joins `gone` and `toMark` and leaves
  `toClear`; a listed key in `gone` leaves `gone` and `toMark` and joins `toClear`. `Reconcile(docs)` takes each owned
  document's key and whether it carries a marker: unlisted and not known joins `gone`, and `toMark` when unmarked;
  listed and marked joins `toClear`. `Changes()` returns both sorted; `Confirm(batch, docs)` drops a `toMark` key
  whose document is marked or absent, and a `toClear` key whose document is absent or carries neither `file_deleted`
  nor `path_missing` (only those can clear; a sticky `source_removed` would never confirm), and reports whether it
  dropped any key and whether both outboxes are empty. It judges only the keys of `batch`, the accepted request, and
  drops one only while it is still owed in the same direction, so a key that moved since is judged later. `Reconcile`'s "marked" means the same two reasons.
  `gone` still grows, in memory only (about 1 MB per 10,000 keys).
- **B:** drop `gone` and detect returns from the graph on each pass. A graph read per poll.

### D4. Sender (recommended)

- **A (recommended):** one sender and one timer, as today. `sendGone` sends a bounded snapshot of `Changes()`
  (non-nil slices, at most 2,000 keys, marks before clears, Q1) as a change-only request and keeps it as the pending
  batch. The start-up request is sent even when empty: a bucket that sees edits but no deletions has no other pass to
  mark a shrunk object's leftover passages (specialist review B1). Later, with nothing to name, nothing is sent.
- While a batch awaits confirmation, a change only coalesces into the tracker: it may shorten the wait to one
  interval but never postpones or cancels the pending check (judge ruling on PR #896: under steady expiry a change
  arrives each poll, and cancelling the check would resend the same first 2,000 keys forever). The check calls
  `Confirm(batch, listing)`, then sends the next bounded snapshot of what is still outstanding, old and new. The wait
  resets to one interval on a change or a check that confirmed any key, and otherwise doubles to 16 intervals. A
  failed or truncated listing confirms nothing and checks again, as today.
- **B:** send nothing when empty, start-up included. Those passages stay live until the bucket loses an object.

## Risks / Trade-offs

- **A wrong `keep` clears a marker** the request never named. Tests pin: an unnamed marked document and its passages
  keep `file_deleted` in a change-only pass with an empty `absent`.
- **Confirmed before its pass ran.** The check can run before a queued pass and confirm a key on the state the pass
  had not yet changed (a mark then a quick return, or the reverse); if that pass then fails the change is lost until
  the next start, whose read repairs documents. Requests run in arrival order, so this needs a pass failure after an
  early check: accepted.
- **Accepted limits:** a document listing over 200,000 documents never reconciles or confirms (as today); a
  change-only request sent to an older staleness service would read as a full set, which needs a mixed-version
  deployment SemSource does not ship (one binary); the existing absent-set Requirement keeps its unnamed-paths
  sentence, overridden by the added Requirement because editing it would trip OpenSpec's length limit.

## Migration Plan

None. Old full-set requests keep their meaning; the first start after the upgrade sends only the documents whose
markers disagree with the listing, normally none.

## Open Questions

### Q1. One poll losing more than about 10,000 objects: fix or disclose? — owner chose A, fix (2026-12-26)

That request alone exceeds 1 MiB and is refused, and every resend carries the same set, so no later change in that
bucket is marked or cleared; a restart rebuilds the same set. An S3 expiry rule on a large bucket can delete that
many objects between two polls (specialist review W5). Today's code fails the same way.

- **A (recommended): fix** by sending at most 2,000 keys per request, marks before clears, the rest owed until the
  confirm check drops the sent ones (each check that confirms any key resets the wait). About +30 lines and one test.
- **B: disclose** in the README and a `// shortcut:` at the request builder.

Owner's answer, relayed unchanged by the coordinator (t167) on 2026-12-26: "#891: A".
