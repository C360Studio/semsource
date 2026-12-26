# An object-store source names every gone object in each retraction

Approved-by:

Track: design (adds an `object-store-source` Requirement and a graph read at start, a boot path). No gate file.

## Why

#449: the staleness pass reads a request's absent set as the complete list of what is gone, and treats every other
owned path as present (`processor/supersession/lifecycle.go:527-540`; `entity-staleness` spec). objectstore-source
sends only the keys removed since the last poll, then forgets them (`processor/objectstore-source/component.go:434-455`).

- Deleting `a` and then, one poll later, `b` ends with only `b` marked stale: the second request clears `a`.
- Watch mode sends one request per removed key (`component.go:531`); absent-set requests never merge, so deleting
  over 256 objects during a long pass loses the rest to the queue bound. A refused request's keys are already forgotten.
- After a restart the source knows nothing it removed before. The first request clears every earlier marker, and an
  object deleted while the service was down is never marked (#449 comment 1).

## What Changes

- The source keeps the set of gone keys (owned documents its completed listings no longer show); a removed key joins,
  a key listed again leaves. Every request sends the whole set.
- At start, after the first completed listing, the source lists its own document entities in the graph (one paged
  `graph.query.prefix` over `<org>.<platform>.<system>.web.doc.*`, owner fact equal to this bucket's) and adds each one
  the listing does not show. Until that read succeeds the source sends no request, so it never clears a marker it
  cannot vouch for; a failed read is tried again on the next poll.
- At most one request per source is in flight. Removals that arrive meanwhile, and a refused or failed request, leave
  the request owed; it is sent with the current set when the one in flight answers, or on the next poll.
- Once the read succeeds the source sends one request even when nothing is gone, so an object that came back while
  the service was down has its marker cleared.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Restart: read the graph at start (recommended).** Fixes both restart cases above for one paged listing of this
  source's documents per start. Alternative: list both as accepted limits; a restart then drops earlier markers on
  the next deletion, and objects deleted while down stay live until a re-seed.
- **No request until the start-up read succeeds (recommended).** An unreachable graph delays marking but never clears
  a marker wrongly. Alternative: send the in-memory set meanwhile, clearing the markers the read exists to keep.
- **The gone set is not trimmed (recommended).** It holds every owned document still in the graph that the bucket no
  longer has, so it grows with deletions; the request carries it whole. Limit, marked as a shortcut: about 10,000 gone
  keys of 80 bytes fill NATS's default 1 MiB payload, after which the trigger is refused and logged as failing.
  Alternative: a new "present set" oracle in the lifecycle contract, a cross-capability change.

## Cost and risk

About 150 lines in `processor/objectstore-source`, plus tests. One graph listing of this bucket's documents (not
passages) per start; marking after a restart waits for it.

## Non-goals

- Changing the lifecycle request contract or the staleness pass.
- The add-side refusal in #449 comment 3: a refused publish already invalidates the key (`component.go:319`, `:547`).
- #496 (a pass that misses the entity). Every later request and start names the key again, but sending again until a
  pass confirms the mark stays #496's. #489 (a test's watch) is untouched.

## Consumers

SemTeams and SemDragon agents reading an object-store bucket's documents stop seeing deleted objects as live.
