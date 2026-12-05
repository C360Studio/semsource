# SemSource beta.13 — consumer adoption note

Audience: SemTeams, SemDragon, and any deployment moving from `v1.0.0-beta.12` to `v1.0.0-beta.13`. The SemEngine pin
is unchanged: `v0.1.0-alpha.8` plus untagged commit `b4def72` (`v0.1.0-alpha.8.0.20261127190819-b4def727267a`). This is
the delta since beta.12; the tag is tracked on #543. Coming from beta.11 or earlier, read the
[beta.12 adoption note](beta12-adoption-note.md) first: one reseed covers every break in the chain.

## What you must do

**1. Put every source you want to keep in the config file the stack mounts.** A source added at runtime (over HTTP,
MCP or NATS) lives only in the retained configuration in NATS. The reset in item 2 empties that store, so such a
source is gone after it. A store kept anyway loses it too: the composition generation moves from 6 to 7 (#540), so
the first beta.13 boot replaces the retained configuration with the file's, and the newer-file rule deletes
retained-only components the file does not declare. The file wins the other way as well: a source the file declares
but that was disabled at runtime comes back on. Remove it from the file first if it must stay off.

The file is the one the `semsource` service is started with, not necessarily a `semsource.json` beside you. In the
repository's `docker-compose.yml` it is `configs/${SEMSOURCE_CONFIG:-mvp.json}`, mounted read-only at
`/etc/semsource/`. In `deploy/dogfood/compose.yml` it is `deploy/dogfood/${SEMSOURCE_CONFIG}` from the instance env
file. Item 2 shows how to confirm which file and validate it.

**2. Reset SemSource's own NATS storage and re-ingest, on the beta.13 binary.** Some git branch entity IDs changed, and
a kept store can keep old false Go call edges ([below](#why-an-in-place-upgrade-is-not-enough)). There is no alias,
rewrite, or migration.

**With an external NATS** (`NATS_URL` pointing anywhere but the bundled `nats://nats:4222`), do not run the block
below: the local `nats-data` volume holds nothing of SemSource's, though Compose still renders its name. Provision a
fresh, empty JetStream store for this deployment on that server by its own procedure, then build or pull beta.13,
validate the config and start the stack.

**With the bundled NATS**, run the block below as one Bash sequence. Set `compose` to the exact Compose invocation you
start the stack with (project, env file, `-f` and profiles) and `stack` to `root` or `dogfood`. The block stops at the
first failure. Only a successful checkout and build (root) or pull of the beta.13 image you name (dogfood), a rendered
model with a `--config` path, the bundled `NATS_URL` and an existing NATS volume, and a passing validation of that
config reach `down`, the removal of that one volume, and `up -d`, in that order.

```bash
(
  set -euo pipefail
  compose=(docker compose)   # add the -p, --env-file, -f and --profile flags you run the stack with
  stack=root                 # root: build from the beta.13 checkout; dogfood: pull the image below
  beta13_image=""            # dogfood only: the released beta.13 image, by tag and digest

  case "$stack" in
    root)
      git checkout v1.0.0-beta.13
      "${compose[@]}" build semsource
      ;;
    dogfood)
      case "$beta13_image" in
        *1.0.0-beta.13*) export SEMSOURCE_IMAGE="$beta13_image" ;;
        *) echo "set beta13_image to the beta.13 image" >&2; exit 1 ;;
      esac
      "${compose[@]}" pull semsource
      ;;
    *) echo "stack must be root or dogfood" >&2; exit 1 ;;
  esac

  model=$("${compose[@]}" config --format json)
  config=$(jq -r '.services.semsource.command as $c | ($c | index("--config")) as $i
    | if $i == null then "" else $c[$i + 1] end' <<<"$model")
  nats_url=$(jq -r '.services.semsource.environment.NATS_URL // ""' <<<"$model")
  volume=$(jq -r '.volumes["nats-data"].name // ""' <<<"$model")
  [ -n "$config" ] || { echo "the rendered semsource service has no --config" >&2; exit 1; }
  [ "$nats_url" = "nats://nats:4222" ] || { echo "NATS_URL is $nats_url, not the bundled NATS" >&2; exit 1; }
  [ -n "$volume" ] || { echo "the rendered model has no nats-data volume" >&2; exit 1; }
  docker volume inspect "$volume" >/dev/null

  "${compose[@]}" run --rm --no-deps semsource validate --config "$config"

  "${compose[@]}" down          # stops the stack; keeps every volume
  docker volume rm "$volume"    # only this project's NATS storage
  "${compose[@]}" up -d         # fresh provision + reseed from source
)
```

Remove only `nats-data`. `down -v` would also remove the `ui` profile's Caddy volumes (`caddy-data`, `caddy-config`)
and the dogfood stack's `repos` clone volume, which this upgrade does not need emptied.

Then wait for `/source-manifest/status` → `phase: "ready"` and `index.ready: true` before structural queries
(`code_context`, `code_impact`, name lookups). `code_search` is reliable once `embedding.ready` is true as well.

**3. Re-resolve every saved entity handle after the reset.** The fresh store mints a new platform identity, the second
segment of every full local entity ID (`{org}.{platform}.…`), and nothing carries the old one over. So every handle a
consumer saved before the reset misses afterwards, whatever its type, including code, commit and document handles
whose other segments are unchanged. Look them up again by name, path or query once the stack is ready. The branch
instances in [Entity-ID changes](#entity-id-changes-since-beta12) change on top of that.

**4. Move `code_impact` readers to the paged `dependents` object.** MCP `code_impact` nodes no longer carry the
12-per-role `relations` (#534). Each resolved symbol's direct dependents come back in a top-level `dependents` object,
keyed by the symbol's handle:

- `entries`: one per distinct role and dependent handle, so a type that both implements and references an interface
  is listed twice, with different roles. Each has `role`, `name`, `kind`, `path`, `line`, `handle`, `repository` and
  `test`, ordered production first, then by repository, path, line, role and handle;
- `total`, `offset` and `next_offset` (absent on the last page);
- `complete`: `false` when a read left a dependent out. The entries that were read stay listed.

`code_impact` takes `offset` (an integer ≥ 0) and `limit` (an integer 1–100, default 25). There is no cutoff, so a
symbol with thousands of callers pages. An out-of-range value is a tool error. The HTTP `code-context/impact` route
answers as before unless a request carries a `dependents` page.

**5. Pass `bodies: true` to MCP searches that read bodies.** MCP `code_search` and `doc_context` take `limit` (an
integer 1–50, default 20) and `bodies` (#539). Without `bodies`, a search returns headings: each node keeps its name,
path, lines or section, handle, `repository` and every truncation and failure signal, but not its body.
`bodies: true` gives the beta.12 reply. A non-integer or out-of-range `limit` is a tool error. `bodies` belongs to
these two tools only; `code_impact` also takes a `limit`, with its own range (item 4).

Exact reads differ. A node's full handle passed as the query answers that one entity. MCP `doc_context` returns a
passage handle's body when `bodies` is omitted, and only `bodies: false` suppresses it. MCP `code_context` has no
`bodies` option and returns the body, as do the HTTP `code-context` and `doc-context` routes. A body that cannot be
read leaves `body_reason`.

## Why an in-place upgrade is not enough

1. **Git branch IDs changed** ([next section](#entity-id-changes-since-beta12)). IDs are never aliased or rewritten,
   so on a kept store beta.12's branch entity would stay in `ENTITY_STATES` beside the new one, as an orphan.
2. **Some old false Go call edges survive on a kept store.** Beta.12 linked `a.b.M()` and `f().M()` to an unrelated
   package function named `M` (#532); beta.13 emits no such call. The initial index republishes every file without
   reconciliation, and SemEngine replaces a predicate the incoming payload carries but keeps one it omits. So a caller
   that still makes at least one real call loses the false edge on the first boot, while a caller left with no call
   keeps it until a later reconciled edit of that file. The clean reseed clears them all.

## Entity-ID changes since beta.12

The full-handle change in [item 3](#what-you-must-do) applies to every entity. Beyond it, only git branch instances
change. #558 reads the branch name with `git symbolic-ref` instead of `git rev-parse --abbrev-ref` plus
`strings.TrimSpace`, so:

- a branch whose short name is ambiguous with another ref, such as a tag or a remote-tracking ref of the same
  spelling, is no longer abbreviated by Git to `heads/<name>`;
- Unicode whitespace at either end of the name is no longer trimmed.

Examples, not an exhaustive list:

| Branch | beta.12 instance | beta.13 instance |
| --- | --- | --- |
| `main`, with a tag `main` | `heads_2fmain` | `main` |
| `origin/release`, with a remote-tracking ref `origin/release` | `heads_2forigin_2frelease` | `origin_2frelease` |
| `release` followed by U+00A0 | `release` | `release_c2_a0` |
| U+00A0 followed by `release` | `release` | `0_c2_a0release` |
| An ordinary branch, and a detached HEAD | `ordinary`, `HEAD` | unchanged |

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
