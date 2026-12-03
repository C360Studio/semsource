Drafted-by: claude (claude-opus-5-5, high). Lines opened at `main` `4d4a676`; the per-poll fetch is PR #545
(`followRemote`, branch `claude/remote-repo-poll-fetch` at `e4c3024`), which merges first.

## Context

- **Seed.** `runSeed` retries `ingestOnce` under `retry.Persistent()` (`processor/git-source/component.go:247`,
  `:258`; semengine `pkg/retry/retry.go:191`, 30 attempts). `ingestOnce` calls `IngestEntityStates`, which runs
  `resolveRepoPath` (`handler/git/handler.go:207`; for a URL-only source `workspace.EnsureRepo` at `:405`: fetch,
  checkout, `pull --ff-only`) and reads the HEAD it publishes the branch entity from (`:220`).
- **Watch start.** After the seed, `startPolling` calls `Handler.Watch` (`component.go:287`, `:348`). `Watch` calls
  `resolveRepoPath` again (`handler.go:288`), so a URL-only source pulls a second time, then starts `pollLoop`
  (`:294`), whose baseline is the HEAD read after that pull (`:308`). Every tick compares `rootedHead` with that
  baseline (`:320`). On `Watch` error, `startPolling` logs `Failed to start git polling watcher, skipping watch` and
  returns nil (`component.go:350`); nothing retries it.
- **After #545.** Each tick of a URL-only source first runs `followRemote` (`resolveRepoPath`, then HEAD must equal
  `@{upstream}`); a failure is counted on `watchErrors`, `Warn` on entry, `Info` on recovery, and the tick skipped.
- **Window.** URL source: a push between the seed's pull and `Watch`'s pull is the baseline, never published. Path
  source: a local commit between the seed's HEAD read and `:308` is the same. The handler is per component
  (`component.go:129`), and `Watch` has one caller (`:348`).

## Goals / Non-Goals

Goal: whatever HEAD the checkout holds after the seed, the first poll publishes it if the seed did not, and a remote
that is down when the watch starts leaves a running, counting, recovering poll loop. Non-goals are in `proposal.md`.

## Decisions

### D1 The poll baseline is the seeded HEAD

- **A (recommended).** `IngestEntityStates` records, on success, the resolved checkout path and the HEAD it read,
  keyed by the source's configured location (path, or URL and branch). `pollLoop` starts from the recorded HEAD when
  one exists, else from current HEAD as today. Cost: a mutex-guarded map on `Handler` and two lines in `pollLoop`.
  Blast radius: `handler/git` only. Forecloses nothing.
- **B.** Start every loop with an empty baseline, so the first tick always re-ingests. No state, but every boot
  re-publishes up to `max_commits` commits per source, a duplicate pass at the moment readiness is measured.
- **C.** Have the component pass the seeded HEAD to `Watch`. Changes the shared `SourceHandler.Watch` signature or
  the config type every handler reads.

Adopter seam: none outside `handler/git`. A caller that never ingests first sees today's behaviour.

### D2 Starting the watch does not pull

- **A (recommended).** When D1 has a record for the source, `Watch` uses its path and does not call
  `resolveRepoPath`; the first tick's `followRemote` fetches, and a failure there is #545's counted, warned, retried
  poll failure. Without a record `Watch` resolves as today. Cost: a branch in `Watch`. The root check still runs on
  every tick (`rootedHead`); the submodule probe runs in the seed and on each URL-only tick (`followRemote`).
- **B.** Keep the pull and have `startPolling` retry a failed `Watch` with backoff until stop. More component code,
  no loop (and no counting) during the outage, and the extra pull keeps the window D1 then has to close.
- **C.** Keep the pull but let `Watch` start the loop when it fails. The failure then has no counted tick and no
  transition log, unlike every later one.

Adopter seam: an operator sees a startup fetch failure as the source's error count rising and one `Warn`, not
`Failed to start git polling watcher`.

### D3 A seed on a checkout ahead of a rewound remote

- **A (recommended).** No change: the seed publishes the checkout; under D2 the first poll's tip check fails, counts
  and warns, as it does for a running source.
- **B.** The seed applies the tip check. A rewound remote then fails all 30 seed attempts, the source never seeds or
  watches, and it needs a restart after the operator removes the clone.

## Risks / Trade-offs

- D1 publishes, on the first poll, any HEAD the seed did not publish; a duplicate publication is not possible since
  the baseline equals what was published.
- D2 drops the boot-time second pull: for one interval after the seed the checkout is not refreshed. The seed's pull
  is seconds older, so the first poll fetches what the second pull would have.
- Without #545 a URL-only source never fetches after the seed; this change relies on #545 landing first.

## Migration Plan

None: no identity, storage, configuration or composition change; a restarted source takes it on boot.

## Open Questions

1. Baseline (D1): recommend A.
2. Watch start (D2): recommend A.
3. Seed on a rewound remote (D3): recommend A.
