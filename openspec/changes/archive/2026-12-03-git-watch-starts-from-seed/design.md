Drafted-by: claude (claude-opus-5-5, high). Lines opened at `main` `4d4a676`; the per-poll fetch is PR #545
(`followRemote`, branch `claude/remote-repo-poll-fetch` at `e4c3024`), which merges first. Revised to the judge ruling
on PR #554 (https://github.com/C360Studio/semsource/pull/554#issuecomment-7384363477): D1 replaced, D2 and D3 as
recommended.

## Context

- **Seed.** `runSeed` retries `ingestOnce` under `retry.Persistent()` (`processor/git-source/component.go:247`,
  `:258`; semengine `pkg/retry/retry.go:191`, 30 attempts). `ingestOnce` (`:302`) calls `IngestEntityStates`, which
  runs `resolveRepoPath` (`handler/git/handler.go:207`; for a URL-only source `workspace.EnsureRepo` at `:405`:
  fetch, checkout, `pull --ff-only`) and reads the HEAD it builds the branch entity from (`:220`, `:261`). It then
  publishes each state, counting a failed publication and going on (`component.go:302–339`).
- **Watch start.** After the seed, `startPolling` calls `Handler.Watch` (`component.go:287`, `:348`). `Watch` calls
  `resolveRepoPath` again (`handler.go:288`), so a URL-only source pulls a second time, then starts `pollLoop`
  (`:294`), whose baseline is the HEAD read after that pull (`:308`). Every tick compares `rootedHead` with that
  baseline (`:320`). On `Watch` error, `startPolling` logs `Failed to start git polling watcher, skipping watch` and
  returns nil (`component.go:350`); nothing retries it.
- **After #545.** Each tick of a URL-only source first runs `followRemote` (`resolveRepoPath`, then HEAD must equal
  `@{upstream}`); a failure is counted on `watchErrors`, `Warn` on entry, `Info` on recovery, and the tick skipped.
- **Window.** URL source: a push between the seed's pull and `Watch`'s pull is the baseline, never published. Path
  source: a local commit between the seed's HEAD read and `:308` is the same.
- **Ownership.** The component holds the concrete `*githandler.Handler` and one source config (`component.go:73–74`),
  and `runSeed` runs `ingestOnce` then `startPolling` in sequence. `Watch` has one caller (`:348`).

## Goals / Non-Goals

Goal: the first poll compares against the HEAD the seed built its branch state from, and a remote that is down when
the watch starts leaves a running, counting, recovering poll loop. Non-goals are in `proposal.md`.

## Decisions

### D1 The seed hands its checkout and HEAD to the poll loop

- **A (ruled).** Carry the resolved checkout path and the HEAD used to build the branch state from the successful
  seed into this source's poll loop. Pass those two values directly through the git component's startup sequence:
  a git-specific ingest entry point returns them beside the states (`IngestEntityStates` keeps its signature and
  drops them), `ingestOnce` returns them to `runSeed`, and `startPolling` passes them to a git-specific seeded watch.
  Start the first comparison at that SHA. Keep the existing standalone `Watch` behaviour for callers starting without
  a seed. Cost: two small handler entry points and three component signatures. Blast radius: `handler/git` and
  `processor/git-source`. No source-key scheme, shared mutable state, second HEAD read or duplicate ingest.
- **B (rejected by the ruling).** The handler records path and HEAD in a mutex-guarded map keyed by location. Solves
  a lookup this caller never needs, and poll-time ingests would overwrite startup state.
- **C.** Start every loop with an empty baseline, so the first tick always re-ingests: every boot re-publishes up to
  `max_commits` commits per source at the moment readiness is measured.

The SHA is the one the seed used to build the branch state; individual publication failures stay counted and do not
fail the pass, so it does not promise every entity reached the graph. Adopter seam: none outside these two packages;
the shared `SourceHandler.Watch` signature is unchanged.

### D2 Starting the seeded watch does not pull

- **A (ruled).** The seeded watch starts the loop on the seed's checkout and does not call `resolveRepoPath`; the
  first tick's `followRemote` fetches, and a failure there is #545's counted, warned, retried poll failure. A path
  source reads its local HEAD as before. The root check still runs on every tick (`rootedHead`); the submodule probe
  runs in the seed and on each URL-only tick (`followRemote`).
- **B.** Keep the pull and have `startPolling` retry a failed `Watch` with backoff until stop. More component code,
  no loop (and no counting) during the outage, and the extra pull reopens the window D1 closes.
- **C.** Keep the pull but start the loop when it fails. That failure then has no counted tick and no transition log.

Adopter seam: an operator sees a startup fetch failure as the source's error count rising and one `Warn`, not
`Failed to start git polling watcher`.

### D3 A seed on a checkout ahead of a rewound remote

- **A (ruled).** No change: the seed ingests the checkout; under D2 the first poll's tip check fails, counts and
  warns, and recovers if the remote returns to that commit.
- **B.** The seed applies the tip check. A rewound remote then fails all 30 seed attempts, and the source never seeds
  or watches until a restart after the operator removes the clone.

## Risks / Trade-offs

- D2 drops the boot-time second pull: the checkout is not refreshed until the first tick, one interval after the
  seed, whose fetch gets what the second pull would have.
- D3 accepts that after a rewind the graph can serve the ahead checkout while polls report the mismatch.
- Without #545 a URL-only source never fetches after the seed; this change relies on #545 landing first.

## Migration Plan

None: no identity, storage, configuration or composition change; a restarted source takes it on boot.

## Open Questions

Decided by the judge ruling on PR #554 (link above): D1 = A (direct seed-to-watch handoff), D2 = A, D3 = A.
