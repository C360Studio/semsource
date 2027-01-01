# The workbench says when an answer is incomplete

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:703600c676d5

Track: quick (modifies one `source-workbench` Requirement; no new Requirement, one capability, no gate file).

## Why

A search or graph reply can say that it is partial. The workbench drops those fields, so a user can see results,
"No exact result" or "No governed graph entities matched" without the accompanying limits (#477). Read on main at 60221964
against the pinned SemEngine v0.1.0-beta.2 (`pkg/fusion/contract.go`), which still sends all five fields:

| Field | What it means |
| --- | --- |
| `unhydrated` | matches that were found but could not be read |
| `damaged_entities` | damaged entities skipped, as the largest count from any one graph read; not a total |
| `bodies_not_indexed` | entities in the whole index whose full text the word index lacks; normal while indexing |
| `excluded` | terms the word search excluded, as `-race` in `go test -race`; search by meaning ignores them |
| `merge` | whether the word and meaning results were merged; absent for a symbol or path, or with no search by meaning |

Two nearby gaps have the same effect. When every match fails to load (`all_seeds_unhydrated`), both panels blame an
index that is not ready. A source body that failed to load (`body_reason`) reads "No source body was supplied."

An agent receives all of this. The workbench is there to show a person what an agent gets (owner, 2026-12-29).

## What Changes

- The reply parser reads the five fields and `body_reason`. It stops reading `unreadable_records` and `failed_records`,
  which the pinned fusion reply does not have and nothing shows.
- One small component lists plain sentences, for example "The word index lacked the full text of 3 entities. A word
  search could miss matches in that text." Both panels show it directly beside the results, the miss or the deferral.
- No note appears for an absent `merge`, an honoured `merged`, or an empty count or list. The title, "Limits of this
  answer", claims no fault, since a body count or an excluded term can be normal.
- In the graph panel a caveat belongs either to the graph on screen or to the last query's notice. A later miss, deferral
  or error does not remove the caveat of a graph that stays on screen.
- A deferral names its own cause, and a missing body says whether the read failed.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Show the caveats in full, always visible (recommended).** They matter most on a miss. The body count can recur while
  indexing continues. Alternative: one line that opens to the detail.
- **Show a failed merge as an agent gets it (recommended).** When the merge is not honoured, say that only the word search
  contributed. Show the supplied reason and code whenever present as plain text. Alternative: the code alone, which for
  a generic `internal` does not say what happened.
- **Show counts and causes of unread matches, not their handles (recommended).** Handles are opaque and no panel can
  open one that failed to load. Alternative: list the handles.

## Non-goals

Replacing the graph after a truncated reply (#478): until then, items kept from an earlier query carry only the latest
graph's caveat. Running every agent tool (#925), which can reuse the component. Any backend change. No other sem*
product consumes this.
