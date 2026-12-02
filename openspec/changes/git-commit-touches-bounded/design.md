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
also holds. The bounds govern the bytes git stores. For paths JSON writes unescaped the worst case is about
2 KiB + 1,000 × 259 B + 256 KiB ≈ 520 KiB, half of `max_payload`; it is not a bound on the message: JSON escaping can
grow a path up to sixfold, and 1,000 paths of 200 ampersands, 203,000 bytes, marshalled to 1,425,113 bytes (review
round 1 on #525, https://github.com/C360Studio/semsource/pull/525#issuecomment-7345125458). Constants in `handler/git`, not configuration. Alternative: one byte budget computed from
the marshalled size; rejected as coupling the handler to the envelope encoding.

### D4 The marker predicate

`source.git.commit-touches-omitted`, data type `string`, IRI `Namespace + "commitTouchesOmitted"`, metadata role (the
`patternRole` default); objects are the literals `shallow-boundary` and `over-limit`. #444 moves it with the rest of
the namespace.

### D5 How a path is written as a `touches` object (decided: A, git C-quoting only where needed)

JSON carries only UTF-8, and the publisher's encoding turns each invalid byte into U+FFFD, so two names that differ
only in such bytes (`FE`, `FF`) became one string (review round 2 on #525). A path that is valid UTF-8 and holds no
`"`, `\` or control byte (below 0x20, or 0x7F) is the object as git stores it, so ordinary names, 日 and spaces
included, are unchanged. Any other path is written in git's C-quoted form (`quote_c_style`): wrapped in `"`, with
`\"`, `\\`, `\a \b \t \n \v \f \r`, and a three-digit octal escape for every other control byte and for every byte not
part of a valid UTF-8 sequence; valid multibyte UTF-8 stays literal. So `FE` is `"\376"`, `FF` is `"\377"`, and a
literal name `"\376"` is `"\"\\376\""`. Every quoted object begins with `"` and no unquoted one does, so the form is
unambiguous, and git's unquoting or Go's `strconv.Unquote` returns the stored bytes. The bounds (D3) keep counting the
bytes git stores, not the written form. Compared with `86f46ef`, names holding `"`, `\` or a control byte now publish
quoted; compared with `main`, valid UTF-8 above ASCII no longer does.
Rejected: B, a custom escape no tool reads; C, a second base64 predicate, which splits a path set across two
predicates; D, omitting such names, which loses the commit's whole path set.

## Risks / Trade-offs

- A shallow-boundary commit of a small tree already stored with whole-tree `touches` keeps them until a reseed; the git
  handler does not reconcile. beta.12 requires a fresh reseed (#453), so no released store carries them forward.
- A bulk commit's files are not reachable through `touches`; the files themselves are still in the AST/doc graph.
- A subject longer than about 500 KiB (sent as title and subject), or paths within the bounds that JSON escapes or
  D5 quotes heavily, can still exceed `max_payload`, and that commit is still lost; noted as `// shortcut:` beside
  the bound, whose upgrade is a bound on the marshalled size.

## Migration Plan

No identity change. A redeployed host reseeds; the lost commit publishes and the manifest reaches `ready`. ROADMAP
beta.12 bullet names the marker.

## Open Questions

All decided by the judge ruling on #525 (https://github.com/C360Studio/semsource/pull/525#issuecomment-7344419543):

1. Shallow-boundary commit: keep the entity, zero `touches`, one marker `shallow-boundary`, taking precedence over size.
2. Over-bound commit: A, keep the entity, zero `touches`, one marker `over-limit`.
3. Bound: over is more than 1,000 paths or more than 262,144 bytes of summed path text; equality is within bounds.

Decided by the owner ruling relayed by the coordinator on 2026-12-02 for question https://github.com/C360Studio/semsource/pull/525#issuecomment-7345839219:

4. Non-UTF-8 path: A, git C-quoting only where needed (D5).
