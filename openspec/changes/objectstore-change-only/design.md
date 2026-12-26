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
  `Present` without `ChangesOnly`, or a path in both sets, is refused. Validation lives in `livenessOracle`, which the
  handler and the queued pass both call.
- **B:** infer the mode from `Present != nil`. An empty `present` would drop off the wire and the request would read
  as a full set, clearing every unnamed marker.

### D2. The change-only oracle (recommended)

- **A (recommended):** `decideRequest` gets a `keep(path)` predicate, non-nil only for change-only requests: true for a
  path in neither set. A group whose `keep` is true is skipped when any entity carries `file_deleted` or
  `path_missing`, and otherwise judged present. A path in `absent` is gone, one in `present` is present (its ordinary
  markers clear as today; `source_removed` stays). One branch in the per-path loop.
- **B:** skip every unnamed group. Simpler to state, but a shrunk object's passages are then judged only by a pass
  naming its key, which today happens on any request from that bucket.

### D3. Tracker: gone, to mark, to clear (recommended)

- **A (recommended):** `objectstore.Tracker` keeps `gone` (in memory, all known gone, used to see a return) and two
  outboxes under the same lock: `toMark` and `toClear`. `Settle`: a removed key joins `gone` and `toMark` and leaves
  `toClear`; a listed key in `gone` leaves `gone` and `toMark` and joins `toClear`. `Reconcile(docs)` takes each owned
  document's key and whether it carries a marker: unlisted and not known joins `gone`, and `toMark` when unmarked;
  listed and marked joins `toClear`. `Changes()` returns both sorted; `Confirm(marked, unmarked)` drops a `toMark` key
  whose document is marked or absent and a `toClear` key whose document is unmarked or absent, and reports whether
  both outboxes are empty. `gone` still grows, in memory only (about 1 MB per 10,000 keys).
- **B:** drop `gone` and detect returns from the graph on each pass. A graph read per poll.

### D4. Sender (recommended)

- **A (recommended):** `runRetractions` keeps its states and backoff. `sendGone` sends `Changes()` as a change-only
  request, and sends nothing (counted as accepted, naming 0) when both are empty. The confirmation check calls
  `Confirm` with the listing, so each resend names only the keys still unconfirmed. A failed or truncated listing
  confirms nothing, as today.
- **B:** keep sending an empty request at start-up. One full listing pass per start for no marker change.

## Risks / Trade-offs

- **A wrong `keep` clears a marker** the request never named. Tests pin: an unnamed marked document and its passages
  keep `file_deleted` in a change-only pass with an empty `absent`.
- **Order.** A key marked then returned before the first pass runs is named in two requests that run in arrival order
  (mark, then clear). A check that confirms the clear before the earlier mark pass runs drops the key, and the clear
  request still runs after it. Only a clear pass that then fails leaves it marked: contrived timing, accepted.
- **Accepted limits:** a document listing over 200,000 documents never reconciles or confirms (as today); a returned
  object whose passages a part-failed pass left marked (#496 Q2).

## Migration Plan

None. Old full-set requests keep their meaning; the first start after the upgrade sends only the documents whose
markers disagree with the listing, normally none.

## Open Questions

### Q1. One poll losing more than about 10,000 objects: fix or disclose?

That request alone exceeds 1 MiB, is refused, and is retried every poll interval with the same set; nothing is marked
until the bucket shrinks its outbox, which it cannot. It needs a bulk delete of that many documents between two polls.

- **A (recommended): disclose** in the README and a `// shortcut:` at the request builder.
- **B: fix** by sending at most 2,000 keys per request (marks first), the rest owed until the confirm check drops the
  sent ones. About +30 lines and one test.
