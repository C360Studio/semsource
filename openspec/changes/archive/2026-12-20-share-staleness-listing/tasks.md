# Waiting staleness requests share one listing — tasks

## 0. Approval

- [x] 0.1 Owner (or judge) approves `proposal.md` and the spec delta.

## 1. Tests (`processor/supersession`; each fails on main unless marked a guard)

- [x] 1.1 Requests for three repositories waiting when a listing starts are served by that one listing, and each
  repository gets the marks and clears a literal table gives; the same table holds with one listing each (guard).
- [x] 1.2 Requests accepted after the listing began do not use it: the first lists again and sees its change, and the
  others waiting by then share that new listing.
- [x] 1.3 A request merged after the listing began into a waiting one gets a new listing, for an identical request and
  for a delete joining an adjacent delete (guard).
- [x] 1.4 Two waiting requests over one scope: the second sees the marker the first wrote and does not write it again;
  absent sets `{x}` then `{y}` from one listing end with only `y` marked.
- [x] 1.5 A `revision_mismatch` re-run and a passage newer than the head list again; a failed listing, and a listing a
  failed pass used, do not serve the next request (guard).
- [x] 1.6 Two roots waiting together, a docs root and a code root: the docs pass links a passage to the only live
  function of that name, then the code pass finds that function's file missing. The function ends marked and the
  passage ends with no link, as with separate listings. A second case removes a link in the first pass.
- [x] 1.7 A links-only request waiting between others makes its own listing and both head checks, and the request after
  it does not use a listing begun before it.
- [x] 1.8 No listing is held once no waiting request can use it.

## 2. Implementation

- [x] 2.1 `lifecycle_queue.go`: a waiting entry records whether a listing began after it was accepted. It is set on
  every waiting entry under the queue lock, before the head is read; an identical merge and a delete union clear it.
  - Premise: `push` merges into a waiting entry in place (`lifecycle_queue.go:65-93`).
- [x] 2.2 `lifecycle.go`: `lifecycleAttempt` uses the kept listing and its head when the worker offers one, else lists.
  After a successful pass it applies that pass's marker and link changes to the kept listing. Any failure, a failed
  head read, or a links-only pass drops it.
  - Premise: the head read and listing open `lifecycleAttempt` (`lifecycle.go:207-214`).
- [x] 2.3 `doclinks.go`: the linker returns each passage's successful link replacement, an empty one included, so 2.2 can
  apply it. `linkAfterMarkers` keeps its head refresh as it is.
  - Premise: the holder lookup skips a scheduled passage (`doclinks.go:447`) and equal links skip its exact read
    (`:492`), so a listing missing a written link hides it; the desired group is built at `:682-697`.

## 3. Verification

- [x] 3.1 `task verify`, `go test -race -tags=integration ./processor/supersession/`, `task spec:check`, and
  `scripts/ateam test-spec --base origin/main`.
- [x] 3.2 Overlay mutants (`scripts/ateam mutate`) of each changed branch are caught.
- [x] 3.3 On the mini, only after the owner's separate go to start the stack: listings, busy time and CPU per resync
  cycle, before and after, posted on #733 (issuecomment-7893955312). No gate file changes in any task.

## 4. Review round 1 (a failed head refresh kept the listing)

- [x] 4.1 A pass whose head refresh after marker writes fails drops the listing, and still succeeds when no link needed
  the head: marks and clears, on a fresh and on a reused listing (`TestAFailedHeadRefreshDropsTheListing`).

## 5. Archive

- [x] 5.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only commit.
