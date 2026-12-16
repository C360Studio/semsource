# The sweep after a restart is no longer lost because the graph was not up yet

Approved-by:

Track: design (adds a Requirement to `entity-staleness` and changes the staleness service's boot path).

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

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Passes wait for the graph after a start (recommended).** Triggered by every start. Users see files deleted or
  restored while semsource was down get the right marker on the next boot. It adds one tiny query per start and no
  extra passes. If the graph still does not answer after a minute, the service warns and reports itself degraded.
- **A refused sweep is sent again (recommended).** Triggered when the staleness service is not listening yet or its
  queue is full. The sources start about 6 milliseconds before that service listens, so this is a near miss in the
  test's log, not something we saw happen.
- **A pass that fails for another reason is still not repeated (recommended).** For example, a graph error in the
  middle of a later listing. We have not seen it for these sources. Covering it means a recurring sweep, and each one
  costs about 3 minutes of queue time per root on the mini, where passes already fill most of the time (#733).
  This is narrower than the issue's "or its pass fails", which is met for the boot race it describes.

## Non-goals

- A recurring sweep for config and media sources; #733 is what would make one cheap.
- Changing the docs source, which checks the graph itself before each sweep (#738). That check becomes mostly redundant
  but harmless.
- Watch events or publishes that are lost while running (#461, #460), and objectstore-source.

## Consumers

SemTeams and SemDragon agents, through `code_search` and graph queries that demote stale entities.
