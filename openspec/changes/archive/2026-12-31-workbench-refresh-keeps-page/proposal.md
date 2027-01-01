# A background refresh keeps the workbench page

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:a2ff0f7a8c36

Track: quick (modifies one `source-workbench` Requirement; no new Requirement, one capability, no gate file).

## Why

Reproduced on main at 3750fb1f with three browser tests, committed on this branch and failing there (#475, with #476):

- Every poll replaces the source list and project summary with "Loading…" until the replies arrive.
- Once everything is ready the page never checks again, so "Overall readiness: Ready" stays while the backend is down.
- From the code: a failed poll swaps the search and graph panels for an error page, and a panel whose capability turns
  `not_ready` clears its results. In watch mode a file save is enough.

The current Requirement asks only for polling while not ready and says nothing about what stays on screen.

## What Changes

- Inventory and summary show "Loading…" only before their first answer. If a later refresh of one fails, its last good
  data stays, with the reason next to it.
- A failed check shows the disconnected notice above the page instead of in place of it. Overall readiness reads
  "Unknown" until a check succeeds.
- A `not_ready` panel keeps its form, results and selection, shows the reason and disables submit and retry. A panel
  still resets when its route or contract changes.
- The poller keeps running after everything is ready, at a slower interval.
- The change is in `+page.svelte`, the existing poller and the three existing components. No new library or store.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Check every 30 seconds while everything is ready (recommended).** The next check can detect an outage. Each open
  page costs the backend three small reads per check. Alternative: 60 seconds, half the reads and a later warning.
- **Keep 10 seconds after a failed check (recommended).** The next successful readiness check clears the banner.
  Alternative: stay on the slower interval, and the banner can outlive a short restart.
- **A panel that has never been ready also shows its form, disabled (recommended).** One layout for every `not_ready`
  case, so nothing moves when it unlocks. Alternative: hide the form until the first ready, as today.
- **Another project key drops the old project's data (recommended).** Otherwise one project's results would sit under
  another's name after a restart with a different configuration. Alternative: leave it out as a limit.

## Non-goals

Parsing of reply fields (#477), the graph merge (#478), the Go readiness rule (#452), and any push channel.
