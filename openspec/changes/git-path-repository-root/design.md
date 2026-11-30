Drafted-by: claude (opus, high). Lines opened at `main` `3b128a0`.

## Context

- **Git commands on a path source.** `resolveRepoPath` returns a configured path unchanged and probes submodules there
  (`handler/git/handler.go:354-358`). Every read then sets only `cmd.Dir`: `headCommitSHA` (`:424-426`),
  `currentBranch` (`:435-437`), `listCommits` (`:457-471`), and the submodule probe (`workspace/submodules.go:145-146`,
  `:207-208`, `:233-234`). `Ingest` (`handler/git/handler.go:127`), `IngestEntityStates` (`:200`) and `Watch` (`:253`)
  all pass through `resolveRepoPath`. The poll loop does not: it resolves the path once at `Watch`, then reads HEAD
  directly at start (`:273`) and on every tick (`:285`), re-ingests through `Ingest` (`:302-303`) only after the SHA
  comparison, and logs the new SHA on a failed re-ingest (`:307`). The component reaches the handler only through
  `IngestEntityStates` and `Watch` (`processor/git-source/component.go:296`, `:341`).
- **Nothing bounds the search.** `GIT_CEILING_DIRECTORIES`, `GIT_DIR` and `--git-dir` appear nowhere in the tree.
- **Readiness** returns nil for a directory with no `.git` and never opens a `.git` file
  (`workspace/workspace.go:142-147`); the seed retries every error persistently with a WARN per attempt
  (`processor/git-source/component.go:245-268`), which is how a failed seed is reported (`ingestion-readiness`,
  "A failed initial seed is reported, not swallowed").
- **Admission.** `sourceallow.Enforce` resolves the path and the roots and checks containment of the registered
  directory only (`internal/sourceallow/sourceallow.go:37-70`). Its callers are HTTP
  (`processor/source-manifest/http_sources.go:73`) and MCP (`processor/mcp-gateway/tools.go:77`); both hold a
  request context. File, NATS and SemSource's own expansions are operator-trusted (`sourceallow.go:1-5`).
- **`.git` files SemSource itself creates.** A multi-branch source's git entries are linked worktrees
  (`config/expand.go:306-313`, `workspace/workspace.go:535`), whose `.git` file points into the base checkout under
  `workspace_dir`. A `repo` source expands to a git entry with the same path (`config/expand.go:141-150`).
- **A precedent for "where in the checkout".** The collision guard already asks git for the prefix of an AST root
  inside its checkout (`internal/sourcespawn/collisions.go:374-394`).
- **Git behaviour, run with git 2.50.1 in a scratch directory:** from a plain subdirectory `--show-toplevel` names the
  parent repository; with `GIT_CEILING_DIRECTORIES` set to the directory's parent git reports "not a git repository";
  a `.git` file naming another repository's git directory gives `--show-toplevel` = the registered directory and
  `git log` = the other repository's history; a linked worktree reports its own top level and its main checkout's
  common directory. The image installs Alpine's git (`Dockerfile:27`), which supports `--path-format=absolute`.

## Goals / Non-Goals

Goals: a git path source never reads a repository rooted above its registered directory, on any route; the external
add routes never admit history that lives outside `source_roots`. Non-goals: as `proposal.md`.

## Decisions

### D1 Where the top-level check runs, and how

- **A (decided; Open Question 2 ruled its retry, Open Question 3 its poll guard): one helper, called in
  `resolveRepoPath` and before each poll HEAD read.** Run `git rev-parse --path-format=absolute --show-toplevel` in
  the directory and compare it with the directory, both resolved with `filepath.EvalSymlinks`; on a mismatch or on
  "not a git repository", return an error naming the registered directory and, when there is one, the enclosing top
  level, before any history or HEAD is read or any entity published. `resolveRepoPath` covers every ingest on every
  route, path and URL sources alike; the poll loop calls the helper before its initial HEAD read (`:273`) and before
  every tick's (`:285`), and on refusal counts a watch error, logs both paths and no SHA, and sends no event. One new
  helper in `workspace` beside `IsRepoReady`.
