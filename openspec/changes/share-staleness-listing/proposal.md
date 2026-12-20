# Waiting staleness requests share one listing

Approved-by:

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

- **Freshness.** A request accepted after the listing began lists again. So does a waiting request that a later
  identical one merged into: the later one may be about a change the listing missed.
- **Order.** Nothing is reordered. Each pass still reads the disk, or its absent set, when it runs.
- **Markers.** Markers a pass writes are applied to the kept listing, so the next pass sees them.
- **Retries.** A re-run always lists again, and a pass that fails drops the kept listing.
- **Doc linker.** The listing keeps the head read before it. A pass using a kept listing reads the head again just
  before linking, as a pass that wrote markers does today, because an earlier pass may have written links.
- **Links-only passes** are untouched: own listing, own head check on both sides.
- The listing is dropped once no waiting request can use it. The pass's log line says whether it used a kept one.

Six requests arriving together should need one or two listings instead of six: the first may start listing before the
rest arrive. With one repository, or requests that never overlap, nothing changes.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Deletes and object-store requests share too (recommended: yes).** The issue says they may need to stay out because
  their order matters. Order is kept for every request here, so leaving them out would add a rule and protect nothing.
  They reach the same marks as with their own listing, because the listing began after they were accepted.
- **Measure on the mini with a temporary stack (recommended: yes).** The mini holds no dogfood container or volume
  today, so the "before" needs a fresh seed of the six repositories. One separate Tier 0 stack is seeded once, then
  runs two resync cycles on main's build and two on this branch's: about three hours of mini time. I ask again before
  starting it and remove it afterwards. The alternative is the beta.18 numbers above, from an older build and store.

## Cost and risk

About 60 lines in `processor/supersession`, plus tests. A kept listing can be older when the last repository in a batch
is judged, by the few seconds the passes before it took. A change made in that time sends its own request, which lists
again. A listing that leaves out a key being overwritten (semengine#821) now does so for the whole batch instead of one
repository; the next cycle corrects it, as today.

## Non-goals

- The 30-minute interval, staggering, or the cost of one listing (semengine#1017).
- Sharing a listing with links-only passes or the version-comparison pass.

## Consumers

None directly. SemTeams and SemDragon agents get back the CPU that resync cycles take from their queries.
