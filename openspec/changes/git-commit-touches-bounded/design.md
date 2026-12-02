Drafted-by: claude (opus, high). Lines opened at `main` `5986b22`. Open Questions 1-3 decided by the judge ruling on #525 (https://github.com/C360Studio/semsource/pull/525#issuecomment-7344419543).

## Context

- **Shallow clones.** A remote source is cloned `git clone --depth 1` (`workspace/workspace.go:200`); polls fetch on
  top, which keeps the boundary. Git records boundary commits in the file `git rev-parse --git-path shallow` names
  (`.git/shallow`, or the common directory's from a linked worktree; checked with plain git in a scratch clone). A
  local `path` source can be a shallow checkout too (CI).
- **The touched list.** `listCommits` runs `git log --format=COMMIT:%H|%aN|%aE|%s --name-only --no-merges [-nN]`
  (`handler/git/handler.go:503-524`) and `parseGitLog` (`:527`) collects every following non-empty line as a path.
  For a commit with no parent in the clone, git diffs against the empty tree, so a boundary commit lists its whole
  tree; in a scratch three-commit repository cloned `--depth 1`, the one listed commit names all three files.
- **The entity.** `IngestEntityStates` sets `ce.TouchedFiles = c.files` (`:249`); `CommitEntity.Triples` emits one
  `source.git.commit-touches` triple (string object) per path (`handler/git/entities.go:127-137`). The publisher
  marshals one message per entity (`internal/entitypub/publisher.go:552-553`) and classifies NATS
  `maximum payload exceeded` as terminal: no retry, `seed_lost` rises and the aggregate holds at `degraded`
  (`processor/source-manifest/status.go:138`; `ingestion-readiness` "A seed that completed with loss does not report
  ready").
- **Size, measured** by marshalling a real `CommitEntity` through `entitypub.PayloadFromState` and
  `message.NewBaseMessage`: 2,062 bytes with no `touches`, 2,331 with one 18-byte path, 279,339 with 1,001 such
  paths, so about 259 bytes plus the path per triple. NATS's default `max_payload` is 1,048,576.
- **Vocabulary.** Git predicates are registered in `source/vocabulary/git.go:105-260` with an IRI under `Namespace`;
  `processor/source-manifest/status.go:358` gives `touches` the relationship role. `TestGitEntityPredicatesRegistered`
  and `TestGitEntityPredicateDataTypes` (`source/vocabulary/git_test.go:149-200`) list every git predicate.

## Goals / Non-Goals

Goals: a commit entity never states paths it did not change, carries a changed-path list bounded in count and summed
bytes, and says when its path list is omitted. Bounding the whole entity (a long subject) is not a goal. Non-goals are listed in `proposal.md`.

## Decisions

### D1 A shallow-boundary commit (decided: no `touches`, marked; precedence over size)

`listCommits` reads the shallow file once per ingest (missing file: not shallow; any other read error fails the ingest,
as a `git log` failure does today) and marks each record whose SHA it lists. Such a record keeps its entity and
authored-by but gets no `TouchedFiles`, and the entity carries exactly one `commit-touches-omitted` = `shallow-boundary`.
This reason takes precedence over size: a boundary commit is never marked `over-limit`, however many paths git lists
for it. A genuine root commit in a full clone has a known initial tree and follows D2/D3 like any other commit.
Rejected: diffing against the boundary's real parent (not in the clone; would need a network fetch per seed);
skipping the commit entity (it is a real commit and HEAD on the first seed).

### D2 A commit over the bound (decided: A)

Decided (A): emit no `touches` and exactly one marker `over-limit`. A present `touches` set is then always the commit's whole
set, so "which commits touched X" never returns an arbitrary part. (B): keep the first 1,000 paths in `git log` order
and mark `over-limit`; finds more of a bulk commit's files, but a consumer cannot tell which are missing. (C): omit
silently; no new predicate, but "not listed" reads as "changed nothing".

### D3 The bound (decided)

Decided: more than 1,000 paths, or more than 262,144 bytes of path text summed across all changed paths, is over.
Equality is within bounds: exactly 1,000 paths, or exactly 262,144 bytes, publishes `touches` when the other limit
also holds. Worst case under the bound
is about 2 KiB + 1,000 × 259 B + 256 KiB ≈ 520 KiB, half of `max_payload`, which leaves room for a long subject (sent
twice, as title and subject). Constants in `handler/git`, not configuration. Alternative: one byte budget computed from
the marshalled size; rejected as coupling the handler to the envelope encoding.

### D4 The marker predicate

`source.git.commit-touches-omitted`, data type `string`, IRI `Namespace + "commitTouchesOmitted"`, metadata role (the
`patternRole` default); objects are the literals `shallow-boundary` and `over-limit`. #444 moves it with the rest of
the namespace.

## Risks / Trade-offs

- A shallow-boundary commit of a small tree already stored with whole-tree `touches` keeps them until a reseed; the git
  handler does not reconcile. beta.12 requires a fresh reseed (#453), so no released store carries them forward.
- A bulk commit's files are not reachable through `touches`; the files themselves are still in the AST/doc graph.
- A subject longer than about 500 KiB could still overflow; out of scope, noted as `// shortcut:` beside the bound.

## Migration Plan

No identity change. A redeployed host reseeds; the lost commit publishes and the manifest reaches `ready`. ROADMAP
beta.12 bullet names the marker.

## Open Questions

All decided by the judge ruling on #525 (https://github.com/C360Studio/semsource/pull/525#issuecomment-7344419543):

1. Shallow-boundary commit: keep the entity, zero `touches`, one marker `shallow-boundary`, taking precedence over size.
2. Over-bound commit: A, keep the entity, zero `touches`, one marker `over-limit`.
3. Bound: over is more than 1,000 paths or more than 262,144 bytes of summed path text; equality is within bounds.
