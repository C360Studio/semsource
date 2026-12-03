Drafted-by: claude (claude-opus-5-5, high). Lines opened at `main` `b36cd36`.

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
- **In flight.** PR #554 (#549) changes the same seed-to-watch sequence in `handler/git/handler.go` and
  `processor/git-source/component.go` and leaves `last_error` for a failed poll to this change.

## Goals / Non-Goals

Goal: from one `source_status` read, a caller can tell which commit each repository's graph rests on, when the source
last reached its remote, and why it stopped if it did. Non-goals are in `proposal.md`.

## Decisions

### D1 Two fields on the report and the served status

`sourcestatus.Report` and `SourceStatus` gain `HeadCommit string` (`head_commit`, full 40-hex SHA, omitempty) and
`LastFetchAt *time.Time` (`last_fetch_at`, omitempty); `buildStatus` copies them. Only `git-source` sets them.

### D2 What the handler records

`Handler` keeps a mutex-guarded freshness snapshot read by a new `Freshness()` accessor:
- `head`: set when `IngestEntityStates` returns states built at a HEAD, and when `pollLoop` sends a change event for
  a new HEAD (where it advances `lastSHA`). It names what was built and handed to publication; per-entity publish
  failures stay on `error_count` and `lost_total`.
- `fetchedAt`: set when `resolveRepoPath` completes `EnsureRepo` for a URL-only source (seed or `Watch`) and when a
  poll's `followRemote` succeeds. A rewound remote is a failed poll (#545), so it does not advance.
- `pollErr`: set with the cause on every failed poll (fetch or tip check, HEAD read, rebuild), cleared when a poll
  completes without one; it carries its time.

### D3 `last_error` merges seed and poll

`buildStatusReport` reports the more recent of `c.seed.LastError()` and the handler's poll error, the latter as
`{code: WATCH_FAILED, message: <cause>, timestamp}`. `WATCH_FAILED` is the existing code for "polling failed after
the initial seed completed" (`processor/source-manifest/payload_status.go`).

### D4 Phase and health are unchanged

A failing poll does not change the source phase or `status.phase`; the graph still answers for `head_commit`.
`ready` keeps its meaning, and staleness is read from D1's fields and `last_error`.

### D5 Guidance

The `source_status` tool description (`processor/mcp-gateway/component.go`) gains one sentence: per git source,
`head_commit` is the commit the graph was built from, `last_fetch_at` the last successful fetch, and a failing fetch
shows in `last_error`. `deploy/dogfood/README.md` "Rules for agents" gains a bullet: a `git-source-*` entry whose
`last_fetch_at` is older than two poll intervals (10 minutes on the mini) or that carries `last_error` is stale;
compare `head_commit` with `git ls-remote <url> main` before trusting an absence on recent code.

## Risks / Trade-offs

- `head_commit` can be ahead of what reached the graph when publishing partly fails; `lost_total` and `error_count`
  already say so, and the field's description names it.
- Conflicts with PR #554 in two files; implementation starts once #554 merges (milestone order #549 before #541) and
  merges `main` rather than rebasing. The tool description line is also edited by PRs #550, #552 and #553.
- The health payload keeps its cumulative `error_count > 0` rule, so health stays `degraded` after a recovered fetch;
  out of scope here.

## Migration Plan

Additive JSON fields; no identity, storage or configuration change. The producer and consumer of `Report` ship in one
binary, so the strict decode cannot see an unknown field from a mismatched peer.

## Open Questions

1. Which commit `head_commit` names. **A (recommended)**: the commit the graph was last built from (D2). B: the
   checkout's HEAD, which a failed rebuild would leave ahead of the graph.
2. Whether a failing poll changes `status.phase`. **A (recommended)**: no (D4). B: `degraded` while any git source's
   poll is failing, which would also fail every consumer gate on `phase == ready` during a remote outage.
3. The `last_error` code for a failed poll. **A (recommended)**: `WATCH_FAILED` with the cause in the message (D3).
   B: classify fetch failures as `SOURCE_UNREACHABLE` or `SOURCE_AUTH_FAILED` from git's stderr.
4. Which sources carry the fields. **A (recommended)**: `git-source` only. B: also the AST, doc and config sources
   expanded from the same repository, which would need the repo's handler shared across components.
