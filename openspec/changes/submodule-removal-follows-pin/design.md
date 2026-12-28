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
- For each `old` in `stale`, find a name `new` this owner builds with the same factory (`have.Name`, e.g.
  `ast-source`) and the same roots (`sourcespawn.ComponentRoots` over `old`'s stored config and over the config
  *this owner* built for `new`, kept per owner in `discoveryPlan.add`, never `plan.desired`, which holds the last
  builder's). Roots, not name text: the stored config names the path exactly, while slugs can collide (D4).
- On a match, and once D4 allows it: `want := plan.desired[new]; want.Enabled = false`, put it unless the envelope
  in effect already is that, then delete `old`. Put before delete, so a stop between them leaves the removal held by the new name; the
  pending record already names `new`, and `old` stays recorded until the next record drops it, so a later boot
  finds `old` still disabled and deletes it (idempotent).
- The existing put loop then skips `new` (disabled); `retires` is unchanged; `manifestDelta` already lists `old`
  as gone once deleted, and leaves `new` out of the manifest sources because it is disabled.

At most one match per `old`: one link has one component per factory. A failed owner (listing failed, awaiting
checkout) keeps its record and carries nothing.

**An unpopulated link holds its removals (judge round 1, comment 8149868466).** A plain clone of the parent, or a
checkout before `git submodule update --init`, keeps the gitlink but leaves the tree empty: the inventory lists the
path with a SHA and `Materialized: false` (`workspace/submodules.go:118-125`), and `subwatch.Expand` builds nothing
for it. Without a rule the parent succeeds, the record drops the old names, and when the tree is populated the
removal is lost. A nested link is hidden the same way: the inventory recurses only into a populated tree
(`workspace/submodules.go:127-130`), so after a plain clone `a/sub-b` is not listed at all under an empty `a`
(fixture `workspace/submodules_test.go:51-65, 123-146`; judge round 2, comment 8149931693).

So a `stale` name with no match is **held** when its root is at or beneath `<parent checkout>/<path>` of an
inventory entry with a SHA and no tree, comparing whole path segments (`a` covers `a` and `a/sub-b`, not `ab`).
A held name is recorded again for this owner, left in place, never retired. Once the subtree is visible at a later
boot (a nested link listed with its own entry), the usual rules apply to it at its own path: carry and delete when
populated, held again when empty, nothing when its gitlink is gone. `subwatch.Expand` also returns the unpopulated
paths, from the inventory it already reads.

No match and not held (the link's path changed, or the gitlink is gone): nothing is carried and `old` stays in the
configuration while the record drops it, as today. Only disabled names are held: an enabled recorded name for an
unpopulated link still retires.

### D3. The runtime check ignores a fully removed link

After the writes, reconcile computes, per submodule owner, the **fully removed** submodule paths: those whose
three kinds (ast, docs, config) are each disabled in effect, counting this boot's disabled components and its held
names alike, each at its own path (a held name's root relative to the parent checkout, so `a/sub-b`, not `a`;
a built name's root comes from this owner's own config, and a root outside the checkout counts for no path). It passes them on that owner's `DiscoveryWatch` as `Removed` (paths relative to the parent checkout,
the keys `Admitted` uses). `checkWatch` drops every pending entry (`added`, `changed`, `removed`) for those paths:
a restart starts and stops nothing for them. `added` arises for a held link whose tree is populated while running.
A link with any kind enabled, or with no recorded removal, keeps today's report, judged per path: populating `a`
while running still reports `a` `added` when `a` has an enabled kind, while a fully removed `a/sub-b` reports
nothing.

### D4. A name several parents build stays enabled unless every one carries a removal to it

`entityid.SystemSlug` of an absolute path is its folder name, so two `path` sources such as `/work/upstream/app`
and `/work/fork/app` build identical submodule instance names once their `lib` links reach one pin (review round
1; the defect itself is #914). One name has one enabled flag. Carries are collected per name first; then a name
is disabled, and the `old` names carried to it deleted, only when every owner whose `names` holds it carried a
removal to it. Otherwise nothing is carried to it: it stays enabled, the carrying owner's `old` names stay in the
configuration and leave its record (as a link with no match does), and boot logs a warning naming every parent
that builds the name and the name. Owner answer A, PR #913 comment 8153080708. A name in effect already disabled
and built by several owners stays disabled (Q1: reconcile never re-enables) and boot logs the same warning, since
a runtime removal of one shared envelope cannot say which parent it meant. Held names are per owner and unchanged.

## Risks / Trade-offs

- Same-folder-name parents (D4): a fork's removal of a shared submodule is not kept while upstream builds the same
  name, and a runtime removal of the shared name stops both. Both build identical entity IDs from one URL and SHA;
  the boot warning names the parents; #914 ends the sharing.

- No re-enable path for a removed discovered component, before or after this change; the accidental one (a pin
  bump) goes away. Recorded as a non-goal; a follow-up issue if an operator asks.
- A rename of the submodule path is a new link and is admitted enabled. Realistic but rare; the operator removes
  it again.
- A held link that is later deleted from the parent drops its names from the record and leaves its disabled
  envelopes, as a gone link does today (non-goal).
- Holding needs the inventory's SHA: a `.gitmodules` entry with no gitlink is not a link, and holds nothing.

## Open Questions

None open: the owner chose option A and the `restart_required` rule (PR #913, comment 8149771467), and A for
shared names (comment 8153080708). D1–D4 carry recommended options the approval accepts.

## Tests

Unit tests over the fake config store in `cmd/semsource` (tasks 1.1-1.4, including the boot between a plain clone
and submodule init, direct and nested, with all kinds and with one kind disabled) and over `checkWatch` with a real
two-commit submodule fixture in `processor/source-manifest` (task 2.1); two same-folder-name parents over one
fixture, both declaration orders, one and all kinds, a restart, already-disabled and held names (task 4.1); each
cites the new or the changed Requirement.
