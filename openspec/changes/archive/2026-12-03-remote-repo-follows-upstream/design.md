Drafted-by: claude (claude-opus-5-5, high). Lines opened at `main` `da12a60`. Open Questions 1-3 decided by the judge ruling on #545 (https://github.com/C360Studio/semsource/pull/545#issuecomment-7379765443).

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
Reusing `EnsureRepo` keeps one pull path for boot and poll (origin check, token scoping, branch, submodules), and
fast-forwarding the shared checkout lets the AST, doc and config file watchers see the same commit. A failed
fast-forward takes the ordinary poll error path (D2).
Rejected: a fetch-only primitive comparing `origin/<branch>`; the checkout the other children read would still not move.

### D2 A failed fetch

Decided (Q2=A): every failed poll adds one to `watchErrors` and skips the tick; a cancelled context ends the loop
without counting. Per `runtime-telemetry` "Log severity is chosen by consequence", the loop logs `Warn` on entry into
failure (the first failure after a success, or at start) and `Info` once on recovery (the first success after
failures). The counter is the error visibility the owner scoped on #540.

### D3 `poll_interval` on every git child of a repo source

Decided (Q1=A): copied by a direct field copy in `expandSingleBranch`, `expandBranchSources` and `ParentCloneEntry`; empty stays empty, so the spawn default holds.

### D4 Composition generation

Decided (Q3=B). Advance the composition generation from 6 to 7 and record the generation-7 fingerprints. On the first upgraded boot, a generation-6 store takes the file's generated configuration, including the repo's declared git poll interval. The existing newer-file rule deletes retained-only components absent from the file. Before upgrading, include any runtime-added sources the operator intends to keep in the file.
An unchanged file declaring `poll_interval: 5m` generates a git child with `60s` before this fix and `5m` after it,
which `runtime-configuration` "A change to the generated composition requires a new generation" and the rule beside
`compositionGeneration` (`cmd/semsource/run.go`) cover. The fingerprint fixture passes sources to
`buildSemstreamsConfig` already expanded and declares no `repo` source, so generation 7 records the same
fingerprints as 6, as generation 6 recorded generation 5's for an opt-in change.

## Risks / Trade-offs

- Each tick now runs `git fetch` and `pull` (and `submodule update` when `.gitmodules` exists) per remote source:
  network load scales with sources / interval. At the mini's 6 sources and 5 m that is ~1 fetch a minute.
- A force-pushed remote leaves `pull --ff-only` failing every tick (D2 counts it; recovery is manual).
- A fetch holding the remote's lock past the interval delays the next tick; the ticker drops missed ticks.
- The first upgraded boot deletes retained-only components (sources added at runtime and absent from the file); an
  operator who keeps one must add it to the file before upgrading.

## Migration Plan

No identity or storage change. A redeployed host picks up D1 and D3 on its first boot: the generation-7 file is newer
than a generation-6 store (D4). ROADMAP beta.13 names the upgrade note on runtime-added sources.

## Open Questions

All decided by the judge ruling on #545 (https://github.com/C360Studio/semsource/pull/545#issuecomment-7379765443):

1. `poll_interval` reaches all three git children: A (single-branch, per-branch, parent clone).
2. A failing fetch: A, `Warn` on entry, `Info` once on recovery, every failed poll counted.
3. Composition generation: B, advance 6 to 7 (D4).
