# SemSource stops sending messages nobody reads, and a full ingest queue no longer looks like a dead service

Approved-by: Coby Leuschke (2026-12-17) sha256:49848b095bd6

Track: design (touches the boot path and more than one capability).

## Why

#468, checked again at `b83f5d5`. SemSource puts its source list, its predicate list and a status message every 30
seconds on the same queue that carries entities into the graph. Only graph-ingest reads that queue, and it reads only
entities. The other messages sit there for an hour and take space from entities.

When the queue is full those messages are refused, and the log says "heartbeat publishing is failing — liveness will look
stale". Nothing looks stale: the status page and status query answer from memory. An operator debugging the real
problem is sent after a false one.

A code search of the C360Studio organization on 2026-12-17 found no reader. semspec and semdragon declare streams with
the same subjects in their own configurations, but nothing there subscribes to them. One answer does point at them:
adding a source replies `status_subject: graph.ingest.status`, which SemTeams passes on to its agent. A caller who
sends a status request there gets no answer.

## What Changes

- The three broadcasts go, with their retries, warnings and message types.
- The ingest queue accepts entities only.
- The add-source reply and the source lookup name `graph.query.status`, which answers.
- Docs that describe the broadcasts are corrected.

About 250 lines of code and tests go. The status, source and predicate answers over HTTP, NATS request and MCP do not change.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The broadcasts are removed, not given a reader (recommended).** Triggered on every start and every 30 seconds.
  Users see no change, except that the false warning is gone. Someone outside the organization who listens for these
  messages stops getting them and must ask for status instead; our guide already tells them to.
- **The queue is changed in place on the first start after the upgrade (recommended).** No reseed and no manual step.
  Entities waiting in the queue are kept. Old unread messages disappear by themselves within an hour. Going back to the
  previous version also works. A trial on a real NATS server confirmed all but the hour, which is the queue's existing limit.
- **The add-source reply keeps its status field and names the address that answers (recommended).** Triggered when a
  caller adds or looks up a source. They must send a request there; listening on it gives them nothing. The field name
  stays, so SemTeams needs no change.
- **The 30-second status refresh stays (recommended).** The time shown on the status page keeps moving on a quiet
  system, as today. Its setting keeps its name.

## Non-goals

- What happens to entities when the queue is full, its size, or its one-hour limit.
- Pushing status changes to consumers. Nobody has asked; polling is the documented way.
- Any change in semspec, semdragon, SemTeams or SemEngine.

## Consumers

SemTeams and SemDragon read status, sources and predicates through HTTP, MCP and NATS requests, which are unchanged.
SemTeams also relays the corrected status address.
