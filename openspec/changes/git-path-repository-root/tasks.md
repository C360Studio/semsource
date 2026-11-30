Every new or modified test carries a `// spec:` citation of the requirement it proves and asserts literal expected
values (an error substring, a status code, an entity count), never a value computed by the code under test.

## 0. Approval

- [x] 0.1 Judge approved `proposal.md` and `design.md` at `sha256:172ef9002721`.

## 1. Top-level check at ingest and poll (D1)

- [x] 1.1 Test first: in `handler/git`, a scratch repository with one commit, a plain subdirectory `notes/`, a symbolic link to the top level, and a linked worktree (`git worktree add`). Premise: `resolveRepoPath` returns the path unchanged (`handler/git/handler.go:354-358`). Check: `go test -run TestIngest_ReadsOnlyTheRepositoryRootedAtThePath ./handler/git/` — `IngestEntityStates` at `notes/` returns an error containing `notes` and the top level and zero states; at the top level, the link and the worktree it returns one commit entity each.
- [x] 1.2 Implement: `workspace.RequireRepoRoot(ctx, dir) error` (rev-parse `--path-format=absolute --show-toplevel`, both sides through `filepath.EvalSymlinks`), called first in `resolveRepoPath` for path and URL sources. Check: 1.1 passes; `go test ./handler/git/ ./workspace/ ./processor/git-source/`.
- [x] 1.3 Test (Open Question 2; passes once 1.2 lands): a git-source component configured at a plain subdirectory. Premise: the persistent seed retry (`processor/git-source/component.go:245-268`). Check: start returns nil; after the first refused attempt (synchronised on the error count, no sleeps) `last_error` contains the literal subdirectory and top-level paths, the source is not ready and no entity was published; `git init` plus a commit in the subdirectory lets a later attempt ingest.
- [x] 1.4 Test first (Open Question 3): the poll refuses before it reads HEAD. Premise: the poll reads HEAD directly at start and per tick (`handler/git/handler.go:273`, `:285`) and re-ingests (`:303`) only after the SHA comparison. Check: an outer repository at commit X holds an inner clone of itself (HEAD also X); `Watch` on the inner directory, then the inner `.git` is removed so git would find the outer repository, whose HEAD equals the SHA last observed; the watch error count rises (synchronised on it, no sleeps), no change event arrives, and the logged error names both paths and no SHA; `-race`.
- [x] 1.5 Implement: call the 1.2 helper before the poll's initial HEAD read and before each tick's; on refusal count a watch error, WARN with both paths, `continue`. Check: 1.4 passes; `go test -race ./handler/git/`.

## 2. Add-route refusal and where the git data lives (D2, D3)

- [x] 2.1 Test first: `sourceallow.Enforce` with a root holding a repository. Premise: `internal/sourceallow/sourceallow.go:37-70`. Check: `git` and `repo` at a plain subdirectory are refused with the top level in the error; a `.git` file naming a repository outside the root is refused naming `source_roots`; a `.git` file naming a missing directory is refused; a `.git` file whose path passes through a link to outside the root is refused; a `.git` directory that is a symbolic link to a repository's `.git` outside the root is refused; a `.git` file naming a git directory inside the root whose `commondir` names a `.git` outside the root (git directory passes, common directory fails) is refused naming `source_roots`; a linked worktree inside the root whose main checkout is inside the root is accepted; an `ast` source at the same subdirectory is accepted.
- [x] 2.2 Implement: `Enforce(ctx, src, roots)`; for `git`/`repo` with a path, after every existing path guard, D1's check plus the git-dir and common-dir containment (`--absolute-git-dir --git-common-dir`, each through `filepath.EvalSymlinks`; unresolvable refuses) with `// shortcut:` naming the post-admission rewrite and alternates (design Risks). Update both callers (`processor/source-manifest/http_sources.go:73`, `processor/mcp-gateway/tools.go:77`). Check: 2.1 passes; an HTTP add test returns 403 with `VALIDATION_FAILED` and the fake store has zero writes.

## 3. Documents

- [x] 3.1 `docs/integration/beta12-adoption-note.md` and the ROADMAP beta.12 bullets: a `git` or `repo` source at a subdirectory is refused; register the folder as `ast` and the top level as `git`. Check: `task lint`; `grep -n "subdirectory" docs/integration/beta12-adoption-note.md ROADMAP.md`.

## 4. Review round 1 (REQUEST CHANGES at `d89a4da`)

- [x] 4.1 Test first, then implement (finding 1): multi-branch discovery checks the configured path before it lists branches or worktrees, at boot and on every rescan. Premise: `config/expand.go:230` and `workspace/branchwatcher.go:67` list at the original path, and each worktree discovery adds is a top level of its own (`config/expand.go:310`), so the child's check at `handler/git/handler.go:356` passes. Fix: `workspace.ListBranches` calls `RequireRepoRoot` first; boot expansion, `BranchWatcher.Discover` (rescans) and the restart probe (`processor/source-manifest/discovery.go:136`) all start there. Check: `TestExpandRepoSources_RefusesASubdirectoryBeforeDiscovery` (listing_failed naming the top level, zero sources and watcher entries, no worktree directory) and `TestDiscover_RefusesASubdirectory` (ErrNotRepoRoot, no worktree base created).
- [x] 4.2 Same class, found while tracing 4.1: submodule discovery (`workspace.ListSubmodules`, boot expansion via `internal/subwatch`) reads gitlinks from the enclosing index when a subdirectory holds a `.gitmodules`; it checks the top level when one is present, and a directory without one stays an empty inventory. Check: `TestListSubmodules_RefusesASubdirectory`; `go test ./internal/subwatch/` (missing checkout still expands nothing).
- [x] 4.3 Test first, then implement (finding 2): a relative top level is accepted. Premise: `workspace/reporoot.go:21` compared a possibly relative resolved path with git's absolute one. Fix: compare directories with `os.SameFile`. Check: `TestRequireRepoRoot_AcceptsARelativeTopLevel` (`.` accepted, `notes` refused).
- [x] 4.4 Test first, then implement (finding 3): paths are read as git writes them. Premise: `workspace/reporoot.go:29`, `:50-56` trimmed all whitespace and split two paths on newlines. Fix: one `rev-parse` per path, removing only git's terminating newline. Check: `TestRequireRepoRoot_ReadsPathsAsGitWritesThem` (`widgets ` and `wid\ngets` accepted, `GitDirs` returns `<base>/<name>/.git` byte for byte) and two admitted cases in `TestEnforce_GitSourceHistoryStaysInsideTheRoots`.

## 5. Close

- [ ] 5.1 After the approving review record, archive this change in a document-only commit (`openspec/changes/archive/<date>-git-path-repository-root/`, seeding `source-lifecycle`).
