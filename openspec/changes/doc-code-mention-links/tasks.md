# Doc passages link to the code symbols they mention — tasks

This change is designed in #608 (PR #617) and implemented by the issues filed in 1.2; the last implementing pull
request archives it. Each implementation task cites its premise and the test that proves it.

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval

## 1. Design PR (#608)

- [ ] 1.1 Owner approves `proposal.md` and `design.md` at the digest `task spec:queue` prints.
- [ ] 1.2 File three implementation issues from D1-D6 (2, 3, 4 below), each naming this change, and place them in
  milestone K after #608 in the order 2 -> 3 -> 4.

## 2. Passages record mentions (D2)

- [ ] 2.1 Register `source.doc.mention` (string) and extract mentions where the passage body is built. Premise:
  `handler/doc/entities.go:186-232`, body only in the blob store. Test: table of Markdown and AsciiDoc passages
  with literal expected mention lists (span, qualified name, `(*T).M`, path, relative link, fenced block and prose
  excluded, 64 cap, dedup).

## 3. The pass links mentions (D1, D3, D5)

- [ ] 3.1 Guard first: a passage republish leaves a `doc.link.` edge alone. Premise: `graph/contract.go:35-64`.
  Test: `OwnedPredicates` excludes the link predicate; the contract has group `links`.
- [ ] 3.2 Linker phase after markers in the lifecycle pass, from the listing only, reconciling group `links` where it
  differs; failure logged and counted, never failing the pass. Premise: `processor/supersession/lifecycle.go:159-168,
  583-666`. Tests (literal expected edges): unique in own system; unique only in another system; ambiguous in own
  system with a unique match elsewhere (own system wins only when unique, else authority-wide); two versions; qualifier
  narrows `Component.Start`; path mention; stale candidate excluded; stale passage emptied; doc-before-code history
  across two passes; a restored symbol relinked.

## 4. Read surface (D4, D5, D6)

- [ ] 4.1 Premise check: fusion walks a `doc.link.mentions` edge from a code seed to a web-domain passage and back.
  Premise: `source/fusion/lens/code/code.go:58`, `lens/docs/docs.go:84`. If it does not, the reader adds the walk or a
  semengine issue is filed before 4.2.
- [ ] 4.2 Docs lens `mentions` and code lens `mentioned_in` edges (relations facet); `doc_context` returns
  `unlinked_mentions`; links to or from a stale entity are hidden. Tests: per role, literal expected entries;
  `code_impact` dependents unchanged for a symbol a passage mentions.
- [ ] 4.3 Integration test on the scenarios of `specs/doc-code-links/spec.md` against a live stack.

## 5. Archive

- [ ] 5.1 The last implementing pull request archives this change after its approving review record.
