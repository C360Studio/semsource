# A git source's status names the commit its graph rests on and when it last fetched

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:17d493b1c2e1
Track: design (adds a spec Requirement).

## Why

On the mini (#540, point 2) every status signal read `phase: ready`, `index.ready: true` and `lag: 0` while all six
remote sources were a day behind `main`. `source_status` and `/source-manifest/status` carry no per-source commit or
fetch time, so a caller cannot tell a stale graph from a fresh one. Since #545 a failed poll is counted on
`error_count`, but `last_error` comes only from the seed supervisor (`processor/git-source/component.go`
`buildStatusReport`), so the reason a source stopped following its remote is in a log and nowhere else.

## What Changes

- **Each git source reports `head_commit`**: the full SHA used to build the git states handed to publication (the
  seed's `Seed.Head` from #554, then each poll whose change event was handed off). Status never reads HEAD again.
- **A URL-only git source reports `last_fetch_at`**: the seed's successful clone or pull, then each poll whose
  `followRemote` succeeds, unchanged HEAD included. A path source, which never fetches, omits it.
- **A failed poll sets `last_error`** (`WATCH_FAILED`, with the cause and timestamp), cleared by the next fully
  successful poll. An active poll error is reported; otherwise the seed supervisor's error, as today.
- Both fields travel on the internal report (`internal/sourcestatus`) and the served `SourceStatus`, so the NATS
  status reply, HTTP `/source-manifest/status` and MCP `source_status` carry them unchanged.
- **Guidance**: the `source_status` tool description and `deploy/dogfood/README.md` "Rules for agents" say how to read
  freshness: compare `head_commit` with the remote, read `last_fetch_at` against the poll interval, and read
  `last_error`.
- Consumers: SemTeams and SemDragon can show per-source freshness; no field is removed or renamed.

## Capabilities

`ingestion-readiness`: one ADDED requirement.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another (design § Open Questions).

- `head_commit` names the commit whose states were built and handed to publication, not the checkout's HEAD; a
  pulled commit whose rebuild failed leaves `head_commit` on the older commit, with `last_error` saying why. Handed
  to publication is not yet queryable: delivery and indexing can still be in flight.
- A failing poll does not change `status.phase`: the seed-readiness contract, its seed-loss rule included, stays as
  it is. A remote outage after seeding shows on that source's own entry.
- Every failed poll is reported as `WATCH_FAILED`, with the cause and its time; git's error output is not
  classified into unreachable and authentication codes.
- Only each repository's `git-source-*` entry carries the two fields: that source owns the fetch. The code, doc and
  config sources built from the same repository do not repeat them, which would imply knowledge of their progress.

## Non-goals

Comparing against the remote's tip on each status read (that would contact the remote per request); freshness of
multi-branch worktree children beyond `head_commit`; the workbench UI and GraphQL views; the aggregate health flag's
existing `error_count > 0` rule; SemEngine. Every new or modified test carries a `// spec:` citation and asserts
literal expected values.
