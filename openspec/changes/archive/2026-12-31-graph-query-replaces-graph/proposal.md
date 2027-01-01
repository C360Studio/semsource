# A new graph query replaces the graph

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:fd3a539efb70

Track: quick (modifies one `source-workbench` Requirement and removes one; no new Requirement, one capability, no gate file).

## Why

After a truncated reply the graph panel merges the earlier graph into the new one and keeps the earlier selection
(#478). A user who investigates B still sees A selected and A's entities mixed in. Truncation is routine for a
much-used symbol: the pinned SemEngine v0.1.0-beta.2 (`pkg/fusion/engine_graph.go`) cuts at 256 relationships, 64 facts
per entity and 8 pieces of evidence each. Read on main at 6533cb7a, all of the issue still holds:

- `syncGraph` merges when `truncated` is set, and `GraphPanel` keeps a selection that still exists after the merge.
- The notice says "retry for a complete coherent revision". A retry meets the same caps.
- The backend stopped sending `view_revision` with fusion contract 2, so the revision, coherence and staleness code
  never runs on a live reply.

The merge was specified: a truncated reply was read as an update of one lasting view. Each reply is the answer to one
query, so what it leaves out says nothing about the earlier answer, and the earlier answer does not belong in it.

## What Changes

- Every reply that holds a graph replaces the graph on screen, truncated or not, and selects from that reply: the entity
  named like the query, otherwise the first resolved one. Today's rule for a first query then holds for every query.
- A truncated graph adds one line to "Limits of the graph shown": "Some facts, relationships or evidence may be missing."
  It names no cause, because the backend sets the same flag when a read failed.
- The `view_revision` parsing, the revision header, the staleness rules and the partial mode are deleted. A reply that
  still carries the field is accepted and the field ignored.

**Kept from #475:** a readiness check, miss, deferral, error or cancelled query leaves the graph and selection alone.
**Kept from #477:** the graph's limits and the last query's limits stay apart. Its accepted limit goes away: no item
outlives its own reply, so every item on screen is covered by the limits shown.

**Expanding from a shown entity** does not exist today. Choosing an entity, in the list or on the canvas, only selects it
and shows the facts and relationships already loaded; it sends no request. That stays as it is. #925 or a later
expand action would be its own action with its own rule for adding to the graph; nothing here prepares or blocks it.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Results no longer add up across queries (recommended).** To see A again after querying B, query A again. This
  replaces B's graph. Alternative: keep earlier graphs behind a switch, which is a new feature.
- **Running the same query again also resets the selection (recommended).** One rule for every reply. Alternative: keep
  the user's selection when the query text is unchanged.
- **Truncation joins the existing list of limits (recommended).** Alternative: a separate warning box, as today.

## Non-goals and limits

- For a question rather than a name, "the first resolved one" is first by handle, not the best match. Unchanged here.
- The notice does not say what was cut. The entity's detail already gives the count of omitted facts.
- No backend change, no expand action, no work on #925. No other sem* product consumes this.
