# Doc passages link to the code symbols they mention — tasks

This change is designed in #608 (PR #617) and implemented by the issues filed in 1.2; the last implementing pull
request archives it. Each implementation task cites its premise and the test that proves it.

## 0. Approval

- [x] 0.1 Proposal approved by the judge at the digest recorded in `proposal.md`.

## 1. Design PR (#608)

- [x] 1.1 `proposal.md`, `design.md` and the spec delta approved at the digest `task spec:queue` prints (judged at
  `sha256:345d3cef2469`, PR #617 comment 7527459792).
- [x] 1.2 File three implementation issues from D1-D6 (sections 2, 3, 4 below), each naming this change, and place them in
  milestone K after #608 in the order 2 -> 3 -> 4: #620 (section 2), #621 (section 3), #622 (sections 4 and 5).

## 2. Passages record mentions (D2)

- [x] 2.1 Register `source.doc.mention` (string) and extract mentions where the passage body is built. Premise:
  `handler/doc/entities.go:186-232`, body only in the blob store. Test: table of Markdown and AsciiDoc passages
  with literal expected lists in document order (span, qualified name, `(*T).M`, path, relative link from
  `docs/adr/` to `../../pkg/x.go` giving `pkg/x.go`, a target leaving the root dropped, fenced block and prose
  excluded, the first 64 distinct kept).

- [x] 2.2 A link target resolving to a root-level name of identifier form is recorded with a leading `./` (D2 as
  amended on PR #631, comment 7532434887). Test: from a root document `./main.go` and `./Start/` give `./main.go`
  and `./Start`; `docker-compose.yml` and `pkg/x.go` are unchanged; `../main.go` from `docs/` gives `./main.go`.

## 3. The lifecycle pass links mentions (D1, D3, D5)

- [x] 3.1 Guard first: a passage republish leaves a `doc.link.` edge alone. Premise: `graph/contract.go:35-64`.
  Test: `OwnedPredicates` excludes the link predicate; the contract has a disjoint group `links`.
- [x] 3.2 Linker in the lifecycle pass after markers are applied, reconciling group `links` fenced at the revision
  each passage was resolved from, with the pass's revision-conflict re-run and failure reporting. Premise:
  `processor/supersession/lifecycle.go:132-168`, semengine `pkg/projection/mutation_types.go:44-53`. Tests
  (literal expected edges): unique in own system; none in own system and unique elsewhere; two in own system and
  one elsewhere stays unlinked; two versions; every qualifier matched, `(*T).M` through the receiver edge, an
  unmatched qualifier unlinked; file path and folder path; stale candidate excluded; stale passage emptied; a
  restored symbol relinked; doc-before-code history across two passes; a code-only change making a name ambiguous
  removes the link.
- [x] 3.3 Uniqueness confirmed by a complete, ready `byName` lookup with no result limit: the identifier for a name,
  the cleaned path's basename for a path, keeping live file and folder entities whose `code.artifact.path` equals the
  full path (D3 as amended on PR #631, comment 7531246617). Premise: semengine#821; graph-index `query.go:641-700`.
  Tests: two live matching functions named `NewController` in the passage's own system, only one of which appears in
  the listing, writes no link; a competing file at the same full path omitted from the listing counts toward
  ambiguity; a file with the same basename at a different path drops out; a path mention issues `byName`, never
  `predicate`; a refused or unreadable-row reply writes no change and fails the pass.

- [x] 3.4 The D3 and D5 amendment (PR #631, comment 7532434887): replies reused only at the floor of the head read
  before the listing and the passage revision; every observed candidate that matches or could match shown by the
  replies, else the pass fails; a `./` mention resolves only to the exact file or folder and an identifier never as
  a path; holders listed once when code is marked stale. Tests: `./Start` with no folder and one function `Start`
  links nothing; `./Start` and `Start` beside both link the folder and the function; a cached reply below a later
  passage's floor is asked again.
- [x] 3.5 Review round 2 (PR #631, comment 7532506761): a reply whose result array is null or holds a row naming no
  entity is refused, for names and holders; `(*T).M` matches only a Go method; a candidate's file, receiver and
  enclosing type are read exactly before its qualifiers are judged; a recovered ID counts against `max_entities`
  only when found; holders are listed on every pass holding stale code, and a holder listing behind the head
  re-runs the pass; cancellation is checked on entry and while building. Tests: a `{}` row after a valid match; a
  Java method for `(*T).Run`; a file whose package changed since the listing; a deleted index member under a full
  budget; a write conflict and a lagging holder listing while the passage stays omitted; a cancelled code-only pass.
  The specialist's R4-1: an index refusing as not ready re-runs the pass, and a pass holding no passage lists no
  holders. Tests: a code-only pass with stale code asks no index; a holder listing refused as not ready re-runs.

## 4. Read surface (D4, D5, D6)

- [ ] 4.1 Premise check on a live stack: fusion returns a passage from a code seed and a symbol from a passage
  seed, each formatted by the seed lens. Premise: semengine `pkg/fusion/engine_lens.go:438-450`,
  `source/fusion/lens/code/code.go:120-126`. Evidence: code path and lines on a passage seed, passage path and
  section on a code seed, and a folder seed's passages.
- [ ] 4.2 Docs lens `mentions` and code lens `mentioned_in` (relations facet only), each reusing the other lens's
  locator for a foreign-domain entity; links hidden both ways while either end is stale. Tests: per role,
  literal expected entries; `code_impact` dependents unchanged for a symbol a passage mentions.
- [ ] 4.3 `unlinked_mentions` from the D3 matcher on each complete mention against the full edge set, before
  display caps; an incomplete lookup marks the list incomplete. Test: `a.Start`, `b.Start`, `Start` with only
  `a.Start` unique gives one link and two unlinked.
- [ ] 4.4 Integration test of the scenarios in `specs/doc-code-links/spec.md` against a live stack.

## 5. Archive

- [ ] 5.1 The last implementing pull request archives this change after its approving review record.
