# One rule for source readiness on status, capabilities and health

Approved-by:

Track: quick (modifies one `source-workbench` Requirement; no new Requirement, one capability, no gate file).

## Why

Reproduced on main at 3750fb1f by feeding source reports through the real aggregation (#452). One file that does not
parse leaves `/source-manifest/status` at `ready`, on purpose: its error count never falls. From the same report:

- `/source-manifest/capabilities` says the sources are degraded and marks the source list `not_ready`, so the workbench
  hides it. `/source-manifest/health` says unhealthy. Both last until restart.
- While sources are still seeding, the source list is also marked `not_ready`, although it is configuration.

The current spec asks for this: a nonzero error count makes the sources not ready. That scenario has to change.

The aggregate's rule alone would hide a real failure. By spec a failed git poll does not change the phase, and the
s3 fix in PR #951 does the same. A seed that keeps failing leaves the phase at `seeding` until the seed timeout. In
each case `last_error` is set while the failure lasts and cleared on recovery; a parse failure never sets it.

## What Changes

- Source readiness in capabilities, and `healthy` in health, follow the aggregate `phase` and nothing else.
- A source with a `last_error` is reported beside that: the source `reason` in capabilities and an unhealthy `Sources`
  row in health, with today's code and wording and no error detail. Error counts alone no longer trigger either.
- The source list is always advertised as ready.
- The workbench's Sources card shows that reason, one line. Today it shows only the state, so a failed poll would
  otherwise disappear from the page.
- `error_count` and `last_error` stay in status as they are.
- The Requirement's body is shortened to the 500 characters the spec check allows. What it no longer says is in its
  scenarios: product and project identity, compatible additions, and the project key, which gets a new scenario.

Consumers: SemTeams reads health; the workbench reads capabilities.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A failed poll does not make the service unhealthy (recommended).** When a git or s3 poll fails after seeding,
  health stays `healthy: true` with its `Sources` row unhealthy, and capabilities stays ready with a reason. The graph
  still answers, only not with the newest content. A consumer reading just the top-level `healthy` no longer sees it.
  Alternative: `healthy: false` until the poll recovers, which makes health disagree with status again.
- **Only the source list is served whatever the state (recommended).** The project summary and the predicate list
  still wait for the sources, as today. Alternative: advertise the predicate list too, which nothing asks for yet.

## Non-goals

- The aggregate phase, its seed timeout, and what each source counts as an error.
- Any other workbench change; how it polls and refreshes is #475.
- An s3 source with watching off never lets status reach `ready`: it reports the phase `ready`, which the aggregate
  does not know. Found here, older than this change, reported separately.
