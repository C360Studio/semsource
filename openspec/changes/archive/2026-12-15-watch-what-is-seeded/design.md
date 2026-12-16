# Design: one directory rule for seeding and watching

## Context

Read at `cb27f3d`; `fswatcher.go` is `handler/internal/fswatcher/fswatcher.go`.

- Docs and config seeding prune `handler.IsDefaultExcludedDir` (`node_modules`, `.git`) and nested repositories
  (`handler/doc/entities.go:319`, `handler/cfgfile/handler.go:110`, `:172`). Docs also prune `openspec/changes`, which the docs
  watch filters the same way (`handler/doc/watcher.go:88`).
- Image, video and audio seeding prune nothing (`handler/image/handler.go:173`).
- All five share one watcher. `skipsDir` (`fswatcher.go:287`) adds `vendor` and every dot-named directory, and judges the root by
  it too. `queue` drops a path that contains an excluded name followed by a separator anywhere, so `myvendor/` matches.
- `TestWatch_FollowsTheDirectoriesSeedingReads` runs the real docs, config and image handlers over one tree, under roots named
  `plain`, `.hidden` and `vendor`. At `cb27f3d` all nine cases fail, each naming the files seeded and never refreshed.

## Goals / Non-Goals

Goals: a file that docs or config seeding reads is refreshed when it changes. Non-goals: in the proposal.

## Decisions

### D1 Which side moves

- **A (recommended): the watcher uses `handler.IsDefaultExcludedDir`.** `ExcludeDirs` and the watcher's own list go, so the two
  cannot drift apart again. `queue` compares whole path segments with `handler.IsDefaultExcludedPath`. A root is judged as seeding
  judges it: any name but `node_modules` and `.git` is watched. Stored entities are untouched.
- **B: seeding also skips `vendor` and dot-named directories.** Fewer watches. It drops `.github` and agent documents, and the
  entities already stored stay live for ever: the sweep asks whether the file exists, and it does
  (`processor/supersession/lifecycle.go:517`). Marking them would need a change there too.

### D2 Media in `node_modules` and nested repositories

- **A (recommended): state the difference in the spec.** No code. A restart reads the files again, and its sweep marks deleted ones.
  **Owner decision 2026-12-15, passed on by the coordinator:** "#501: document the media gap and file an issue for it,". The gap is
  #757.
- **B: media seeding prunes them too.** Three handlers and `mediaPresent` change, about 15 lines. Stored entities below them are
  marked stale at the next start: still queryable, ranked lower.
- **C: the watcher enters them for media.** A new watcher option, and a watch on every directory of a dependency tree.

### D3 A root with no watch

- **A (recommended): `Start` logs one warning naming the root.** The issue asks that `Start` report it.
- **B: `Start` returns an error.** The config and media handlers then stop the watchers of their other roots.

Adopter seam: none. No setting or field changes; `fswatcher` is an internal package.

## Risks / Trade-offs

- More watches. On Linux one per directory, on macOS one open file per file as well. A directory that cannot be watched is logged by
  name, as today; a root where none can be is D3.
- Tools that rewrite a watched kind of file in a hidden directory, such as a build writing `.next/package.json`, now cause a publish
  each time the content changes. Seeding already reads those files.

## Migration Plan

None. No stored data changes.

## Open Questions

None beyond the decisions above.
