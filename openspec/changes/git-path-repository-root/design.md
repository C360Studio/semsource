Drafted-by: claude (opus, high). Lines opened at `main` `3b128a0`; D4 lines at `0103545`.

## Context

- **Git commands on a path source.** `resolveRepoPath` returns a configured path unchanged and probes submodules there
  (`handler/git/handler.go:354-358`). Every read then sets only `cmd.Dir`: `headCommitSHA` (`:424-426`),
  `currentBranch` (`:435-437`), `listCommits` (`:457-471`), and the submodule probe (`workspace/submodules.go:145-146`,
  `:207-208`, `:233-234`). `Ingest` (`handler/git/handler.go:127`), `IngestEntityStates` (`:200`) and `Watch` (`:253`)
  all pass through `resolveRepoPath`. The poll loop does not: it resolves the path once at `Watch`, then reads HEAD
  directly at start (`:273`) and on every tick (`:285`), re-ingests through `Ingest` (`:302-303`) only after the SHA
  comparison, and logs the new SHA on a failed re-ingest (`:307`). The component reaches the handler only through
  `IngestEntityStates` and `Watch` (`processor/git-source/component.go:296`, `:341`).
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
- **Boot reconciliation.** Discovery lists at the parent's path through `workspace.ListBranches`
  (`config/expand.go:230`, rescans `workspace/branchwatcher.go:67`) and `ListSubmodules`
  (`cmd/semsource/discovery.go:164`); both now refuse a non-top-level path with `ErrNotRepoRoot`
  (`workspace/workspace.go:436`), which expansion reports as `listing_failed` (`config/expand.go:232`). A failed owner
  keeps every name its previous record holds (`cmd/semsource/discovery.go:118`, `:197-205`) and `retires` never
  deletes a protected name (`:311`); the service manager then starts the configuration in effect
  (`cmd/semsource/run.go:174-195`). A record written by discovery before this fix can name a child whose path is the
  enclosing checkout or its worktree, a real top level.
- **Git behaviour, git 2.50.1 in a scratch directory:** a plain subdirectory's `--show-toplevel` is the parent
  repository; a `.git` file naming another repository's git directory keeps `--show-toplevel` at the registered
  directory while `git log` reads the other; a linked worktree reports its own top level and its main checkout's
  common directory. The image's Alpine git (`Dockerfile:27`) supports `--path-format=absolute`.

## Goals / Non-Goals

Goals: a git path source never reads a repository rooted above its registered directory, on any route; the external
add routes never admit history that lives outside `source_roots`. Non-goals: as `proposal.md`.

## Decisions

### D1 Where the top-level check runs, and how

- **A (decided; Open Question 2 ruled its retry, Open Question 3 its poll guard): one helper, called in
  `resolveRepoPath`, before each poll HEAD read, and in `ListBranches` and `ListSubmodules`.** Run `git rev-parse
  --path-format=absolute --show-toplevel` and compare it with the directory as files (`os.SameFile`, so a relative or
  linked path matches), removing only git's terminating newline. On a mismatch, wrap `ErrNotRepoRoot` and name both
  directories, before any history, HEAD or ref is read. The poll's initial (`:273`) and per-tick (`:285`) HEAD reads
  count a watch error, log both paths and no SHA, and send no event. Discovery is covered at boot and on every rescan.
- B: set `GIT_CEILING_DIRECTORIES` on every git command: every call site, `.git` files untouched, no remedy named.
- Adopter seam: a file-configured `git` or `repo` source at a subdirectory stops ingesting history; its status shows
  `last_error` naming both the registered directory and the enclosing top level, stays unready, and is retried like
  any failed seed; once the directory becomes a repository's top level (a clone lands), the next attempt ingests. The
  `repo` source's AST half keeps ingesting. Doing nothing after the upgrade leaves that source permanently seeding.

### D2 Refusal at the HTTP and MCP add routes

- **A (decided): `Enforce` takes the request context and, for a `git` or `repo` source with a path, keeps every
  existing path guard, then runs D1's check and D3's, and refuses before anything is written** (HTTP 403 with
  `VALIDATION_FAILED`, as today's allowlist refusals).
- B: rely on D1 at seed; the caller learns of the refusal only after a component was written and spawned.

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
- B: refuse every `.git` file on the add routes; refuses worktrees and submodules already under the roots.
- C: also enforce D3 at every ingest; breaks file-configured worktrees outside the roots, still trusts `alternates`.

### D4 A refused discovery parent at boot (review round 2, judge ruling B on #512)

- **A (recommended): a new discovery state, `refused`, and retirement of the parent's sole children.** `refused` is
  reserved for a confirmed mismatch: `RequireRepoRoot` wraps `ErrNotRepoRoot` only when both `os.Stat(dir)` and
  `os.Stat(top)` succeed and `os.SameFile` is false; a failed stat or git call (a checkout moved mid-probe) is a plain
  error, so the parent reports `listing_failed` and keeps its components. Expansion and submodule planning map
  `errors.Is(err, workspace.ErrNotRepoRoot)` to `refused`. A `refused` owner keeps no prior name, the next record drops
  them, and the existing `retires` deletes each previously recorded, enabled component that this boot neither
  discovers for another parent nor generates from the file and that no kept parent protects, before
  `checkBootCollisions` and the service manager read the configuration. A later boot that discovers them re-admits.
- Runtime (read-only, as the `restart_required` contract requires): when a parent admitted at boot is confirmed
  refused while running, the check (`processor/source-manifest/discovery.go:85`, `:114`) reports `refused` and each
  branch or submodule boot admitted for it as pending `removed`, with `restart_required: true`; when boot admitted none,
  the refusal is reported without `restart_required`. A lookup that cannot confirm reports `listing_failed` as today.
- B: keep `listing_failed` and add a typed flag. No new state value, but the same retirement rule hides behind a
  field consumers must learn, and the spec's state list stops describing what boot does.
- C: disable instead of delete. Discovery never re-enables a disabled component (`cmd/semsource/discovery.go:282`,
  owner ruling Q1), so a parent that becomes a top level again would stay dark.
- Adopter seam: SemDragon and SemTeams see a fifth `state` value. On a kept store the refused parent's old children
  stop starting, and status says why.

## Risks / Trade-offs

- A writer who can change a registered repository's git files after admission can still redirect history (D3-A);
  marked `// shortcut:` at the check, upgrade path D3-C plus alternates if a consumer grants write access to roots.
- One extra `git rev-parse` per ingest, poll tick (default 30 s) and listing; negligible beside `git log`.
- D4 retires on a refusal that is wrong only if git misreports the top level; the next good boot re-admits.

## Migration Plan

The beta.12 adoption note and ROADMAP: a `git` or `repo` source at a subdirectory is refused; register the folder as
`ast` and the top level as `git`. No entity ID changes for sources that ingest today at a top level.

## Open Questions

Questions 1-3 were ruled on PR #512 on 2026-11-30 by design judges (codex gpt-6.2-astra, high), hold-my-beer.

1. D3, a `.git` file on the add routes: **decided A, widened** to every form of `.git`; unresolvable refuses.
2. Fail a file-configured subdirectory source at start? **Decided no**: the seed retries, names both paths, unready.
3. Guard the poll's own HEAD probe? **Decided yes**, so a refusal shows even when the enclosing HEAD equals the last.
4. D4, a refused discovery parent's children: **recommended A**, amended per the re-approval judge (confirmed
   mismatch only; runtime reports the pending removals with `restart_required`).
