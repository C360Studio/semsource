# The workbench says when an answer is incomplete

Approved-by:

Track: quick (modifies one `source-workbench` Requirement; no new Requirement, one capability, no gate file).

## Why

A search or graph reply can say that it is partial. The workbench drops those fields, so a failed or partial lookup
reads as "No code results were supplied" or "No governed graph entities matched" (#477). Read on main at 60221964
against the pinned SemEngine v0.1.0-beta.2 (`pkg/fusion/contract.go`), which still sends all five fields:

| Field | What it means |
| --- | --- |
| `unhydrated` | matches that were found but could not be read |
| `damaged_entities` | stored entities the graph refuses to read, left out of the answer |
| `bodies_not_indexed` | entities searched without their full text |
| `excluded` | terms the query excluded, with every entity holding one |
| `merge` | whether search by meaning took part |

Two nearby gaps have the same effect. When every match fails to load (`all_seeds_unhydrated`), both panels blame an
index that is not ready. A source body that failed to load (`body_reason`) reads "No source body was supplied."

An agent receives all of this. The workbench is there to show a person what an agent gets (owner, 2026-12-29).

## What Changes

- The reply parser reads the five fields and `body_reason`. It stops reading `unreadable_records` and `failed_records`,
  which the pinned fusion reply does not have and nothing shows.
- One small component lists plain sentences, for example "3 entities were searched without their full text, so a match
  there would be missed." Both panels show it directly beside the results, the miss or the deferral.
- In the graph panel a caveat belongs either to the graph on screen or to the last query's notice. A later miss, deferral
  or error does not remove the caveat of a graph that stays on screen.
- A deferral names its own cause, and a missing body says whether the read failed.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Show the caveats in full, always visible (recommended).** They are rare in a healthy setup and matter most on a miss.
  Alternative: one "may be incomplete" line that opens to the detail.
- **Show a failed merge's code, not its reason text (recommended).** The reason can name internal message subjects.
  Alternative: show the text as an agent receives it.
- **Show counts and causes of unread matches, not their handles (recommended).** Handles are opaque and no panel can
  open one that failed to load. Alternative: list the handles.

## Non-goals

Replacing the graph after a truncated reply (#478): until then, items kept from an earlier query carry only the latest
graph's caveat. Running every agent tool (#925), which can reuse the component. Any backend change. No other sem*
product consumes this.
