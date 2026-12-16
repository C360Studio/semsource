# The sweep after a restart is no longer lost because the graph was not up yet

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:8ad15e5caf6b

Track: design (adds two Requirements to `entity-staleness` and changes the staleness service's boot path).

Revised on the judge's ruling (PR #743): a first sweep that fails transiently is retried within the existing attempts.

## Why

#741: config, image, video and audio sources ask for one staleness pass per root after they start. A small source asks
within milliseconds. The staleness service accepts the request and runs it before the graph can answer a listing, so
the pass fails and nothing repeats it.

Reproduced at `7fd653f` (PR #743) by `TestE2E_ConfigAndMediaSweepAcrossRestart`, with two manifests and two
images: a manifest and an image deleted while semsource was down were both still unmarked 100 seconds after the
restart. They are then served as current until another delete or create under that root, or a restart that wins the
race.

This is an ordinary case: any small config or media source, on any restart.

## What Changes

- The staleness service still accepts requests at once, but runs no pass until the graph has answered one listing since
  the service started.
- A config or media source whose sweep request is refused sends it again every 30 seconds until it is accepted.
- That first sweep is tried up to three times when listing the graph or writing markers fails for a passing reason.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Passes wait for the graph after a start (recommended).** Triggered by every start. Users see files deleted or
  restored while semsource was down get the right marker on the next boot. It adds one tiny query per start and no
  extra passes. If the graph still does not answer after a minute, the service warns and reports itself degraded.
- **A refused sweep is sent again (recommended).** Triggered when the staleness service is not listening yet or its
  queue is full. The sources start about 6 milliseconds before that service listens, so this is a near miss in the
  test's log, not something we saw happen.
- **A first sweep that fails for a passing reason is tried again (ruled by the judge).** Triggered when the first config
  or media sweep after a start hits a timeout or a brief outage while listing the graph or writing markers. It starts
  over from fresh state, up to three attempts in all, and stops on success or when semsource stops. After the third it
  warns, as today. Lasting errors, such as a graph over the entity limit, are not tried again. It costs nothing unless
  a pass fails; then up to two more passes, about 3 minutes each on the mini, while other passes wait.

## Non-goals

- A recurring sweep for config and media sources, a second scheduler, a new setting, or repeating other failed passes.
- Changing the docs source, which checks the graph itself before each sweep (#738). That check becomes mostly redundant
  but harmless.
- Watch events or publishes that are lost while running (#461, #460), and objectstore-source.

## Consumers

SemTeams and SemDragon agents, through `code_search` and graph queries that demote stale entities.
