# Design: a runtime removal of a discovered submodule follows it across pin moves

## Context

- A runtime removal writes the component back with `enabled: false` (`internal/sourcespawn/sourcespawn.go:369`).
  Boot reconcile skips a disabled name when putting (`cmd/semsource/discovery.go:287`) and when retiring
  (`discovery.go:320`), so a disabled envelope is never re-enabled and never deleted.
- Submodule entries come from `subwatch.Expand` (`internal/subwatch/subwatch.go:96-136`): one ast, docs and config
  entry per materialized pin, all rooted at `<parent checkout>/<submodule path>`. Names carry the SHA: ast through
  `version` (`internal/sourcespawn/components.go:100`), docs and config through `project + "-" + sha12`
  (`subwatch.go:124,131`); the suffix `via-<parent>-<path>` (`subwatch.go:105`) has none. A pin move, or a URL-only
  move (a fork at the same commit), therefore builds three new names over the same root.
- Each boot records the names it admitted per parent (`discoveryPlan.record`, `discovery.go:191`); a recorded name
  nothing builds any more is retired only if enabled. The pending record (`pendingRecord`, `discovery.go:224`) holds
  the previous and the new names while puts and deletes are in flight.
- The runtime check compares boot's `Admitted` pins (path to `"<sha> <project>"`, every materialized pin, disabled
  or not) with `subwatch.Pins` now (`processor/source-manifest/discovery.go:225-231, 283-309`): a moved pin is
  `changed` and sets `restart_required`, even when every component of that link is disabled.

## Goals / Non-Goals

Goals: a removal of a discovered submodule component survives a pin move of its link; the stale disabled envelope
is deleted in the same pass; a fully removed link never asks for a restart. Non-goals are in `proposal.md`.

## Decisions

### D1. A removal belongs to the link and the kind

The unit carried forward is one component kind of one link, matching what a runtime removal acts on (one instance
name). Carrying "the whole submodule" when one kind was removed would turn a docs-only removal into a code removal.

### D2. Matching a recorded disabled name to this boot's component

In `reconcileDiscovery`, before the put loop, for each submodule owner that did not fail:

- `stale` = names in the previous record for this owner (`kind submodule`, same parent) that this boot does not
  build, whose envelope in effect exists and is disabled.
- For each `old` in `stale`, find this owner's desired name `new` with the same factory (`have.Name`, e.g.
  `ast-source`) and the same roots (`sourcespawn.ComponentRoots` over both configs: the cleaned checkout path).
  Roots, not name text: the stored config names the path exactly, while slugs can collide.
- On a match: `want := plan.desired[new]; want.Enabled = false`, put it unless the envelope in effect already is
  that, then delete `old`. Put before delete, so a stop between them leaves the removal held by the new name; the
  pending record already names `new`, and `old` stays recorded until the next record drops it, so a later boot
  finds `old` still disabled and deletes it (idempotent).
- The existing put loop then skips `new` (disabled); `retires` is unchanged; `manifestDelta` already lists `old`
  as gone once deleted, and leaves `new` out of the manifest sources because it is disabled.

At most one match per `old`: one link has one component per factory. No match (the link's path changed, or the
link is gone): nothing is carried and `old` stays, as today. A failed owner (listing failed, awaiting checkout)
keeps its record and carries nothing.

### D3. The runtime check ignores a fully removed link

After the writes, reconcile computes, per submodule owner, the submodule paths whose every desired component is
disabled in effect, and passes them on that owner's `DiscoveryWatch` as `Removed` (a set of paths relative to the
parent checkout, the keys `Admitted` uses). `checkWatch` drops `changed` and `removed` entries for those paths:
a restart starts and stops nothing for them. An `added` entry cannot name such a path (it is admitted). A link with
any kind enabled keeps today's report.

## Risks / Trade-offs

- No re-enable path for a removed discovered component, before or after this change; the accidental one (a pin
  bump) goes away. Recorded as a non-goal; a follow-up issue if an operator asks.
- A rename of the submodule path is a new link and is admitted enabled. Realistic but rare; the operator removes
  it again.
- The fully removed link's status stays silent if its pin moves to a commit that fails to materialize: a restart
  would change nothing running, so this is correct.

## Open Questions

None open: the owner chose option A and the `restart_required` rule (PR #913, comment 8149771467). D1–D3 carry
recommended options the approval accepts.

## Tests

Unit tests over the fake config store in `cmd/semsource` (tasks 1.1, 1.2) and over `checkWatch` with a real
two-commit submodule fixture in `processor/source-manifest` (task 2.1); each cites the new or the changed Requirement.
