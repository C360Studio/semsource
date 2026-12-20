# Waiting staleness requests share one listing — tasks

## 0. Approval

- [ ] 0.1 Owner (or judge) approves `proposal.md` and the spec delta. Hold: OPEN-Q proposal awaits owner approval

## 1. Tests (`processor/supersession`; each fails on main unless marked a guard)

- [ ] 1.1 Requests for three repositories waiting when a listing starts are served by that one listing, and each
  repository gets the marks and clears a literal table gives; the same table holds with one listing each (guard).
- [ ] 1.2 A request accepted after the listing began gets a new listing that shows its change (guard).
- [ ] 1.3 An identical request merged, after the listing began, into one that was waiting gets a new listing (guard).
- [ ] 1.4 Two waiting requests over one scope: the second sees the marker the first wrote and does not write it again;
  absent sets `{x}` then `{y}` from one listing end with only `y` marked.
- [ ] 1.5 A `revision_mismatch` re-run lists again, and a failed pass leaves no listing for the next (guard).
- [ ] 1.6 Two waiting passes over a passage whose link the first writes: the second succeeds without another listing.
- [ ] 1.7 A links-only request waiting with others makes its own listing and head checks (guard).
- [ ] 1.8 No listing is held once no waiting request can use it.

## 2. Implementation

- [ ] 2.1 `lifecycle_queue.go`: a waiting entry records whether a listing began after it was accepted; starting a
  listing sets it on every waiting entry, and a merge into an entry clears it.
  - Premise: `push` merges into a waiting entry in place (`lifecycle_queue.go:65-93`).
- [ ] 2.2 `lifecycle.go`: `lifecycleAttempt` uses the kept listing and its head when the worker offers one, else lists;
  it applies the markers it wrote to the kept listing and drops the listing on any failure.
  - Premise: the head read and listing open `lifecycleAttempt` (`lifecycle.go:207-214`).
- [ ] 2.3 `doclinks.go`: `linkAfterMarkers` also reads the head again for a pass that used a kept listing.
  - Premise: it does so now only when the attempt wrote markers (`linkAfterMarkers`, `len(in.applied) > 0`).

## 3. Verification

- [ ] 3.1 `task verify`, `go test -race -tags=integration ./processor/supersession/`, `task spec:check`, and
  `scripts/ateam test-spec --base origin/main`.
- [ ] 3.2 Overlay mutants (`scripts/ateam mutate`) of each changed branch are caught.
- [ ] 3.3 On the mini, after the owner's go: listings, busy time and CPU per resync cycle, before and after, posted on
  #733. No gate file changes in any task.

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only commit.
