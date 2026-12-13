# The default docs corpus indexes OpenSpec capability specs — tasks

## 1. Corpus

- [x] 1.1 `isDefaultExcludedDocDir` skips `openspec/changes` instead of `openspec`; the comment and the
  `retrieval-ranking` Purpose sentence say so. Test: `TestIngestEntityStates_DefaultExcludesPlanningDocs` expects
  `openspec/specs/cap/spec.md` in the corpus and both change paths out.
- [x] 1.2 The doc watcher drops events under `openspec/changes/` of a root. Test: a watch-enabled source sees an
  edit to a spec and no event for an edit to a change proposal (`TestWatch_DropsOpenSpecChanges`, edits the spec
  twice so the proposal's flush cannot trail the last spec event); `TestInOpenSpecChanges` pins the path boundary.
  Mutation (`go test -overlay`): the watcher filter removed, the walk restored to `openspec`, and the prefix
  without its `/` are each detected.

## 2. Measurement

- [ ] 2.1 After #667 finishes on this machine, a Tier 0 stack built from this branch: the inventory finds D1 and
  D5, and the dogfood doc band does not regress against the beta.17 regrade. Results on the pull request.

## 3. Archive

- [ ] 3.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only
  commit.
