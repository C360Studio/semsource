Drafted-by: claude (claude-opus-5-5, high). Lines opened at `main` `da12a60`.

## Context

- **Expansion.** A `repo` source with a URL expands to a git child `{Type: git, URL, Branch, Watch, ...}` with no
  `Path` (`config/expand.go` `expandSingleBranch`); the ast/docs/config children point at
  `<workspace_dir>/<url slug>`. `PollInterval` is not copied, so `gitComponentConfig`
  (`internal/sourcespawn/components.go`) writes `"60s"`. Per-branch children (`expandBranchSources`) and the parent
  clone (`ParentCloneEntry`) drop it too.
- **Watch.** `Handler.Watch` calls `resolveRepoPath`, which for a URL-only source calls `workspace.EnsureRepo`:
  `reconcileOrigin`, `git fetch origin`, `checkout <branch>`, `pull --ff-only`, then submodules. `pollLoop` then calls
  `rootedHead` (local `rev-parse HEAD`) each tick and re-ingests through a path-only `localCfg`, so nothing after
  `Watch` fetches.
- **Errors.** `Handler.watchErrors` feeds the git-source status `ErrorCount`
  (`processor/git-source/component.go`); `last_error` comes only from the seed supervisor.
- **Composition.** `compositionGeneration = 6` (`cmd/semsource/run.go`); the fingerprint fixture's git source sets no
  `poll_interval`, so its fingerprint is unchanged by this change (`go test ./cmd/semsource/` passes with the draft).

## Goals / Non-Goals

Goal: a remote source's checkout, and so the whole graph built from it, follows the remote within one declared poll
interval, and a fetch that cannot happen is visible. Non-goals are in `proposal.md`.

## Decisions

### D1 Fetch on every tick of a URL-only source

`pollLoop` receives the source config; when `GetPath()` is empty it calls `resolveRepoPath` (so `EnsureRepo`,
`RequireRepoRoot` and the submodule probe) before `rootedHead`. A path source is untouched: its owner moves it.
Reusing `EnsureRepo` keeps one pull path for boot and poll (origin check, token scoping, branch, submodules).
Rejected: a fetch-only primitive comparing `origin/<branch>`; the checkout the other children read would still not move.

### D2 A failed fetch

Every failed fetch adds one to `watchErrors` and skips the tick; a cancelled context ends the loop without counting.
Per `runtime-telemetry` "Log severity is chosen by consequence", the loop logs `Warn` on the first failure after a
success (or at start) and `Info` on the first success after failures. Open Question 2.

### D3 `poll_interval` on every git child of a repo source

Copied in `expandSingleBranch`, `expandBranchSources` and `ParentCloneEntry`; empty stays empty. Open Question 1.

### D4 Composition generation

Not bumped. A deployment that sets no `poll_interval` on a `repo` source generates byte-identical component config.
One that sets it differs only in that git child's `poll_interval`; with a retained store the retained value stays in
effect and the existing configuration-difference warning names the component. Open Question 3.

## Risks / Trade-offs

- Each tick now runs `git fetch` and `pull` (and `submodule update` when `.gitmodules` exists) per remote source:
  network load scales with sources / interval. At the mini's 6 sources and 5 m that is ~1 fetch a minute.
- A force-pushed remote leaves `pull --ff-only` failing every tick (D2 counts it; recovery is manual).
- A fetch holding the remote's lock past the interval delays the next tick; the ticker drops missed ticks.

## Migration Plan

No identity or storage change. A redeployed host picks up D1 on restart. D3 reaches a retained store only after a
`config_revision` bump (owner step at #544 if the mini should poll at `5m`).

## Open Questions

1. Which git children get `poll_interval`? (A, recommended) all three: single-branch, per-branch, parent clone.
   (B) single-branch only, as #540 names.
2. Logging a failing fetch? (A, recommended) `Warn` on transition into failing, `Info` on recovery, count every
   tick. (B) `Warn` every tick, as the HEAD-read failure does today.
3. Composition generation? (A, recommended) keep 6; operators bump `config_revision` to apply a declared interval.
   (B) bump to 7 so every upgraded deployment's file becomes newest; that also deletes retained-only components
   (sources added at runtime) on the first boot (`runtime-configuration` "A newer file replaces the retained
   components").
