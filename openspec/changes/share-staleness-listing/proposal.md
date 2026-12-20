# Waiting staleness requests share one listing

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:0e72771eb20e

Track: quick (modifies one existing `entity-staleness` Requirement; no new Requirement, exported name, boot path,
durability or gate file; no `design_paths` are configured).

## Why

#733: every staleness pass lists the whole deployment, whichever repository it is for. Each repository asks for a pass
every 30 minutes on a timer started at boot, so with 6 repositories the requests arrive together and wait in one queue.
On the mini (beta.18, 66,198 entities) a pass took about 3 minutes at roughly 4 cores, and 24 of 25 passes changed
nothing. Each listing is dear because of C360Studio/semengine#1017, still open; this change cuts how many run.

## What Changes

When a pass starts a listing, the requests already waiting are noted. Each of them, when its turn comes, is judged from
that listing instead of a new one. One running pass and the queue order stay as they are.

- **Freshness.** A request accepted after the listing began cannot use it, and neither can a waiting request that a
  later one merged into. It lists again, and requests waiting at that moment share the new listing.
- **Order.** Nothing is reordered. Each pass still judges its own root's entities and reads the disk, or its absent
  set, when it runs.
- **Writes.** Successful marker changes, with their reasons and clears, and successful link replacements, removals
  included, are kept in the shared listing, so the next pass sees them. Without the links, a pass that marks a function
  stale could miss a link an earlier pass had just written to it, and leave it there.
- **Retries.** A re-run always lists again. A listing that failed, or that a failed pass used, is never reused.
- **Doc linker.** The listing keeps the head read before it. A passage newer than that still re-runs the pass, and a
  pass that writes markers still reads the head again, both as today.
- **Links-only passes** keep their own listing and both head checks. A kept listing is dropped across one.
- The listing is dropped once no waiting request can use it. The pass's log line says whether it used a kept one.

Six requests arriving together should need one or two listings instead of six: the first may start listing before the
rest arrive. With one repository, or requests that never overlap, nothing changes.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Deletes and object-store requests share too (recommended: yes).** The issue says they may need to stay out because
  their order matters. Order is kept for every request here, so leaving them out would add a rule and protect nothing.
- **Plan to measure on the mini with a temporary stack (recommended: yes).** This accepts the plan only. The stack
  starts only when the owner separately says so. No dogfood container or volume is there today, so one separate Tier 0
  stack would be seeded once, then run two resync cycles on main's build and two on this branch's, about three hours,
  and be removed. The alternative is the beta.18 numbers above, from an older build and store.

## Cost and risk

About 80 lines in `processor/supersession`, plus tests. A kept listing is older by the few seconds earlier passes took;
a change made in that time sends its own request, which lists again. A listing that leaves out a key being overwritten
(semengine#821) now does so for the whole batch, not one repository; the next cycle corrects it, as today.

## Non-goals

- The 30-minute interval, staggering, or the cost of one listing (semengine#1017).
- Sharing a listing with links-only passes or the version-comparison pass.

## Consumers

None directly. SemTeams and SemDragon agents get back the CPU that resync cycles take from their queries.
