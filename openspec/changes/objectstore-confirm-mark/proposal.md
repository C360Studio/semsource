# An object-store source sends a retraction again until the graph shows it

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:15c3c8baa576

Track: design (changes when an accepted staleness request counts as delivered, an ack path, and adds an
`object-store-source` Requirement). No gate file.

## Why

#496, re-read against main 30d406f (after #449). objectstore-source now names every gone key in every request, so a
key is no longer forgotten. But it sends again only when a pass changes the gone set, after a refusal, or at the next
start (`processor/objectstore-source/component.go` `runRetractions`). An accepted request counts as delivered,
though acceptance only means queued (`graph/lifecycle.go` `PublishLifecycleTrigger`).

- The pass can still miss the document: its listing can omit a key overwritten while it runs (semengine#821, open).
- A pass that fails after acceptance is reported only in the staleness service's log, and is not retried: recurring
  requests leave `SeedSweep` unset.

Either way the deleted object's document stays live until the bucket next changes or the service restarts. A quiet
bucket may do neither for weeks; the #449 design lists this as an accepted limit pointing here.

## What Changes

- After a request is accepted, the source checks one poll interval later, with the same paged document listing the
  start-up read uses, that every gone key's document carries a staleness marker (or has no document in the graph).
- If one does not, the source sends the current set again. Checks repeat with the wait doubling up to 16 poll
  intervals, and stop once the graph agrees; a new deletion or reappearance starts over.
- A failed or truncated check listing sends nothing and is tried at the next check.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Confirm from the graph and resend (recommended).** Covers a missed document and a failed pass, for one listing of
  the bucket's documents per check while unconfirmed and none once confirmed. Alternative: set `SeedSweep` so the
  staleness service retries a failed pass; one line, but a missed document stays live.
- **Back off to 16 poll intervals (recommended).** Absent-set requests never merge in the staleness queue, so a fixed
  one-interval resend could stack redundant passes behind a long pass. Alternative: resend every poll interval.
- **Check documents, not passages: disclose (owner chose this, 2026-12-26; design.md Q2).** A pass that
  fails part-way can mark a document and miss one of its passages, which then stays live. Checking passages lists
  several times more entities, and a bucket with more than 200,000 of them would never confirm.
- **#891 stays separate (owner chose this, 2026-12-26; design.md Q1).** Its change-only request mode
  would forget a key once this check confirms it, so it reuses this change; taking it here adds the lifecycle
  contract, the staleness pass and the `entity-staleness` spec.

## Cost and risk

About 80 lines in `processor/objectstore-source` plus tests. One document listing per check while a gone key is
unconfirmed. A long staleness pass can cause one redundant resend per check, at most one in flight.

## Non-goals

- The reverse case (a reappeared object whose marker a missed pass did not clear), the lifecycle contract, and the
  staleness pass. #891's growing set stays disclosed.

## Consumers

SemTeams and SemDragon agents reading an object-store bucket stop seeing a deleted object as live when one pass missed it.