- B: set `GIT_CEILING_DIRECTORIES` on every git command. Touches every call site in `handler/git` and
  `workspace/submodules.go`, leaves `.git` files untouched, and turns the failure into git's own "not a git
  repository" with no remedy in it.
- Adopter seam: a file-configured `git` or `repo` source at a subdirectory stops ingesting history; its status shows
  `last_error` naming both the registered directory and the enclosing top level, stays unready, and is retried like
  any failed seed; once the directory becomes a repository's top level (a clone lands), the next attempt ingests. The
  `repo` source's AST half keeps ingesting. Doing nothing after the upgrade leaves that source permanently seeding.

### D2 Refusal at the HTTP and MCP add routes

- **A (decided): `Enforce` takes the request context and, for a `git` or `repo` source with a path, keeps every
  existing path guard, then runs D1's check and D3's, and refuses before anything is written** (HTTP 403 with
  `VALIDATION_FAILED`, as today's allowlist refusals).
- B: leave the add routes alone and rely on D1 at seed. The caller learns of the refusal only from the status
  surface, after a component was written and spawned.

### D3 Where the git data lives, on the add routes (decided: A, for every form of `.git`)

- **A (decided): admit a path-based `git` or `repo` add only when the repository's git directory and common directory
  each resolve inside a `source_roots` entry, whatever form `.git` takes** (`git rev-parse --path-format=absolute
  --absolute-git-dir --git-common-dir`, each resolved independently through `filepath.EvalSymlinks` and checked with
  `inroot.Inside`). This covers a `.git` file (worktree, submodule, `gitdir:` redirect), a `.git` directory that is
  itself a symbolic link (resolving the registered directory does not resolve that child), and a git directory whose
  `commondir` names another repository. A worktree or submodule of a repository under the roots passes; anything
  pointing outside is refused with an error naming `source_roots`. When either location cannot be resolved, or D1's
  check fails, the request is refused before any configuration is written: the top level alone cannot say where git
  reads history. File and NATS sources, and SemSource's own branch worktrees, are unaffected.
- B: refuse every `.git` file on the add routes. Simpler, but refuses linked worktrees and submodules whose
  repository is already under the roots.
- C: also enforce D3 at every ingest, carrying `source_roots` into the git-source component. Closes the window where
  the file is rewritten after admission, but breaks file-configured worktrees whose repository lies outside the
  roots (the roots govern only the external routes today), and still trusts `objects/info/alternates` and
  `commondir`, which point git elsewhere just as well.

## Risks / Trade-offs

- A writer who can change a registered repository's git files after admission can still redirect history (D3-A);
  marked `// shortcut:` at the check, upgrade path D3-C plus alternates if a consumer grants write access to roots.
- One extra `git rev-parse` per ingest and per poll tick (default every 30 s, `handler/git/handler.go:68`);
  negligible beside `git log`.

## Migration Plan

The beta.12 adoption note and the ROADMAP beta.12 bullet say: a `git` or `repo` source at a subdirectory of a
checkout is refused; register the code folder as `ast` and the checkout's top level as `git`. No entity ID changes:
sources that ingest today at a top level keep their slug and commits.

## Open Questions

None open. All were ruled on PR #512 on 2026-11-30 by design judges (codex gpt-6.2-astra, high) under
hold-my-beer; the proposal's own approval is still owed.

1. D3, the rule for a `.git` file on the add routes: **decided A**, then **widened** by the approval judge to every
   path-based `git` or `repo` add whatever form `.git` takes — the registered directory passes every existing
   `source_roots` guard and is the resolved top level, and the git directory and common directory, each resolved
   independently with links followed, lie inside an allowed root; a failed or unresolvable check refuses before
   configuration is written.
2. Should a file-configured subdirectory source fail its start? **Decided no** — the supervised seed retry stays,
   because a clone or volume mount can become ready after start (`component.go:245-252`). Every attempt, and every
   poll re-ingest, requires the registered directory to be the resolved top level before reading history or
   publishing; while it resolves to an enclosing repository, the seed error names both paths and the source stays
   unready.
3. Does the poll's own HEAD probe need the check? **Decided yes** (approval judge): the poll reads HEAD before any
   re-ingest, so the check runs before that read too, and a refusal is detected even when the enclosing repository's
   HEAD equals the SHA last observed.
