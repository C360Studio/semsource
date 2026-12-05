# SemSource beta.13 — consumer adoption note

Audience: SemTeams, SemDragon, and any deployment moving from `v1.0.0-beta.12` to `v1.0.0-beta.13`. The SemEngine pin
is unchanged: `v0.1.0-alpha.8` plus untagged commit `b4def72` (`v0.1.0-alpha.8.0.20261127190819-b4def727267a`). This is
the delta since beta.12; the tag is tracked on #543. Coming from beta.11 or earlier, read the
[beta.12 adoption note](beta12-adoption-note.md) first: one reseed covers every break in the chain.

## What you must do

**1. Put every source you want to keep in `semsource.json`.** A source added at runtime (over HTTP, MCP or NATS)
lives only in the retained configuration in NATS. The reseed in item 2 empties NATS, so such a source is gone after
it. A store kept anyway loses it too: the composition generation moves from 6 to 7 (#540), so the first beta.13 boot
replaces the retained configuration with the file's, and the newer-file rule deletes retained-only components the
file does not declare. The file wins the other way as well: a source the file declares but that was disabled at
runtime comes back on. Remove it from the file first if it must stay off. Run `semsource validate` before you
restart.

**2. Provision fresh storage and re-ingest.** Some git branch entity IDs changed, and old false Go call edges are
cleared only by a reseed. There is no alias, rewrite, or migration. For Compose:

```bash
docker compose down -v   # removes the nats-data volume
docker compose up -d     # fresh provision + reseed from source
```

Wait for `/source-manifest/status` → `phase: "ready"`, then `index.ready: true`, before the first query. Two reasons
an in-place upgrade is not enough:

1. **Git branch IDs changed for two kinds of branch name** ([next section](#entity-id-changes-since-beta12)). IDs
   are never aliased or rewritten, so on a kept store beta.12's branch entity stays in `ENTITY_STATES` beside the
   new one, as an orphan.
2. **Old false Go call edges persist on a kept store.** Beta.12 linked `a.b.M()` and `f().M()` to an unrelated
   package function named `M` (#532). Beta.13 emits no such call. The initial index republishes every file without
   reconciliation, and SemEngine keeps a predicate the incoming payload omits, so the old
   `code.relationship.calls` fact stays. The next periodic sweep skips the unchanged file, so the false caller stays
   until that file changes. The reseed clears it.

**3. Move `code_impact` readers to the paged `dependents` object.** MCP `code_impact` nodes no longer carry the
12-per-role `relations` (#534). Each resolved symbol's direct dependents come back in a top-level `dependents` object,
keyed by the symbol's handle:

- `entries`: one per dependent, with `role`, `name`, `kind`, `path`, `line`, `handle`, `repository` and `test`,
  ordered production first, then by repository, path, line, role and handle;
- `total`, `offset` and `next_offset` (absent on the last page);
- `complete`: `false` when a read left a dependent out. The entries that were read stay listed.

`code_impact` takes `offset` (an integer ≥ 0) and `limit` (an integer 1–100, default 25). There is no cutoff, so a
symbol with thousands of callers pages. An out-of-range value is a tool error. The HTTP `code-context/impact` route
answers as before unless a request carries a `dependents` page.

**4. Pass `bodies: true` to MCP searches that read bodies.** MCP `code_search` and `doc_context` take `limit` (an
integer 1–50, default 20) and `bodies` (#539). Without `bodies`, a search returns headings: each node keeps its name,
path, lines or section, handle, `repository` and every truncation and failure signal, but not its body.
`bodies: true` gives the beta.12 reply. A non-integer or out-of-range `limit` is a tool error. These are the only two
tools that take either argument.

Exact reads differ. A node's full handle passed as the query answers that one entity. MCP `doc_context` returns a
passage handle's body when `bodies` is omitted, and only `bodies: false` suppresses it. MCP `code_context` has no
`bodies` option and returns the body, as do the HTTP `code-context` and `doc-context` routes. A body that cannot be
read leaves `body_reason`.

## Entity-ID changes since beta.12

Only git branch entities change, and only for two kinds of branch name (#558, which reads the branch name with
`git symbolic-ref` instead of `git rev-parse --abbrev-ref` plus `strings.TrimSpace`):

| Branch name | beta.12 instance | beta.13 instance |
| --- | --- | --- |
| A branch that shares its name with a tag (`main` with a tag `main`) | `heads_2fmain` | `main` |
| A name ending in bytes `TrimSpace` removed (`release` followed by U+00A0) | `release` | `release_c2_a0` |
| An ordinary branch, and a detached HEAD | `ordinary`, `HEAD` | unchanged |

Code, commit, document, config-file, url and media IDs are the same as in beta.12. Anything that stores or hard-codes
one of the changed branch IDs must re-resolve it after the reseed.

## Additions that need no action

- **MCP read tools name and scope a repository** (#529). Every `code_search`, `code_context`, `code_impact` and
  `doc_context` node with a handle, and every `graph_search` match, carries `repository`, the source system of its
  entity ID. Those four tools and the HTTP `code-context` and `doc-context` routes take an optional `repository`.
  An unknown value (an explicit empty one included), or one sent with `scope`, is refused as `invalid_request`.
  Requests without it are unchanged.
- **`source_status` reports freshness** (#541). Each `git-source-*` entry reports `head_commit` and, for a source
  configured by URL, `last_fetch_at`. A failed poll sets `last_error` (`WATCH_FAILED`) until a poll succeeds.
  `status.phase` keeps its meaning.
- **A remote repo source follows its remote** (#540, #549). Each poll of a source configured by URL fetches and
  fast-forwards its checkout, and a repo source's `poll_interval` reaches its git source. A commit landing during
  startup produces its change event on the first poll.
- **Go caller and implementer edges** (#532, #533). Method calls on a receiver or typed parameter link to the method,
  and a type that declares an interface's methods with supported signatures gets `implements`. Both are partial: an
  empty result is not proof of none. The coverage is in
  [`code-edges-by-language.md`](../design/code-edges-by-language.md).
- **`code_changes` reads only the two versions it compares** (#535).

## Known open items

- When the remote is rewound or diverges from the checkout, each poll fails until the upstream tip again contains the
  checked-out commit; it then recovers by itself.
- Per-branch git sources of a multi-branch repo read a local worktree and do not fetch.
- A watch edit to only an interface leaves stale `implements` edges until the next periodic sweep.
- #562, #563: known precision gaps in Go method edges. #567: concurrent local checkout changes can be observed out of
  step.
- **Post-tag check**: the mini moves to the released image under #544.

Questions: file a SemSource issue that references #543.
