Drafted-by: claude (claude-opus-5-5, high). Lines opened at `main` `b36cd36` and #554's head `242f5e86`. Revised to the
judge ruling on #558 (https://github.com/C360Studio/semsource/pull/558#issuecomment-7386586846): not approved at
`sha256:ca9d1b9ac7ad`; Open Questions 1-4 = A, with D2 and D3 replaced by the ruling's wording.

## Context

- **Status path.** Each source builds an `internal/sourcestatus.Report` (decoded strictly by source-manifest), the
  aggregator copies it into `SourceStatus` (`processor/source-manifest/status.go` `buildStatus`), and the payload is
  served raw by the NATS status reply, HTTP `/source-manifest/status` and MCP `source_status`
  (`processor/mcp-gateway/tools.go` `sourceStatus`). A field added to both structs reaches every surface.
- **Git source.** `buildStatusReport` (`processor/git-source/component.go`) sets `ErrorCount` from ingest errors,
  `Handler.WatchErrorCount()` and publisher loss, and `LastError` from `c.seed.LastError()` only. The seed calls
  `Handler.IngestEntityStates`, which runs `resolveRepoPath` (for a URL-only source, `workspace.EnsureRepo`: fetch and
  `pull --ff-only`). Each poll of a URL-only source runs `followRemote` (fetch, then HEAD must equal `@{upstream}`),
  then reads HEAD and, on a change, rebuilds and sends a change event (`handler/git/handler.go` `pollLoop`, #545).
- **Readiness.** `status.phase` keys on per-source phases and seed loss (`ingestion-readiness` "Ready means seeded");
  a failed poll leaves the source `watching`. The health payload already reports `degraded` when any source has
  `error_count > 0` or a `last_error`.
- **In flight.** PR #554 (#549) changes the same seed-to-watch sequence: `IngestSeed` returns the states and a
  `Seed{RepoPath, Head}` (the HEAD the branch state was built from), and `WatchSeeded` starts `pollLoop` from
  `Seed.Head` without contacting the remote. A successful seed calls `RecordAttempt(nil)` before starting the watch;
  an exhausted seed returns before starting it. It leaves `last_error` for a failed poll to this change.

## Goals / Non-Goals

Goal: from one `source_status` read, a caller can tell which commit each repository's graph rests on, when the source
last reached its remote, and why it stopped if it did. Non-goals are in `proposal.md`.

## Decisions

### D1 Two fields on the report and the served status

`sourcestatus.Report` and `SourceStatus` gain `HeadCommit string` (`head_commit`, full 40-hex SHA, omitempty) and
`LastFetchAt *time.Time` (`last_fetch_at`, omitempty); `buildStatus` copies them. Only `git-source` sets them.

### D2 What the handler records

`Handler` keeps a mutex-guarded freshness snapshot read by a new `Freshness()` accessor. Status never reads HEAD.
- `head`: on a successful seed, `IngestSeed`'s `Seed.Head` (#554); on a changed poll, the SHA used to build the
  emitted states, recorded once the change event is handed off on the channel (where `pollLoop` advances `lastSHA`).
- `fetchedAt` (ruling wording): for a URL-only source, record the seed's successful clone or pull. On each poll
  advance `last_fetch_at` once `followRemote` succeeds, including when HEAD is unchanged. A fetch, fast-forward or
  upstream-tip failure keeps the prior time. If the subsequent HEAD read or rebuild fails, retain the new fetch time,
  keep the prior `head_commit`, and set `WATCH_FAILED`. Clear that error on the next fully successful poll,
  including an unchanged-HEAD poll. A path source omits the fetch time. No write happens inside `resolveRepoPath`,
  which `followRemote` calls before its tip check, so a rewound remote cannot advance the time.
- `pollErr`: the cause and time of the active poll failure, as above.

### D3 `last_error`

Report the active poll error when present, otherwise use the seed supervisor's existing error (ruling wording). A poll
error is `{code: WATCH_FAILED, message: <cause>, timestamp: <time of the failure>}`; `WATCH_FAILED` is the existing
code for polling that failed after the initial seed completed (`processor/source-manifest/payload_status.go`). A
seed error and a poll error are never both active on a running source (see Context), so there is no comparison.

### D4 Phase and health are unchanged

A failing poll does not change the source phase or `status.phase`. The seed-readiness contract, its seed-loss rule
included, is kept; a remote outage after seeding shows on the affected source's entry (D1, D3).

### D5 Guidance

The `source_status` tool description (`processor/mcp-gateway/component.go`) gains one sentence: per git source,
`head_commit` is the commit whose states were built and handed to publication (delivery and indexing can still be in
flight), `last_fetch_at` the last successful fetch, and a failing poll shows in `last_error`. `deploy/dogfood/README.md` "Rules for agents" gains a bullet: a `git-source-*` entry whose
`last_fetch_at` is older than two poll intervals (10 minutes on the mini) or that carries `last_error` is stale;
compare `head_commit` with `git ls-remote <url> main` before trusting an absence on recent code. A matching SHA alone
does not show that a new symbol is queryable yet; `index.ready` still gates lookups.

## Risks / Trade-offs

- `head_commit` can be ahead of what reached the graph when publishing partly fails or is still in flight;
  `lost_total`, `error_count` and `index.ready` say so, and the guidance names it.
- Builds on PR #554 (`Seed.Head`) in the same two files; implementation starts once #554 merges (milestone order #549 before #541) and
  merges `main` rather than rebasing. The tool description line is also edited by PRs #550, #552 and #553.
- The health payload keeps its cumulative `error_count > 0` rule, so health stays `degraded` after a recovered fetch;
  out of scope here.

## Migration Plan

Additive JSON fields; no identity, storage or configuration change. The producer and consumer of `Report` ship in one
binary, so the strict decode cannot see an unknown field from a mismatched peer.

## Open Questions

All decided by the judge ruling on #558 (https://github.com/C360Studio/semsource/pull/558#issuecomment-7386586846):

1. Which commit `head_commit` names: A, the SHA used to build the states handed to publication (`Seed.Head`, then
   each handed-off change event); no fresh HEAD read for status.
2. Whether a failing poll changes `status.phase`: A, no; the seed-readiness contract is kept (D4).
3. The `last_error` code for a failed poll: A, `WATCH_FAILED` with cause and timestamp; no stderr classification (D3).
4. Which sources carry the fields: A, each repository's `git-source` entry only.
