# A git source's watch starts from the commit its seed published, and starts even when the remote is down

Approved-by:
Track: design (adds a spec Requirement; changes the git source's seed-to-watch boot sequence).

## Why

A git source seeds, then starts its watch (`processor/git-source/component.go:258`, `:287`). For a URL-only source,
`Watch` pulls again before the poll loop reads its first HEAD (`handler/git/handler.go:288`, `:308`). A commit pushed
between the two pulls becomes the poll's starting point and is never published until a later commit moves HEAD. A
path source has the same window: a commit made between the seed and `Watch` is the starting point. If `Watch`'s pull
fails (the remote is briefly unreachable), `startPolling` logs a `Warn` and returns (`component.go:350`), so the
source runs with no poll loop and never follows its remote again until a restart. Milestone I's acceptance (#544)
requires a push to appear within one poll interval of a restart; a missing loop defeats it. Found by the #545 review.

## What Changes

- **The watch starts from the commit the seed published.** The git handler remembers the HEAD each successful ingest
  built its entities from; the poll loop starts from it instead of the HEAD it reads when the watch begins. A commit
  that lands in between is published by the first poll.
- **Starting the watch does not touch the remote.** After a successful ingest, `Watch` reuses that ingest's checkout
  instead of pulling again. The first poll fetches (#545's per-poll fetch), so a remote that is down at watch start is
  an ordinary failed poll: counted, warned once and retried, with the loop running.
- A handler whose `Watch` is called with no earlier ingest resolves and pulls as it does today.
- Consumers: SemTeams and SemDragon read the graph through query and MCP; a commit landing during startup now reaches
  it within one poll.

## Capabilities

`typed-source-change-events`: one ADDED requirement.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another (design § Open Questions).

- When a source starts watching, its first poll compares against the commit the startup ingest published, so a commit
  that landed during startup is published within one poll instead of waiting for the next commit.
- Starting a remote source's watch no longer contacts the remote; if the remote is down at that moment the source
  keeps polling, counts each failed poll and recovers by itself instead of going without updates until a restart.
- After a remote is force-pushed backwards, a restart still publishes the checkout as it is; the first poll then
  reports the mismatch as a failed poll, as it does today for a running source. The startup ingest does not refuse.

## Non-goals

Making the seed's ingest refuse a checkout that is ahead of a rewound remote (design D3, option B); retrying a
`Watch` that fails for other reasons; `last_error` for a failed poll (#541); multi-branch worktree freshness;
SemEngine. Every new or modified test carries a `// spec:` citation and asserts literal expected values.
