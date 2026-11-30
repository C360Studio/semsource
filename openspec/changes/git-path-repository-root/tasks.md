Every new or modified test carries a `// spec:` citation of the requirement it proves and asserts literal expected
values (an error substring, a status code, an entity count), never a value computed by the code under test.

## 0. Approval

- [ ] 0.1 Owner approves `proposal.md` and `design.md` at the digest `task spec:queue` prints. Hold: OPEN-Q proposal awaits owner approval

## 1. Top-level check at ingest (D1)

- [ ] 1.1 Test first: in `handler/git`, a scratch repository with one commit, a plain subdirectory `notes/`, a symbolic link to the top level, and a linked worktree (`git worktree add`). Premise: `resolveRepoPath` returns the path unchanged (`handler/git/handler.go:354-358`). Check: `go test -run TestIngest_ReadsOnlyTheRepositoryRootedAtThePath ./handler/git/` — `IngestEntityStates` at `notes/` returns an error containing `notes` and the top level and zero states; at the top level, the link and the worktree it returns one commit entity each.
- [ ] 1.2 Implement: `workspace.RequireRepoRoot(ctx, dir) error` (rev-parse `--path-format=absolute --show-toplevel`, both sides through `filepath.EvalSymlinks`), called first in `resolveRepoPath` for path and URL sources. Check: 1.1 passes; `go test ./handler/git/ ./workspace/ ./processor/git-source/`.
- [ ] 1.3 Test (Open Question 2; passes once 1.2 lands): a git-source component configured at a plain subdirectory. Premise: the persistent seed retry (`processor/git-source/component.go:245-268`). Check: start returns nil; after the first refused attempt (synchronised on the error count, no sleeps) `last_error` contains the literal subdirectory and top-level paths, the source is not ready and no entity was published; `git init` plus a commit in the subdirectory lets a later attempt ingest.
- [ ] 1.4 Test: the poll loop refuses too. Premise: re-ingest through `Ingest` (`handler/git/handler.go:302-303`). Check: a top-level source whose `.git` directory is then removed so the parent repository's HEAD is read produces no change event and increments the watch error count; synchronised on the error count, no sleeps; `-race`.

## 2. Add-route refusal and the `.git` file (D2, D3)

- [ ] 2.1 Test first: `sourceallow.Enforce` with a root holding a repository. Premise: `internal/sourceallow/sourceallow.go:37-70`. Check: `git` and `repo` at a plain subdirectory are refused with the top level in the error; a `.git` file naming a repository outside the root is refused naming `source_roots`; a `.git` file naming a missing directory is refused; a `.git` file whose path passes through a link to outside the root is refused; a linked worktree inside the root whose main checkout is inside the root is accepted; an `ast` source at the same subdirectory is accepted.
- [ ] 2.2 Implement: `Enforce(ctx, src, roots)`; for `git`/`repo` with a path, D1's check plus the git-dir and common-dir containment (`--absolute-git-dir --git-common-dir`, each through `filepath.EvalSymlinks`; unresolvable refuses) with `// shortcut:` naming the post-admission rewrite and alternates (design Risks). Update both callers (`processor/source-manifest/http_sources.go:73`, `processor/mcp-gateway/tools.go:77`). Check: 2.1 passes; an HTTP add test returns 403 with `VALIDATION_FAILED` and the fake store has zero writes.

## 3. Documents

- [ ] 3.1 `docs/integration/beta12-adoption-note.md` and the ROADMAP beta.12 bullets: a `git` or `repo` source at a subdirectory is refused; register the folder as `ast` and the top level as `git`. Check: `task lint`; `grep -n "subdirectory" docs/integration/beta12-adoption-note.md ROADMAP.md`.

## 4. Close

- [ ] 4.1 After the approving review record, archive this change in a document-only commit (`openspec/changes/archive/<date>-git-path-repository-root/`, seeding `source-lifecycle`).
