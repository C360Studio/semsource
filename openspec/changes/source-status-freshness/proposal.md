# A git source's status names the commit its graph rests on and when it last fetched

Approved-by:
Track: design (adds a spec Requirement).

## Why

On the mini (#540, point 2) every status signal read `phase: ready`, `index.ready: true` and `lag: 0` while all six
remote sources were a day behind `main`. `source_status` and `/source-manifest/status` carry no per-source commit or
fetch time, so a caller cannot tell a stale graph from a fresh one. Since #545 a failed poll is counted on
`error_count`, but `last_error` comes only from the seed supervisor (`processor/git-source/component.go`
`buildStatusReport`), so the reason a source stopped following its remote is in a log and nowhere else.

## What Changes

- **Each git source reports `head_commit`**: the full SHA of the commit its graph was last built from (the seed's,
  then each published poll's).
- **A git source with a remote reports `last_fetch_at`**: when it last fetched successfully (the seed's pull or a
  poll's fetch). A path source, which never fetches, omits it.
- **A failed poll sets `last_error`** (`WATCH_FAILED`, with the cause), cleared by the next successful poll. The
  more recent of the seed's error and the poll's is reported.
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

- `head_commit` names the commit the graph was built from, not whatever the checkout's HEAD is; a pulled commit
  whose rebuild failed leaves `head_commit` on the older commit, with `last_error` saying why.
- A failing poll does not change `status.phase`: `ready` keeps meaning "every source finished its seed". Staleness is
  read from the per-source fields, which the tool description and the dogfood rules now explain.
- Every failed poll is reported as `WATCH_FAILED`, with the cause in the message; it is not split into unreachable
  and authentication codes.
- Only the git source carries the two fields. The code, doc and config sources built from the same repository read
  the same checkout and do not repeat them; callers read the repository's `git-source-*` entry.

## Non-goals

Comparing against the remote's tip on each status read (that would contact the remote per request); freshness of
multi-branch worktree children beyond `head_commit`; the workbench UI and GraphQL views; the aggregate health flag's
existing `error_count > 0` rule; SemEngine. Every new or modified test carries a `// spec:` citation and asserts
literal expected values.
